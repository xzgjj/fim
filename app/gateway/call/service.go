// Package call implements the one-to-one audio/video call signaling state
// machine on Redis (spec4-2 1.1-1.4). Frames never carry media; SDP and ICE
// candidates are forwarded between the two participants only.
package call

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	goredis "github.com/redis/go-redis/v9"

	convpb "fim/app/conversation/rpc/pb"
	"fim/app/gateway/config"
	"fim/pkg/errno"
	"fim/pkg/wsproto"
)

// Redis key layout.
const (
	keyPrefixCall   = "im:call:"
	keyPrefixBusy   = "im:call:busy:"
	keyDeadlineZSet = "im:call:deadline"
)

// Call states stored in im:call:{callId}.state.
const (
	stateRinging   = "ringing"
	stateConnected = "connected"
	stateEnded     = "ended"
	stateRejected  = "rejected"
	stateCancelled = "cancelled"
	stateTimeout   = "timeout"
)

// RecordStatusEnded is the msg_type=8 content.status value for completed calls.
const RecordStatusEnded int32 = 1

// Router pushes frames to target devices and answers online probes.
type Router interface {
	Deliver(ctx context.Context, userID int64, deviceID string, frame []byte) error
	Online(ctx context.Context, userID int64) bool
}

// FriendChecker verifies the caller may call the callee (friends, not blocked).
type FriendChecker interface {
	CanCall(ctx context.Context, callerID, calleeID int64) (bool, error)
}

// RecordClient appends idempotent call records through conversation.
type RecordClient interface {
	AppendCallRecord(ctx context.Context, req *convpb.AppendCallRecordReq) (*convpb.AppendCallRecordResp, error)
}

// Options wires the call service dependencies.
type Options struct {
	Redis   goredis.Cmdable
	Router  Router
	Friends FriendChecker
	Conv    RecordClient
	Config  config.CallConfig
	Now     func() time.Time
	Logger  *slog.Logger
}

// Service handles call.* WebSocket frames and deadline sweeps.
type Service struct {
	o Options
}

