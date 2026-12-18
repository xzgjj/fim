package gateway_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"

	convpb "fim/app/conversation/rpc/pb"
	"fim/app/gateway/call"
	"fim/app/gateway/config"
	"fim/pkg/errno"
	"fim/pkg/wsproto"
)

type sentFrame struct {
	userID int64
	device string
	cmd    string
	reqID  string
	data   map[string]any
}

type callFakeRouter struct {
	mu     sync.Mutex
	online map[int64]bool
	sent   []sentFrame
	delErr error
}

func (r *callFakeRouter) Deliver(_ context.Context, userID int64, deviceID string, frame []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.delErr != nil {
		return r.delErr
	}
	var f wsproto.Frame
	if err := json.Unmarshal(frame, &f); err != nil {
		return err
	}
	var data map[string]any
	_ = json.Unmarshal(f.Data, &data)
	r.sent = append(r.sent, sentFrame{userID: userID, device: deviceID, cmd: f.Cmd, reqID: f.ReqID, data: data})
	return nil
}

func (r *callFakeRouter) Online(_ context.Context, userID int64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.online[userID]
}

func (r *callFakeRouter) take() []sentFrame {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.sent
	r.sent = nil
	return out
}

type callFakeFriends struct {
	allowed map[int64]map[int64]bool
	err     error
}

func (f *callFakeFriends) CanCall(_ context.Context, callerID, calleeID int64) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	return f.allowed[callerID][calleeID], nil
}

type callFakeRecorder struct {
	mu   sync.Mutex
	reqs []*convpb.AppendCallRecordReq
	err  error
}

func (f *callFakeRecorder) AppendCallRecord(_ context.Context, req *convpb.AppendCallRecordReq) (*convpb.AppendCallRecordResp, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, req)
	if f.err != nil {
		return nil, f.err
	}
	return &convpb.AppendCallRecordResp{MessageID: 1, Seq: 1}, nil
}

func (f *callFakeRecorder) records() []*convpb.AppendCallRecordReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*convpb.AppendCallRecordReq(nil), f.reqs...)
}

type harness struct {
	t      *testing.T
	mr     *miniredis.Miniredis
	rdb    *goredis.Client
	router *callFakeRouter
	friend *callFakeFriends
	rec    *callFakeRecorder
	now    time.Time
	svc    *call.Service
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	h := &harness{
		t: t, mr: mr, rdb: rdb,
		router: &callFakeRouter{online: map[int64]bool{1: true, 2: true, 3: true}},
		friend: &callFakeFriends{allowed: map[int64]map[int64]bool{1: {2: true}, 2: {1: true}}},
		rec:    &callFakeRecorder{},
		now:    time.Unix(1700000000, 0),
	}
	svc, err := call.New(call.Options{
		Redis: rdb, Router: h.router, Friends: h.friend, Conv: h.rec,
		Config: config.CallConfig{
			RingTimeout: 30 * time.Second, StateTTL: 60 * time.Second,
			MaxDuration: time.Hour, SweepInterval: 5 * time.Second,
		},
		Now: func() time.Time { return h.now },
	})
	if err != nil {
		t.Fatalf("call.New: %v", err)
	}
	h.svc = svc
	return h
}

func frame(t *testing.T, cmd, reqID string, data any) *wsproto.Frame {
	t.Helper()
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return &wsproto.Frame{Cmd: cmd, ReqID: reqID, Data: raw}
}

func parseOut(t *testing.T, frames [][]byte) []sentFrame {
	t.Helper()
	out := make([]sentFrame, 0, len(frames))
	for _, raw := range frames {
		var f wsproto.Frame
		if err := json.Unmarshal(raw, &f); err != nil {
			t.Fatalf("decode frame: %v", err)
		}
		var data map[string]any
		_ = json.Unmarshal(f.Data, &data)
		out = append(out, sentFrame{cmd: f.Cmd, reqID: f.ReqID, data: data})
	}
	return out
}

