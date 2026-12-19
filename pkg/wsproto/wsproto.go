// Package wsproto defines the frozen WebSocket frame envelope shared by the
// gateway hub and its clients (docs/fim数据模型与接口设计.md section 4).
package wsproto

import (
	"encoding/json"
	"time"

	"fim/pkg/errno"
)

// Frame is the single JSON envelope used in both directions.
type Frame struct {
	Cmd   string          `json:"cmd"`
	ReqID string          `json:"reqId,omitempty"`
	SID   int64           `json:"sid,omitempty"`
	TS    int64           `json:"ts"`
	Data  json.RawMessage `json:"data,omitempty"`
}

// Command constants. M1 gateway implements ping/pong and connection frames;
// msg.* and call.* constants are reserved so M2/M4 only add handlers.
const (
	CmdPing            = "ping"
	CmdPong            = "pong"
	CmdError           = "error"
	CmdKick            = "kick"
	CmdServerReconnect = "server.reconnect"
	CmdAuthExpired     = "auth.expired"

	CmdMsgSend        = "msg.send"
	CmdMsgAck         = "msg.ack"
	CmdMsgPush        = "msg.push"
	CmdMsgRecall      = "msg.recall"
	CmdMsgEdit        = "msg.edit"
	CmdMsgRead        = "msg.read"
	CmdMsgSync        = "msg.sync"
	CmdConvPin        = "conv.pin"
	CmdConvUpdate     = "conv.update"
	CmdPresenceUpdate = "presence.update"
	CmdTyping         = "typing"
	CmdFriendApply    = "friend.apply"
	CmdFriendAccept   = "friend.accept"
	CmdFriendDelete   = "friend.delete"
	CmdGroupNotify    = "group.notify"
	CmdCallInvite     = "call.invite"
	CmdCallAccept     = "call.accept"
	CmdCallReject     = "call.reject"
	CmdCallCand       = "call.candidate"
	CmdCallHangup     = "call.hangup"
	CmdCallAnswer     = "call.answer"
	CmdCallTimeout    = "call.timeout"
	CmdCallBusy       = "call.busy"
	CmdCallOffline    = "call.offline"
)

var knownCmds = map[string]struct{}{
	CmdPing: {}, CmdPong: {}, CmdError: {}, CmdKick: {},
	CmdServerReconnect: {}, CmdAuthExpired: {},
	CmdMsgSend: {}, CmdMsgAck: {}, CmdMsgPush: {}, CmdMsgRecall: {}, CmdMsgEdit: {},
	CmdMsgRead: {}, CmdMsgSync: {}, CmdConvPin: {}, CmdConvUpdate: {},
	CmdPresenceUpdate: {}, CmdTyping: {},
	CmdFriendApply: {}, CmdFriendAccept: {}, CmdFriendDelete: {}, CmdGroupNotify: {},
	CmdCallInvite: {}, CmdCallAccept: {}, CmdCallReject: {},
	CmdCallCand: {}, CmdCallHangup: {},
	CmdCallAnswer: {}, CmdCallTimeout: {}, CmdCallBusy: {}, CmdCallOffline: {},
}

// IsKnownCmd reports whether cmd is registered in the frozen protocol.
func IsKnownCmd(cmd string) bool {
	_, ok := knownCmds[cmd]
	return ok
}

// Validate checks the envelope after decoding.
func (f *Frame) Validate(maxBytes int) error {
	if f == nil || f.Cmd == "" {
		return errno.New(errno.InvalidParam, "帧格式错误")
	}
	if maxBytes > 0 && len(f.Data) > maxBytes {
		return errno.New(errno.PayloadTooLarge, "帧数据过大")
	}
	return nil
}

// Decode parses raw bytes enforcing the frame size limit before JSON decoding.
// Oversize frames return 10002; malformed frames return 10001.
func Decode(raw []byte, maxBytes int) (*Frame, error) {
	if maxBytes > 0 && len(raw) > maxBytes {
		return nil, errno.New(errno.PayloadTooLarge, "帧过大")
	}
	var f Frame
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, errno.New(errno.InvalidParam, "帧格式错误")
	}
	if err := f.Validate(maxBytes); err != nil {
		return nil, err
	}
	return &f, nil
}

// Encode builds a frame with the current millisecond timestamp as JSON.
func Encode(cmd, reqID string, data any) ([]byte, error) {
	return encodeAt(cmd, reqID, 0, time.Now().UnixMilli(), data)
}

// EncodeWithSID builds a server-push frame carrying a monotonic sid.
func EncodeWithSID(cmd string, sid int64, data any) ([]byte, error) {
	return encodeAt(cmd, "", sid, time.Now().UnixMilli(), data)
}

func encodeAt(cmd, reqID string, sid, ts int64, data any) ([]byte, error) {
	f := Frame{Cmd: cmd, ReqID: reqID, SID: sid, TS: ts}
	if data != nil {
		body, err := json.Marshal(data)
		if err != nil {
			return nil, errno.Wrap(err)
		}
		f.Data = body
	}
	return json.Marshal(f)
}

// MustEncode encodes a frame and panics on programming errors (non-marshalable data).
func MustEncode(cmd, reqID string, data any) []byte {
	raw, err := Encode(cmd, reqID, data)
	if err != nil {
		panic(err)
	}
	return raw
}

// ErrorData is the data payload of an error frame.
type ErrorData struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	ReqID   string `json:"reqId,omitempty"`
}

// ErrorFrame encodes an error frame from a business error.
func ErrorFrame(reqID string, code errno.Code, message string) []byte {
	e := errno.New(code, message)
	return MustEncode(CmdError, reqID, ErrorData{Code: int(e.Code), Message: e.Msg, ReqID: reqID})
}