// New validates options and constructs the call service.
func New(o Options) (*Service, error) {
	if o.Redis == nil || o.Router == nil || o.Friends == nil || o.Conv == nil {
		return nil, errors.New("call: redis, router, friends and conversation are required")
	}
	if o.Config.RingTimeout <= 0 || o.Config.StateTTL <= 0 || o.Config.MaxDuration <= 0 || o.Config.SweepInterval <= 0 {
		return nil, errors.New("call: ringTimeout/stateTTL/maxDuration/sweepInterval must be positive")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	return &Service{o: o}, nil
}

type inviteData struct {
	CallID   string `json:"callId"`
	ToUserID int64  `json:"toUserId"`
	Media    string `json:"media"`
	SDP      string `json:"sdp"`
}

type acceptData struct {
	CallID string `json:"callId"`
	SDP    string `json:"sdp"`
}

type signalData struct {
	CallID string `json:"callId"`
}

type candidateData struct {
	CallID    string          `json:"callId"`
	Candidate json.RawMessage `json:"candidate"`
}

// HandleFrame dispatches one call.* frame and returns frames destined for the
// caller's current connection (error/busy/offline). Frames for the peer are
// delivered through Router.
func (s *Service) HandleFrame(ctx context.Context, userID int64, deviceID string, f *wsproto.Frame) [][]byte {
	if f == nil || userID <= 0 {
		return [][]byte{wsproto.ErrorFrame("", errno.InvalidParam, "请求无效")}
	}
	var frames [][]byte
	var err error
	switch f.Cmd {
	case wsproto.CmdCallInvite:
		frames, err = s.handleInvite(ctx, userID, deviceID, f)
	case wsproto.CmdCallAccept:
		frames, err = s.handleAccept(ctx, userID, deviceID, f)
	case wsproto.CmdCallReject:
		frames, err = s.handleReject(ctx, userID, f)
	case wsproto.CmdCallCand:
		frames, err = s.handleCandidate(ctx, userID, f)
	case wsproto.CmdCallHangup:
		frames, err = s.handleHangup(ctx, userID, f)
	default:
		err = errno.New(errno.InvalidParam, "未知通话命令")
	}
	if err != nil {
		return [][]byte{wsErrorFrame(f.ReqID, err)}
	}
	return frames
}

func (s *Service) handleInvite(ctx context.Context, userID int64, deviceID string, f *wsproto.Frame) ([][]byte, error) {
	var req inviteData
	if !decodeFrameData(f, &req) {
		return nil, errno.New(errno.InvalidParam, "通话邀请参数无效")
	}
	req.CallID = strings.TrimSpace(req.CallID)
	if !validCallID(req.CallID) || req.ToUserID <= 0 || req.ToUserID == userID ||
		(req.Media != "audio" && req.Media != "video") || strings.TrimSpace(req.SDP) == "" {
		return nil, errno.New(errno.InvalidParam, "通话邀请参数无效")
	}
	allowed, err := s.o.Friends.CanCall(ctx, userID, req.ToUserID)
	if err != nil {
		s.o.Logger.Error("call friend check failed", slog.Any("error", err))
		return nil, errno.New(errno.InternalError, "")
	}
	if !allowed {
		return nil, errno.New(errno.Forbidden, "仅可呼叫好友")
	}
	if !s.o.Router.Online(ctx, req.ToUserID) {
		return [][]byte{s.directFrame(f.ReqID, wsproto.CmdCallOffline, map[string]any{
			"callId": req.CallID, "toUserId": req.ToUserID, "reason": "offline",
		})}, nil
	}
	now := s.o.Now()
	deadline := now.Add(s.o.Config.RingTimeout).UnixMilli()
	res, err := createScript.Run(ctx, s.o.Redis,
		[]string{callKey(req.CallID), busyKey(userID), busyKey(req.ToUserID), keyDeadlineZSet},
		req.CallID, strconv.FormatInt(userID, 10), strconv.FormatInt(req.ToUserID, 10),
		deviceID, req.Media, deviceID, strconv.FormatInt(now.UnixMilli(), 10),
		strconv.FormatInt(s.o.Config.StateTTL.Milliseconds(), 10),
		strconv.FormatInt(deadline, 10),
	).Text()
	if err != nil {
		s.o.Logger.Error("call create script failed", slog.Any("error", err))
		return nil, errno.New(errno.InternalError, "")
	}
	switch res {
	case "ok", "exists":
		// "exists" is an idempotent retry of the same caller's ringing call.
		s.pushInvite(ctx, req, userID)
		return nil, nil
	case "busy":
		return [][]byte{s.directFrame(f.ReqID, wsproto.CmdCallBusy, map[string]any{
			"callId": req.CallID, "toUserId": req.ToUserID, "reason": "busy",
		})}, nil
	default:
		return nil, errno.New(errno.InvalidParam, "callId 冲突或已结束")
	}
}

func (s *Service) pushInvite(ctx context.Context, req inviteData, callerID int64) {
	frame := mustEncode(wsproto.CmdCallInvite, map[string]any{
		"callId": req.CallID, "fromUserId": callerID, "media": req.Media, "sdp": req.SDP,
	})
	if err := s.o.Router.Deliver(ctx, req.ToUserID, "", frame); err != nil {
		s.o.Logger.Warn("call invite deliver failed", slog.String("callId", req.CallID), slog.Any("error", err))
	}
}

func (s *Service) handleAccept(ctx context.Context, userID int64, deviceID string, f *wsproto.Frame) ([][]byte, error) {
	var req acceptData
	if !decodeFrameData(f, &req) || !validCallID(req.CallID) || strings.TrimSpace(req.SDP) == "" {
		return nil, errno.New(errno.InvalidParam, "接听参数无效")
	}
	now := s.o.Now()
	ttl := s.connectedTTL()
	deadline := now.Add(s.o.Config.MaxDuration).UnixMilli()
	out, err := acceptScript.Run(ctx, s.o.Redis,
		[]string{callKey(req.CallID), keyDeadlineZSet},
		req.CallID, strconv.FormatInt(userID, 10), deviceID,
		strconv.FormatInt(now.UnixMilli(), 10), strconv.FormatInt(ttl.Milliseconds(), 10),
		strconv.FormatInt(deadline, 10), keyPrefixBusy,
	).StringSlice()
	if err != nil {
		s.o.Logger.Error("call accept script failed", slog.Any("error", err))
		return nil, errno.New(errno.InternalError, "")
	}
	if len(out) == 0 {
		return nil, errno.New(errno.InternalError, "")
	}
	switch out[0] {
	case "ok":
		callerID, _ := strconv.ParseInt(out[1], 10, 64)
		callerDevice, media := out[2], out[3]
		s.deliverTo(ctx, callerID, callerDevice, wsproto.CmdCallAnswer, map[string]any{
			"callId": req.CallID, "fromUserId": userID, "sdp": req.SDP, "media": media,
		})
		return nil, nil
	case "state":
		state := out[1]
		calleeID, _ := strconv.ParseInt(out[2], 10, 64)
		calleeDevice := out[3]
		if state == stateConnected && calleeID == userID {
			if calleeDevice != "" && calleeDevice != deviceID {
				// Another device already accepted: stop ringing on this device.
				return [][]byte{s.directFrame(f.ReqID, wsproto.CmdCallHangup, map[string]any{
					"callId": req.CallID, "reason": "other_device_accepted",
				})}, nil
			}
			return nil, nil
		}
		return nil, errno.New(errno.InvalidParam, "通话状态不允许接听")
	case "forbidden":
		return nil, errno.New(errno.InvalidParam, "无权操作该通话")
	default:
		return nil, errno.New(errno.InvalidParam, "通话不存在或已结束")
	}
}

func (s *Service) handleReject(ctx context.Context, userID int64, f *wsproto.Frame) ([][]byte, error) {
	var req signalData
	if !decodeFrameData(f, &req) || !validCallID(req.CallID) {
		return nil, errno.New(errno.InvalidParam, "拒接参数无效")
	}
	st, err := s.transition(ctx, req.CallID, userID, "reject")
	if err != nil {
		return nil, err
	}
	if st == nil || st.res != "ok" {
		return nil, errno.New(errno.InvalidParam, "通话不存在或已结束")
	}
	s.deliverTo(ctx, st.callerID, st.callerDevice, wsproto.CmdCallReject, map[string]any{
		"callId": req.CallID, "fromUserId": userID, "reason": "rejected",
	})
	return nil, nil
}

func (s *Service) handleHangup(ctx context.Context, userID int64, f *wsproto.Frame) ([][]byte, error) {
	var req signalData
	if !decodeFrameData(f, &req) || !validCallID(req.CallID) {
		return nil, errno.New(errno.InvalidParam, "挂断参数无效")
	}
	st, err := s.transition(ctx, req.CallID, userID, "hangup")
	if err != nil {
		return nil, err
	}
	if st == nil || st.res != "ok" {
		return nil, errno.New(errno.InvalidParam, "通话不存在或已结束")
	}
	now := s.o.Now().UnixMilli()
	peerID, peerDevice := st.calleeID, st.calleeDevice
	if userID == st.calleeID {
		peerID, peerDevice = st.callerID, st.callerDevice
	}
	s.deliverTo(ctx, peerID, peerDevice, wsproto.CmdCallHangup, map[string]any{
		"callId": req.CallID, "fromUserId": userID, "reason": "hangup",
	})
	if st.oldState == stateConnected {
		s.recordFinish(ctx, st, durationSeconds(st.acceptedAt, now), RecordStatusEnded)
	}
	return nil, nil
}

func (s *Service) handleCandidate(ctx context.Context, userID int64, f *wsproto.Frame) ([][]byte, error) {
	var req candidateData
	if !decodeFrameData(f, &req) || !validCallID(req.CallID) || len(req.Candidate) == 0 ||
		string(req.Candidate) == "null" {
		return nil, errno.New(errno.InvalidParam, "候选地址参数无效")
	}
	vals, err := s.o.Redis.HGetAll(ctx, callKey(req.CallID)).Result()
	if err != nil {
		s.o.Logger.Error("call candidate state read failed", slog.Any("error", err))
		return nil, errno.New(errno.InternalError, "")
	}
	if len(vals) == 0 {
		return nil, errno.New(errno.InvalidParam, "通话不存在")
	}
	callerID, _ := strconv.ParseInt(vals["callerId"], 10, 64)
	calleeID, _ := strconv.ParseInt(vals["calleeId"], 10, 64)
	if userID != callerID && userID != calleeID {
		return nil, errno.New(errno.InvalidParam, "无权操作该通话")
	}
	state := vals["state"]
	if state != stateRinging && state != stateConnected {
		// Late candidates after teardown are dropped silently (R-07).
		return nil, nil
	}
	peerID, peerDevice := calleeID, vals["calleeDeviceId"]
	if userID == calleeID {
		peerID, peerDevice = callerID, vals["callerDeviceId"]
	}
	s.deliverTo(ctx, peerID, peerDevice, wsproto.CmdCallCand, map[string]any{
		"callId": req.CallID, "fromUserId": userID, "candidate": req.Candidate,
	})
	return nil, nil
}

type transitionState struct {
	res          string
	callID       string
	oldState     string
	newState     string
	callerID     int64
	calleeID     int64
	callerDevice string
	calleeDevice string
	acceptedAt   int64
	media        string
}

func (s *Service) transition(ctx context.Context, callID string, actorID int64, mode string) (*transitionState, error) {
	now := s.o.Now().UnixMilli()
	out, err := transitionScript.Run(ctx, s.o.Redis,
		[]string{callKey(callID), keyDeadlineZSet},
		callID, strconv.FormatInt(actorID, 10), mode,
		strconv.FormatInt(now, 10), strconv.FormatInt(s.o.Config.StateTTL.Milliseconds(), 10),
		keyPrefixBusy,
	).StringSlice()
	if err != nil {
		s.o.Logger.Error("call transition script failed", slog.Any("error", err))
		return nil, errno.New(errno.InternalError, "")
	}
	if len(out) == 0 {
		return &transitionState{res: "missing", callID: callID}, nil
	}
	st := &transitionState{res: out[0], callID: callID}
	if out[0] != "ok" {
		return st, nil
	}
	st.oldState, st.newState = out[1], out[2]
	st.callerID, _ = strconv.ParseInt(out[3], 10, 64)
	st.calleeID, _ = strconv.ParseInt(out[4], 10, 64)
	st.callerDevice, st.calleeDevice = out[5], out[6]
	st.acceptedAt, _ = strconv.ParseInt(out[7], 10, 64)
	st.media = out[8]
	return st, nil
}

func (s *Service) connectedTTL() time.Duration {
	ttl := s.o.Config.MaxDuration + s.o.Config.StateTTL
	if ttl <= 0 {
		ttl = time.Hour
	}
	return ttl
}

func (s *Service) directFrame(reqID, cmd string, data any) []byte {
	raw, err := wsproto.Encode(cmd, reqID, data)
	if err != nil {
		return wsproto.ErrorFrame(reqID, errno.InternalError, "")
	}
	return raw
}

func (s *Service) deliverTo(ctx context.Context, userID int64, deviceID, cmd string, data any) {
	frame := mustEncode(cmd, data)
	if err := s.o.Router.Deliver(ctx, userID, deviceID, frame); err != nil {
		s.o.Logger.Warn("call frame deliver failed", slog.String("cmd", cmd), slog.Any("error", err))
	}
}

func (s *Service) recordFinish(ctx context.Context, st *transitionState, duration int64, status int32) {
	if s.o.Conv == nil || st == nil {
		return
	}
	if duration < 0 {
		duration = 0
	}
	media := st.media
	if media != "audio" && media != "video" {
		media = "audio"
	}
	_, err := s.o.Conv.AppendCallRecord(ctx, &convpb.AppendCallRecordReq{
		CallerID: st.callerID, CalleeID: st.calleeID, CallID: st.callID,
		Media: media, Duration: duration, Status: status,
	})
	if err != nil {
		s.o.Logger.Error("call record append failed", slog.String("callId", st.callID), slog.Any("error", err))
	}
}

func callKey(callID string) string { return keyPrefixCall + callID }
func busyKey(userID int64) string  { return keyPrefixBusy + strconv.FormatInt(userID, 10) }

func validCallID(id string) bool {
	if id == "" || len(id) > 48 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			continue
		}
		return false
	}
	return true
}

func decodeFrameData(f *wsproto.Frame, v any) bool {
	if len(f.Data) == 0 {
		return false
	}
	return json.Unmarshal(f.Data, v) == nil
}

func mustEncode(cmd string, data any) []byte {
	raw, err := wsproto.Encode(cmd, "", data)
	if err != nil {
		return wsproto.ErrorFrame("", errno.InternalError, "")
	}
	return raw
}

func wsErrorFrame(reqID string, err error) []byte {
	e := errno.FromError(err)
	return wsproto.ErrorFrame(reqID, e.Code, e.Msg)
}

func durationSeconds(acceptedAt, endedAt int64) int64 {
	if acceptedAt <= 0 || endedAt <= acceptedAt {
		return 0
	}
	return (endedAt - acceptedAt) / 1000
}