func codeIn(t *testing.T, frames [][]byte) errno.Code {
	t.Helper()
	out := parseOut(t, frames)
	if len(out) == 0 || out[0].cmd != wsproto.CmdError {
		t.Fatalf("expected error frame, got %+v", out)
	}
	return errno.Code(out[0].data["code"].(float64))
}

func wantCmd(t *testing.T, frames []sentFrame, idx int, cmd string) sentFrame {
	t.Helper()
	if idx >= len(frames) {
		t.Fatalf("missing frame index %d in %+v", idx, frames)
	}
	if frames[idx].cmd != cmd {
		t.Fatalf("frame %d cmd=%q want %q (%+v)", idx, frames[idx].cmd, cmd, frames[idx].data)
	}
	return frames[idx]
}

func TestHandleFrameValidationAndDependencies(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	if code := codeIn(t, h.svc.HandleFrame(ctx, 1, "d1", nil)); code != errno.InvalidParam {
		t.Fatalf("nil frame: %d", code)
	}
	if code := codeIn(t, h.svc.HandleFrame(ctx, 0, "d1", frame(t, wsproto.CmdCallInvite, "r1", map[string]any{}))); code != errno.InvalidParam {
		t.Fatalf("bad user: %d", code)
	}
	if code := codeIn(t, h.svc.HandleFrame(ctx, 1, "d1", frame(t, "bogus", "r1", map[string]any{}))); code != errno.InvalidParam {
		t.Fatalf("unknown cmd: %d", code)
	}
	badInvites := []any{
		map[string]any{"callId": "c1", "toUserId": 2, "media": "audio"},
		map[string]any{"callId": "c1", "toUserId": 1, "media": "audio", "sdp": "v=0"},
		map[string]any{"callId": "c1", "toUserId": 2, "media": "text", "sdp": "v=0"},
		map[string]any{"callId": "bad id", "toUserId": 2, "media": "audio", "sdp": "v=0"},
		map[string]any{"callId": "c1", "toUserId": 2, "media": "audio", "sdp": " "},
	}
	for i, data := range badInvites {
		if code := codeIn(t, h.svc.HandleFrame(ctx, 1, "d1", frame(t, wsproto.CmdCallInvite, "r1", data))); code != errno.InvalidParam {
			t.Fatalf("bad invite %d: %d", i, code)
		}
	}
	// non-friend forbidden
	if code := codeIn(t, h.svc.HandleFrame(ctx, 1, "d1", frame(t, wsproto.CmdCallInvite, "r1", map[string]any{
		"callId": "c1", "toUserId": 3, "media": "audio", "sdp": "v=0",
	}))); code != errno.Forbidden {
		t.Fatalf("non friend: %d", code)
	}
	h.friend.err = errors.New("user down")
	if code := codeIn(t, h.svc.HandleFrame(ctx, 1, "d1", frame(t, wsproto.CmdCallInvite, "r1", map[string]any{
		"callId": "c1", "toUserId": 2, "media": "audio", "sdp": "v=0",
	}))); code != errno.InternalError {
		t.Fatalf("friend error: %d", code)
	}
	h.friend.err = nil
	// offline callee
	h.router.online[2] = false
	out := parseOut(t, h.svc.HandleFrame(ctx, 1, "d1", frame(t, wsproto.CmdCallInvite, "r1", map[string]any{
		"callId": "c-off", "toUserId": 2, "media": "audio", "sdp": "v=0",
	})))
	f := wantCmd(t, out, 0, wsproto.CmdCallOffline)
	if f.data["callId"] != "c-off" {
		t.Fatalf("offline data: %+v", f.data)
	}
	h.router.online[2] = true

	// invalid accept/reject/candidate/hangup payloads
	for _, tc := range []struct {
		cmd  string
		data any
	}{
		{wsproto.CmdCallAccept, map[string]any{"callId": "", "sdp": "x"}},
		{wsproto.CmdCallAccept, map[string]any{"callId": "c1"}},
		{wsproto.CmdCallAccept, map[string]any{"callId": "c1", "sdp": " "}},
		{wsproto.CmdCallReject, map[string]any{"callId": "bad id"}},
		{wsproto.CmdCallHangup, map[string]any{}},
		{wsproto.CmdCallCand, map[string]any{"callId": "c1"}},
		{wsproto.CmdCallCand, map[string]any{"callId": "c1", "candidate": nil}},
		{wsproto.CmdCallCand, map[string]any{"callId": "bad", "candidate": map[string]any{"a": 1}}},
		{wsproto.CmdCallCand, map[string]any{"callId": "c1", "candidate": "null"}},
	} {
		if code := codeIn(t, h.svc.HandleFrame(ctx, 1, "d1", frame(t, tc.cmd, "r", tc.data))); code != errno.InvalidParam {
			t.Fatalf("bad %s %v: %d", tc.cmd, tc.data, code)
		}
	}
	// missing call
	for _, cmd := range []string{wsproto.CmdCallAccept, wsproto.CmdCallReject, wsproto.CmdCallHangup, wsproto.CmdCallCand} {
		data := map[string]any{"callId": "nope", "sdp": "v=0", "candidate": map[string]any{"a": 1}}
		if code := codeIn(t, h.svc.HandleFrame(ctx, 1, "d1", frame(t, cmd, "r", data))); code != errno.InvalidParam {
			t.Fatalf("missing call %s: %d", cmd, code)
		}
	}
	// rejected accept by caller (forbidden)
	_ = h.svc.HandleFrame(ctx, 1, "d1", frame(t, wsproto.CmdCallInvite, "r1", map[string]any{
		"callId": "c-forbid", "toUserId": 2, "media": "audio", "sdp": "v=0",
	}))
	h.router.take()
	if code := codeIn(t, h.svc.HandleFrame(ctx, 1, "d1", frame(t, wsproto.CmdCallAccept, "r", map[string]any{
		"callId": "c-forbid", "sdp": "v=0",
	}))); code != errno.InvalidParam {
		t.Fatalf("caller accept: %d", code)
	}
	// reject by caller (forbidden)
	if code := codeIn(t, h.svc.HandleFrame(ctx, 1, "d1", frame(t, wsproto.CmdCallReject, "r", map[string]any{
		"callId": "c-forbid",
	}))); code != errno.InvalidParam {
		t.Fatalf("caller reject: %d", code)
	}
}

