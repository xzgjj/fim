package server

import (
	"context"
	"encoding/json"
	"strings"

	convpb "fim/app/conversation/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/wsproto"
)

type wsSendReq struct {
	ConversationID int64           `json:"conversationId"`
	ClientMsgID    string          `json:"clientMsgId"`
	MsgType        int32           `json:"msgType"`
	Content        json.RawMessage `json:"content"`
	ReplyToID      int64           `json:"replyToId"`
}

type wsRecallReq struct {
	MessageID int64 `json:"messageId"`
}

type wsEditReq struct {
	MessageID int64           `json:"messageId"`
	Content   json.RawMessage `json:"content"`
}

type wsReadReq struct {
	ConversationID int64 `json:"conversationId"`
	ReadSeq        int64 `json:"readSeq"`
}

type wsSyncReq struct {
	ConversationID int64 `json:"conversationId"`
	AfterSeq       int64 `json:"afterSeq"`
	Limit          int32 `json:"limit"`
}

type wsPinReq struct {
	ConversationID int64 `json:"conversationId"`
	Pinned         bool  `json:"pinned"`
}

// HandleFrame implements hub.FrameHandler for msg.* and conv.pin frames.
func (a *App) HandleFrame(ctx context.Context, userID int64, deviceID string, f *wsproto.Frame) [][]byte {
	switch f.Cmd {
	case wsproto.CmdMsgSend:
		return a.wsMsgSend(ctx, userID, deviceID, f)
	case wsproto.CmdMsgRecall:
		return a.wsMsgRecall(ctx, userID, f)
	case wsproto.CmdMsgEdit:
		return a.wsMsgEdit(ctx, userID, f)
	case wsproto.CmdMsgRead:
		return a.wsMsgRead(ctx, userID, f)
	case wsproto.CmdMsgSync:
		return a.wsMsgSync(ctx, userID, f)
	case wsproto.CmdConvPin:
		return a.wsConvPin(ctx, userID, f)
	case wsproto.CmdCallInvite, wsproto.CmdCallAccept, wsproto.CmdCallReject,
		wsproto.CmdCallCand, wsproto.CmdCallHangup:
		if a.call == nil {
			return [][]byte{wsErrFrame(f.ReqID, errno.New(errno.InternalError, "通话服务未接入"))}
		}
		return a.call.HandleFrame(ctx, userID, deviceID, f)
	default:
		msg := "能力未开放"
		if !wsproto.IsKnownCmd(f.Cmd) {
			msg = "未知命令"
		}
		return [][]byte{wsproto.ErrorFrame(f.ReqID, errno.InvalidParam, msg)}
	}
}

func (a *App) wsMsgSend(ctx context.Context, userID int64, deviceID string, f *wsproto.Frame) [][]byte {
	var req wsSendReq
	if !decodeData(f, &req) {
		return [][]byte{wsErrFrame(f.ReqID, errno.New(errno.InvalidParam, "请求数据无效"))}
	}
	if msg := validateWSSend(&req); msg != "" {
		return [][]byte{wsErrFrame(f.ReqID, errno.New(errno.InvalidParam, msg))}
	}
	if a.conv == nil {
		return [][]byte{wsErrFrame(f.ReqID, errno.New(errno.InternalError, "会话服务未接入"))}
	}
	content, gerr := a.guardContent(ctx, userID, req.MsgType, req.Content)
	if gerr != nil {
		return [][]byte{wsErrFrame(f.ReqID, gerr)}
	}
	resp, err := a.conv.SendMessage(ctx, &convpb.SendMessageReq{
		ConversationID: req.ConversationID, SenderID: userID, DeviceID: deviceID,
		ClientMsgID: req.ClientMsgID, MsgType: req.MsgType, Content: content, ReplyToID: req.ReplyToID,
	})
	if err != nil {
		return [][]byte{wsErrFrame(f.ReqID, err)}
	}
	frame := encodeWS(wsproto.CmdMsgAck, f.ReqID, map[string]any{
		"conversationId": resp.ConversationID, "messageId": resp.MessageID,
		"seq": resp.Seq, "createdAt": resp.CreatedAt, "clientMsgId": req.ClientMsgID,
	})
	return [][]byte{frame}
}

func (a *App) wsMsgRecall(ctx context.Context, userID int64, f *wsproto.Frame) [][]byte {
	var req wsRecallReq
	if !decodeData(f, &req) || req.MessageID <= 0 {
		return [][]byte{wsErrFrame(f.ReqID, errno.New(errno.InvalidParam, "请求数据无效"))}
	}
	if a.conv == nil {
		return [][]byte{wsErrFrame(f.ReqID, errno.New(errno.InternalError, "会话服务未接入"))}
	}
	resp, err := a.conv.RecallMessage(ctx, &convpb.RecallMessageReq{UserID: userID, MessageID: req.MessageID})
	if err != nil {
		return [][]byte{wsErrFrame(f.ReqID, err)}
	}
	frame := encodeWS(wsproto.CmdMsgRecall, f.ReqID, map[string]any{
		"conversationId": resp.ConversationID, "messageId": resp.MessageID,
		"operatorId": resp.OperatorID, "recalledAt": resp.RecalledAt,
	})
	return [][]byte{frame}
}

