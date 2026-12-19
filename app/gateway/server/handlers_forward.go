package server

import (
	"net/http"
	"strings"

	convpb "fim/app/conversation/rpc/pb"
	"fim/app/gateway/response"
	"fim/pkg/errno"
)

type forwardMessageReq struct {
	ConversationID int64  `json:"conversationId"`
	ClientMsgID    string `json:"clientMsgId"`
}

// handleForwardMessage forwards one normal message (text or rich media) into
// another conversation the caller belongs to. The source content is copied
// server-side after source membership is checked, so clients cannot reuse a
// file owned by another user through the normal send media guard.
func (a *App) handleForwardMessage(w http.ResponseWriter, r *http.Request) {
	c, messageID, ok := a.convCallerID(w, r)
	if !ok {
		return
	}
	var req forwardMessageReq
	if !decodeBody(w, r, &req) {
		return
	}
	if err := validateForwardReq(&req); err != nil {
		response.Write(w, r, nil, err)
		return
	}
	source, rpcErr := a.conv.GetMessage(r.Context(), &convpb.GetMessageReq{UserID: c.userID, MessageID: messageID})
	if a.rpcFailed(w, r, "conversation.GetMessage", rpcErr) {
		return
	}
	if err := validateForwardSource(source); err != nil {
		response.Write(w, r, nil, err)
		return
	}
	msg := source.Message
	ack, rpcErr := a.conv.SendMessage(r.Context(), &convpb.SendMessageReq{
		ConversationID: req.ConversationID,
		SenderID:       c.userID,
		DeviceID:       c.deviceID,
		ClientMsgID:    req.ClientMsgID,
		MsgType:        msg.MsgType,
		Content:        msg.Content,
		ReplyToID:      0,
	})
	if a.rpcFailed(w, r, "conversation.SendMessage", rpcErr) {
		return
	}
	a.respondSendAck(w, r, c.userID, ack)
}

func validateForwardReq(req *forwardMessageReq) error {
	if req.ConversationID <= 0 {
		return errno.New(errno.InvalidParam, "目标会话无效")
	}
	if strings.TrimSpace(req.ClientMsgID) == "" || len(req.ClientMsgID) > 64 {
		return errno.New(errno.InvalidParam, "clientMsgId 缺失或超长")
	}
	return nil
}

// validateForwardSource allows only normal, non-recalled text/rich-media
// messages (msg_type 1..5); system hints, recall tips and call records cannot
// be forwarded.
func validateForwardSource(resp *convpb.GetMessageResp) error {
	if resp == nil || resp.Message == nil {
		return errno.New(errno.MessageNotFound, "")
	}
	msg := resp.Message
	if msg.Status != 0 {
		return errno.New(errno.InvalidParam, "已撤回的消息不能转发")
	}
	if msg.MsgType < 1 || msg.MsgType > 5 {
		return errno.New(errno.InvalidParam, "该消息类型不支持转发")
	}
	return nil
}