func ck(t *testing.T, ok bool, format string, args ...any) {
	t.Helper()
	if !ok {
		t.Fatalf(format, args...)
	}
}

func all(conds ...bool) bool {
	for _, c := range conds {
		if !c {
			return false
		}
	}
	return true
}

func TestCallInviteAcceptCandidateHangupFlow(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	out := parseOut(t, h.svc.HandleFrame(ctx, 1, "d1", frame(t, wsproto.CmdCallInvite, "r1", map[string]any{
		"callId": "call-1", "toUserId": 2, "media": "video", "sdp": "offer-sdp",
	})))
	ck(t, len(out) == 0, "invite should not reply locally: %+v", out)
	inv := wantCmd(t, h.router.take(), 0, wsproto.CmdCallInvite)
	ck(t, all(inv.userID == 2, inv.data["callId"] == "call-1", inv.data["fromUserId"].(float64) == 1,
		inv.data["media"] == "video", inv.data["sdp"] == "offer-sdp"), "invite push: %+v", inv)
	// duplicate invite is idempotent and re-pushes
	h.svc.HandleFrame(ctx, 1, "d1", frame(t, wsproto.CmdCallInvite, "r1b", map[string]any{
		"callId": "call-1", "toUserId": 2, "media": "video", "sdp": "offer-sdp",
	}))
	again := h.router.take()
	ck(t, all(len(again) == 1, again[0].cmd == wsproto.CmdCallInvite), "duplicate invite: %+v", again)
	// conflicting invite id from another caller is rejected
	h.friend.allowed[3] = map[int64]bool{2: true}
	code := codeIn(t, h.svc.HandleFrame(ctx, 3, "d3", frame(t, wsproto.CmdCallInvite, "r", map[string]any{
		"callId": "call-1", "toUserId": 2, "media": "audio", "sdp": "x",
	})))
	ck(t, code == errno.InvalidParam, "conflict invite: %d", code)
	h.friend.allowed[3] = nil

	// busy: callee calling third party gets call.busy
	h.friend.allowed[2][3] = true
	busyOut := parseOut(t, h.svc.HandleFrame(ctx, 2, "d2", frame(t, wsproto.CmdCallInvite, "r", map[string]any{
		"callId": "call-x", "toUserId": 3, "media": "audio", "sdp": "x",
	})))
	ck(t, all(len(busyOut) == 1, busyOut[0].cmd == wsproto.CmdCallBusy), "busy caller must get call.busy: %+v", busyOut)
	h.friend.allowed[2][3] = false

	// candidate from caller in ringing is forwarded to callee
	h.svc.HandleFrame(ctx, 1, "d1", frame(t, wsproto.CmdCallCand, "r2", map[string]any{
		"callId": "call-1", "candidate": map[string]any{"candidate": "c1"},
	}))
	cand := wantCmd(t, h.router.take(), 0, wsproto.CmdCallCand)
	ck(t, all(cand.userID == 2, cand.device == "", cand.data["fromUserId"].(float64) == 1), "candidate routing: %+v", cand)
	code = codeIn(t, h.svc.HandleFrame(ctx, 3, "d3", frame(t, wsproto.CmdCallCand, "r", map[string]any{
		"callId": "call-1", "candidate": map[string]any{"candidate": "c1"},
	})))
	ck(t, code == errno.InvalidParam, "outsider candidate: %d", code)

	// accept by callee device d2
	h.now = h.now.Add(2 * time.Second)
	out = parseOut(t, h.svc.HandleFrame(ctx, 2, "d2", frame(t, wsproto.CmdCallAccept, "r3", map[string]any{
		"callId": "call-1", "sdp": "answer-sdp",
	})))
	ck(t, len(out) == 0, "accept local reply: %+v", out)
	ans := wantCmd(t, h.router.take(), 0, wsproto.CmdCallAnswer)
	ck(t, all(ans.userID == 1, ans.device == "d1", ans.data["sdp"] == "answer-sdp", ans.data["media"] == "video"),
		"answer push: %+v", ans)
	// second device accept -> other_device_accepted
	out = parseOut(t, h.svc.HandleFrame(ctx, 2, "d2b", frame(t, wsproto.CmdCallAccept, "r3b", map[string]any{
		"callId": "call-1", "sdp": "answer2",
	})))
	other := wantCmd(t, out, 0, wsproto.CmdCallHangup)
	ck(t, other.data["reason"] == "other_device_accepted", "other device: %+v", other.data)
	// same device retry is idempotent no-op
	out = parseOut(t, h.svc.HandleFrame(ctx, 2, "d2", frame(t, wsproto.CmdCallAccept, "r3c", map[string]any{
		"callId": "call-1", "sdp": "answer",
	})))
	ck(t, len(out) == 0, "idempotent accept: %+v", out)
	// candidate after connected from callee routes to callerDeviceId
	h.svc.HandleFrame(ctx, 2, "d2", frame(t, wsproto.CmdCallCand, "r4", map[string]any{
		"callId": "call-1", "candidate": map[string]any{"candidate": "c2"},
	}))
	c2 := wantCmd(t, h.router.take(), 0, wsproto.CmdCallCand)
	ck(t, all(c2.userID == 1, c2.device == "d1"), "connected candidate routing: %+v", c2)
	// hangup by callee after 10s connected -> peer notified + call record
	h.now = h.now.Add(10 * time.Second)
	h.svc.HandleFrame(ctx, 2, "d2", frame(t, wsproto.CmdCallHangup, "r5", map[string]any{"callId": "call-1"}))
	hg := wantCmd(t, h.router.take(), 0, wsproto.CmdCallHangup)
	ck(t, all(hg.userID == 1, hg.device == "d1", hg.data["reason"] == "hangup"), "hangup push: %+v", hg)
	recs := h.rec.records()
	ck(t, len(recs) == 1, "record count: %+v", recs)
	ck(t, all(recs[0].CallerID == 1, recs[0].CalleeID == 2, recs[0].CallID == "call-1", recs[0].Media == "video",
		recs[0].Duration == 10, recs[0].Status == call.RecordStatusEnded), "call record: %+v", recs)
	// duplicate hangup returns error and does not duplicate record
	code = codeIn(t, h.svc.HandleFrame(ctx, 2, "d2", frame(t, wsproto.CmdCallHangup, "r6", map[string]any{"callId": "call-1"})))
	ck(t, code == errno.InvalidParam, "duplicate hangup: %d", code)
	ck(t, len(h.rec.records()) == 1, "duplicate hangup must not append record")
	// late candidate after terminal state is dropped silently
	out = parseOut(t, h.svc.HandleFrame(ctx, 1, "d1", frame(t, wsproto.CmdCallCand, "r7", map[string]any{
		"callId": "call-1", "candidate": map[string]any{"candidate": "late"},
	})))
	ck(t, all(len(out) == 0, len(h.router.take()) == 0), "late candidate should be silent: %+v", out)
}