func (a *App) wsMsgEdit(ctx context.Context, userID int64, f *wsproto.Frame) [][]byte {
	var req wsEditReq
	if !decodeData(f, &req) || req.MessageID <= 0 || len(req.Content) == 0 {
		return [][]byte{wsErrFrame(f.ReqID, errno.New(errno.InvalidParam, "请求数据无效"))}
	}
	if a.conv == nil {
		return [][]byte{wsErrFrame(f.ReqID, errno.New(errno.InternalError, "会话服务未接入"))}
	}
	resp, err := a.conv.EditMessage(ctx, &convpb.EditMessageReq{
		UserID: userID, MessageID: req.MessageID, Content: req.Content,
	})
	if err != nil {
		return [][]byte{wsErrFrame(f.ReqID, err)}
	}
	frame := encodeWS(wsproto.CmdMsgEdit, f.ReqID, map[string]any{
		"conversationId": resp.ConversationID, "messageId": resp.MessageID,
		"operatorId": resp.OperatorID, "editedAt": resp.EditedAt, "message": resp.Message,
	})
	return [][]byte{frame}
}

func (a *App) wsMsgRead(ctx context.Context, userID int64, f *wsproto.Frame) [][]byte {
	var req wsReadReq
	if !decodeData(f, &req) || req.ConversationID <= 0 || req.ReadSeq < 0 {
		return [][]byte{wsErrFrame(f.ReqID, errno.New(errno.InvalidParam, "请求数据无效"))}
	}
	if a.conv == nil {
		return [][]byte{wsErrFrame(f.ReqID, errno.New(errno.InternalError, "会话服务未接入"))}
	}
	resp, err := a.conv.MarkRead(ctx, &convpb.MarkReadReq{
		UserID: userID, ConversationID: req.ConversationID, ReadSeq: req.ReadSeq,
	})
	if err != nil {
		return [][]byte{wsErrFrame(f.ReqID, err)}
	}
	frame := encodeWS(wsproto.CmdMsgRead, f.ReqID, map[string]any{
		"conversationId": resp.ConversationID, "userId": resp.UserID, "readSeq": resp.ReadSeq,
	})
	return [][]byte{frame}
}

func (a *App) wsMsgSync(ctx context.Context, userID int64, f *wsproto.Frame) [][]byte {
	var req wsSyncReq
	if !decodeData(f, &req) || req.ConversationID <= 0 || req.AfterSeq < 0 || req.Limit <= 0 || req.Limit > wsSyncMaxLimit {
		return [][]byte{wsErrFrame(f.ReqID, errno.New(errno.InvalidParam, "请求数据无效"))}
	}
	if a.conv == nil {
		return [][]byte{wsErrFrame(f.ReqID, errno.New(errno.InternalError, "会话服务未接入"))}
	}
	resp, err := a.conv.SyncMessages(ctx, &convpb.SyncMessagesReq{
		UserID: userID,
		Items:  []convpb.SyncItem{{ConversationID: req.ConversationID, AfterSeq: req.AfterSeq, Limit: req.Limit}},
	})
	if err != nil {
		return [][]byte{wsErrFrame(f.ReqID, err)}
	}
	var frames [][]byte
	totalBytes := 0
	for _, result := range resp.Results {
		for i := range result.Messages {
			if len(frames) >= wsSyncMaxFrames {
				return frames
			}
			raw := encodeWS(wsproto.CmdMsgPush, f.ReqID, map[string]any{"message": result.Messages[i]})
			if totalBytes+len(raw) > wsSyncMaxBytes {
				return frames
			}
			totalBytes += len(raw)
			frames = append(frames, raw)
		}
	}
	return frames
}

const (
	wsSyncMaxLimit  = 200
	wsSyncMaxFrames = 500
	wsSyncMaxBytes  = 2 << 20
)

// validateWSSend checks the business fields required by msg.send before they
// reach the conversation RPC (GWRT-004).
func validateWSSend(req *wsSendReq) string {
	if req.ConversationID <= 0 || req.MsgType <= 0 || req.ReplyToID < 0 {
		return "会话或消息类型无效"
	}
	id := strings.TrimSpace(req.ClientMsgID)
	if id == "" || len(id) > 64 {
		return "clientMsgId 无效"
	}
	return ""
}

func (a *App) wsConvPin(ctx context.Context, userID int64, f *wsproto.Frame) [][]byte {
	var req wsPinReq
	if !decodeData(f, &req) || req.ConversationID <= 0 {
		return [][]byte{wsErrFrame(f.ReqID, errno.New(errno.InvalidParam, "请求数据无效"))}
	}
	if a.conv == nil {
		return [][]byte{wsErrFrame(f.ReqID, errno.New(errno.InternalError, "会话服务未接入"))}
	}
	resp, err := a.conv.PinConversation(ctx, &convpb.PinConversationReq{
		UserID: userID, ConversationID: req.ConversationID, Pinned: req.Pinned,
	})
	if err != nil {
		return [][]byte{wsErrFrame(f.ReqID, err)}
	}
	frame := encodeWS(wsproto.CmdConvUpdate, f.ReqID, map[string]any{
		"conversation": map[string]any{
			"id": resp.ConversationID, "pinned": resp.Pinned, "pinnedAt": resp.PinnedAt,
		},
	})
	return [][]byte{frame}
}

func decodeData(f *wsproto.Frame, v any) bool {
	if len(f.Data) == 0 {
		return false
	}
	return json.Unmarshal(f.Data, v) == nil
}

func encodeWS(cmd, reqID string, data any) []byte {
	raw, err := wsproto.Encode(cmd, reqID, data)
	if err != nil {
		return wsproto.ErrorFrame(reqID, errno.InternalError, "")
	}
	return raw
}

func wsErrFrame(reqID string, err error) []byte {
	e := errno.FromError(err)
	return wsproto.ErrorFrame(reqID, e.Code, e.Msg)
}