func TestCallRejectCancelBusyAndErrors(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	// reject
	h.svc.HandleFrame(ctx, 1, "d1", frame(t, wsproto.CmdCallInvite, "r1", map[string]any{
		"callId": "call-r", "toUserId": 2, "media": "audio", "sdp": "offer",
	}))
	h.router.take()
	h.svc.HandleFrame(ctx, 2, "d2", frame(t, wsproto.CmdCallReject, "r2", map[string]any{"callId": "call-r"}))
	rej := wantCmd(t, h.router.take(), 0, wsproto.CmdCallReject)
	if rej.userID != 1 || rej.data["reason"] != "rejected" {
		t.Fatalf("reject push: %+v", rej)
	}
	if len(h.rec.records()) != 0 {
		t.Fatal("ringing reject must not create call record")
	}
	// busy: now user 1 free, user 2 busy from 1->2, then user 3 calls 2 -> busy
	h.friend.allowed[3] = map[int64]bool{2: true}
	if out := parseOut(t, h.svc.HandleFrame(ctx, 1, "d1", frame(t, wsproto.CmdCallInvite, "r", map[string]any{
		"callId": "call-b", "toUserId": 2, "media": "audio", "sdp": "offer",
	}))); len(out) != 0 {
		t.Fatalf("invite should succeed locally")
	}
	h.router.take()
	out := parseOut(t, h.svc.HandleFrame(ctx, 3, "d3", frame(t, wsproto.CmdCallInvite, "r3", map[string]any{
		"callId": "call-b2", "toUserId": 2, "media": "audio", "sdp": "offer",
	})))
	busy := wantCmd(t, out, 0, wsproto.CmdCallBusy)
	if busy.data["callId"] != "call-b2" {
		t.Fatalf("busy frame: %+v", busy.data)
	}
	// caller hangup while ringing -> cancelled, no record, callee notified
	h.svc.HandleFrame(ctx, 1, "d1", frame(t, wsproto.CmdCallHangup, "r4", map[string]any{"callId": "call-b"}))
	hang := wantCmd(t, h.router.take(), 0, wsproto.CmdCallHangup)
	if hang.userID != 2 || hang.data["callId"] != "call-b" {
		t.Fatalf("cancel hangup: %+v", hang)
	}
	if len(h.rec.records()) != 0 {
		t.Fatal("ringing hangup must not create record")
	}
	// callee hangup while ringing -> rejected, caller notified
	h.svc.HandleFrame(ctx, 1, "d1", frame(t, wsproto.CmdCallInvite, "r5", map[string]any{
		"callId": "call-c2", "toUserId": 2, "media": "audio", "sdp": "offer",
	}))
	h.router.take()
	h.svc.HandleFrame(ctx, 2, "d2", frame(t, wsproto.CmdCallHangup, "r6", map[string]any{"callId": "call-c2"}))
	if len(h.rec.records()) != 0 {
		t.Fatal("ringing callee hangup must not create record")
	}
	h.router.take()

	// deliver failure is tolerated and record failure is logged, not fatal
	h.router.delErr = errors.New("push down")
	h.svc.HandleFrame(ctx, 1, "d1", frame(t, wsproto.CmdCallInvite, "r7", map[string]any{
		"callId": "call-d", "toUserId": 2, "media": "audio", "sdp": "offer",
	}))
	h.router.delErr = nil
	h.rec.err = errors.New("conv down")
	h.svc.HandleFrame(ctx, 2, "d2", frame(t, wsproto.CmdCallAccept, "r8", map[string]any{"callId": "call-d", "sdp": "ans"}))
	h.router.take()
	h.svc.HandleFrame(ctx, 1, "d1", frame(t, wsproto.CmdCallHangup, "r9", map[string]any{"callId": "call-d"}))
	if len(h.rec.records()) != 1 {
		t.Fatal("record attempt should have been made")
	}
}

func TestCallSweepTimeoutsAndMaxDuration(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.svc.HandleFrame(ctx, 1, "d1", frame(t, wsproto.CmdCallInvite, "r1", map[string]any{
		"callId": "call-t", "toUserId": 2, "media": "audio", "sdp": "offer",
	}))
	h.router.take()
	h.now = h.now.Add(31 * time.Second)
	handled, err := h.svc.SweepOnce(ctx)
	ck(t, all(err == nil, handled == 1), "sweep timeout: handled=%d err=%v", handled, err)
	sent := h.router.take()
	wantCmd(t, sent, 0, wsproto.CmdCallTimeout)
	to := wantCmd(t, sent, 1, wsproto.CmdCallTimeout)
	ck(t, all(sent[0].userID == 1, to.userID == 2, to.data["reason"] == "timeout"), "timeout pushes: %+v", sent)
	ck(t, len(h.rec.records()) == 0, "timeout must not create call record")
	// stale zset entry without hash is removed silently
	_ = h.rdb.ZAdd(ctx, "im:call:deadline", goredis.Z{Score: float64(h.now.UnixMilli()), Member: "ghost"}).Err()
	handled, err = h.svc.SweepOnce(ctx)
	ck(t, all(err == nil, handled == 0), "ghost sweep: handled=%d err=%v", handled, err)

	// connected max duration
	h.svc.HandleFrame(ctx, 1, "d1", frame(t, wsproto.CmdCallInvite, "r2", map[string]any{
		"callId": "call-m", "toUserId": 2, "media": "audio", "sdp": "offer",
	}))
	h.router.take()
	h.svc.HandleFrame(ctx, 2, "d2", frame(t, wsproto.CmdCallAccept, "r3", map[string]any{"callId": "call-m", "sdp": "ans"}))
	h.router.take()
	h.now = h.now.Add(time.Hour + time.Second)
	handled, err = h.svc.SweepOnce(ctx)
	ck(t, all(err == nil, handled == 1), "sweep max duration: handled=%d err=%v", handled, err)
	sent = h.router.take()
	ck(t, all(len(sent) == 2, sent[0].cmd == wsproto.CmdCallHangup, sent[0].data["reason"] == "max_duration"),
		"max duration pushes: %+v", sent)
	recs := h.rec.records()
	ck(t, all(len(recs) == 1, recs[0].Duration == int64(time.Hour/time.Second), recs[0].Status == call.RecordStatusEnded),
		"max duration record: %+v", recs)
	// Run stops on cancel
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { h.svc.Run(runCtx); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run did not stop")
	}
}

func TestNewValidatesOptions(t *testing.T) {
	if _, err := call.New(call.Options{}); err == nil {
		t.Fatal("empty options must fail")
	}
}

func TestSweepRunWithTicker(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	defer func() { _ = rdb.Close() }()
	svc, err := call.New(call.Options{
		Redis: rdb, Router: &callFakeRouter{online: map[int64]bool{}}, Friends: &callFakeFriends{}, Conv: &callFakeRecorder{},
		Config: config.CallConfig{RingTimeout: time.Second, StateTTL: 2 * time.Second, MaxDuration: time.Minute, SweepInterval: time.Millisecond},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	svc.Run(ctx) // returns when ctx expires without error
}

var _ = call.RecordStatusEnded
