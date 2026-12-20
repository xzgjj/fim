package server

import (
	"encoding/json"
	"net/http"
	"strconv"

	convpb "fim/app/conversation/rpc/pb"
	"fim/app/gateway/response"
	"fim/pkg/errno"
)

type createSingleReq struct {
	PeerUserID int64 `json:"peerUserId"`
}

type sendMessageReq struct {
	ClientMsgID string          `json:"clientMsgId"`
	MsgType     int32           `json:"msgType"`
	Content     json.RawMessage `json:"content"`
	ReplyToID   int64           `json:"replyToId"`
}

type markReadReq struct {
	ReadSeq int64 `json:"readSeq"`
}

type pinReq struct {
	Pinned bool `json:"pinned"`
}

type syncReqItem struct {
	ConversationID int64 `json:"conversationId"`
	AfterSeq       int64 `json:"afterSeq"`
	Limit          int32 `json:"limit"`
}

type syncReq struct {
	Items []syncReqItem `json:"items"`
}

type convCaller struct {
	userID   int64
	deviceID string
}

// conversationCaller authenticates and checks the conversation dependency.
func (a *App) conversationCaller(w http.ResponseWriter, r *http.Request) (convCaller, bool) {
	caller, err := a.caller(r)
	if err != nil {
		response.Write(w, r, nil, err)
		return convCaller{}, false
	}
	if a.conv == nil {
		response.Write(w, r, nil, errno.New(errno.InternalError, "会话服务未接入"))
		return convCaller{}, false
	}
	return convCaller{userID: caller.UserID, deviceID: caller.DeviceID}, true
}

func (a *App) convCallerID(w http.ResponseWriter, r *http.Request) (convCaller, int64, bool) {
	c, ok := a.conversationCaller(w, r)
	if !ok {
		return convCaller{}, 0, false
	}
	id, ok := pathIDOrWrite(w, r)
	if !ok {
		return convCaller{}, 0, false
	}
	return c, id, true
}

func decodeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := response.Decode(r, v); err != nil {
		response.Write(w, r, nil, err)
		return false
	}
	return true
}

func pathIDOrWrite(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := pathID(r, "id")
	if err != nil {
		response.Write(w, r, nil, err)
		return 0, false
	}
	return id, true
}

func (a *App) rpcFailed(w http.ResponseWriter, r *http.Request, method string, err error) bool {
	if err == nil {
		return false
	}
	a.writeRPCError(w, r, method, err)
	return true
}

func (a *App) handleListConversations(w http.ResponseWriter, r *http.Request) {
	c, ok := a.conversationCaller(w, r)
	if !ok {
		return
	}
	limit, err := parseLimit(r.URL.Query().Get("limit"))
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	resp, rpcErr := a.conv.ListConversations(r.Context(), &convpb.ListConversationsReq{
		UserID: c.userID, Cursor: r.URL.Query().Get("cursor"), Limit: limit,
	})
	if a.rpcFailed(w, r, "conversation.ListConversations", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{"items": resp.Items, "hasMore": resp.HasMore, "nextCursor": resp.NextCursor}, nil)
}

func (a *App) handleCreateSingleConversation(w http.ResponseWriter, r *http.Request) {
	c, ok := a.conversationCaller(w, r)
	if !ok {
		return
	}
	var req createSingleReq
	if !decodeBody(w, r, &req) {
		return
	}
	resp, rpcErr := a.conv.CreateSingleConversation(r.Context(), &convpb.CreateSingleConversationReq{
		UserID: c.userID, PeerUserID: req.PeerUserID,
	})
	if a.rpcFailed(w, r, "conversation.CreateSingleConversation", rpcErr) {
		return
	}
	response.Write(w, r, map[string]int64{"conversationId": resp.ConversationID}, nil)
}

func (a *App) handleListMessages(w http.ResponseWriter, r *http.Request) {
	c, convID, ok := a.convCallerID(w, r)
	if !ok {
		return
	}
	before, err := parseOptionalInt64(r.URL.Query().Get("beforeSeq"))
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	limit, err := parseLimit(r.URL.Query().Get("limit"))
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	resp, rpcErr := a.conv.ListMessages(r.Context(), &convpb.ListMessagesReq{
		UserID: c.userID, ConversationID: convID, BeforeSeq: before, Limit: limit,
	})
	if a.rpcFailed(w, r, "conversation.ListMessages", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{"items": resp.Items, "hasMore": resp.HasMore, "nextCursor": resp.NextCursor}, nil)
}

func (a *App) handleSyncMessages(w http.ResponseWriter, r *http.Request) {
	c, ok := a.conversationCaller(w, r)
	if !ok {
		return
	}
	var req syncReq
	if !decodeBody(w, r, &req) {
		return
	}
	if len(req.Items) > maxSyncItems {
		response.Write(w, r, nil, errno.New(errno.InvalidParam, "同步项数量过多"))
		return
	}
	items := make([]convpb.SyncItem, 0, len(req.Items))
	for _, it := range req.Items {
		items = append(items, convpb.SyncItem{ConversationID: it.ConversationID, AfterSeq: it.AfterSeq, Limit: it.Limit})
	}
	resp, rpcErr := a.conv.SyncMessages(r.Context(), &convpb.SyncMessagesReq{UserID: c.userID, Items: items})
	if a.rpcFailed(w, r, "conversation.SyncMessages", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{"items": resp.Results}, nil)
}

func (a *App) handleSendMessageREST(w http.ResponseWriter, r *http.Request) {
	c, convID, ok := a.convCallerID(w, r)
	if !ok {
		return
	}
	var req sendMessageReq
	if !decodeBody(w, r, &req) {
		return
	}
	content, gerr := a.guardContent(r.Context(), c.userID, req.MsgType, req.Content)
	if gerr != nil {
		response.Write(w, r, nil, gerr)
		return
	}
	ack, rpcErr := a.conv.SendMessage(r.Context(), &convpb.SendMessageReq{
		ConversationID: convID, SenderID: c.userID, DeviceID: c.deviceID,
		ClientMsgID: req.ClientMsgID, MsgType: req.MsgType, Content: content, ReplyToID: req.ReplyToID,
	})
	if a.rpcFailed(w, r, "conversation.SendMessage", rpcErr) {
		return
	}
	a.respondSendAck(w, r, c.userID, ack)
}

// respondSendAck writes the sent message, re-reading it when an RPC ack only
// carries MessageID. Shared by normal send and single-message forward.
func (a *App) respondSendAck(w http.ResponseWriter, r *http.Request, callerUserID int64, ack *convpb.SendMessageResp) {
	if ack.Message != nil {
		response.Write(w, r, ack.Message, nil)
		return
	}
	msgResp, rpcErr := a.conv.GetMessage(r.Context(), &convpb.GetMessageReq{UserID: callerUserID, MessageID: ack.MessageID})
	if a.rpcFailed(w, r, "conversation.GetMessage", rpcErr) {
		return
	}
	response.Write(w, r, msgResp.Message, nil)
}

func (a *App) handleMarkRead(w http.ResponseWriter, r *http.Request) {
	c, convID, ok := a.convCallerID(w, r)
	if !ok {
		return
	}
	var req markReadReq
	if !decodeBody(w, r, &req) {
		return
	}
	resp, rpcErr := a.conv.MarkRead(r.Context(), &convpb.MarkReadReq{
		UserID: c.userID, ConversationID: convID, ReadSeq: req.ReadSeq,
	})
	if a.rpcFailed(w, r, "conversation.MarkRead", rpcErr) {
		return
	}
	response.Write(w, r, map[string]int64{"readSeq": resp.ReadSeq}, nil)
}

func (a *App) handlePinConversation(w http.ResponseWriter, r *http.Request) {
	c, convID, ok := a.convCallerID(w, r)
	if !ok {
		return
	}
	var req pinReq
	if !decodeBody(w, r, &req) {
		return
	}
	resp, rpcErr := a.conv.PinConversation(r.Context(), &convpb.PinConversationReq{
		UserID: c.userID, ConversationID: convID, Pinned: req.Pinned,
	})
	if a.rpcFailed(w, r, "conversation.PinConversation", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{
		"conversationId": resp.ConversationID, "pinned": resp.Pinned, "pinnedAt": resp.PinnedAt,
	}, nil)
}

func (a *App) handleDeleteConversation(w http.ResponseWriter, r *http.Request) {
	c, convID, ok := a.convCallerID(w, r)
	if !ok {
		return
	}
	_, rpcErr := a.conv.DeleteConversation(r.Context(), &convpb.DeleteConversationReq{
		UserID: c.userID, ConversationID: convID,
	})
	if a.rpcFailed(w, r, "conversation.DeleteConversation", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{}, nil)
}

func (a *App) handleRecallMessageREST(w http.ResponseWriter, r *http.Request) {
	c, msgID, ok := a.convCallerID(w, r)
	if !ok {
		return
	}
	resp, rpcErr := a.conv.RecallMessage(r.Context(), &convpb.RecallMessageReq{UserID: c.userID, MessageID: msgID})
	if a.rpcFailed(w, r, "conversation.RecallMessage", rpcErr) {
		return
	}
	response.Write(w, r, map[string]int64{"messageId": resp.MessageID, "recalledAt": resp.RecalledAt}, nil)
}

type editMessageReq struct {
	Content json.RawMessage `json:"content"`
}

func (a *App) handleEditMessageREST(w http.ResponseWriter, r *http.Request) {
	c, msgID, ok := a.convCallerID(w, r)
	if !ok {
		return
	}
	var req editMessageReq
	if !decodeBody(w, r, &req) {
		return
	}
	resp, rpcErr := a.conv.EditMessage(r.Context(), &convpb.EditMessageReq{
		UserID: c.userID, MessageID: msgID, Content: req.Content,
	})
	if a.rpcFailed(w, r, "conversation.EditMessage", rpcErr) {
		return
	}
	if resp.Message != nil {
		response.Write(w, r, resp.Message, nil)
		return
	}
	msgResp, rpcErr := a.conv.GetMessage(r.Context(), &convpb.GetMessageReq{UserID: c.userID, MessageID: msgID})
	if a.rpcFailed(w, r, "conversation.GetMessage", rpcErr) {
		return
	}
	response.Write(w, r, msgResp.Message, nil)
}

func (a *App) handleGetMessageREST(w http.ResponseWriter, r *http.Request) {
	c, msgID, ok := a.convCallerID(w, r)
	if !ok {
		return
	}
	resp, rpcErr := a.conv.GetMessage(r.Context(), &convpb.GetMessageReq{UserID: c.userID, MessageID: msgID})
	if a.rpcFailed(w, r, "conversation.GetMessage", rpcErr) {
		return
	}
	response.Write(w, r, resp.Message, nil)
}

func (a *App) handleGetPresence(w http.ResponseWriter, r *http.Request) {
	caller, err := a.caller(r)
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	targetID, err := pathID(r, "id")
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	if targetID != caller.UserID {
		// Other users' online status is hidden by product policy: never query
		// presence or expose online / lastActiveAt to peers.
		response.Write(w, r, PresenceState{UserID: targetID, Hidden: true}, nil)
		return
	}
	if a.presence == nil {
		response.Write(w, r, PresenceState{UserID: targetID}, nil)
		return
	}
	state, qErr := a.presence.QueryPresence(r.Context(), caller.UserID, targetID)
	if a.rpcFailed(w, r, "presence.Query", qErr) {
		return
	}
	response.Write(w, r, state, nil)
}

func pathID(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(pathParam(r, name), 10, 64)
	if err != nil || id <= 0 {
		return 0, errno.New(errno.InvalidParam, "ID 不合法")
	}
	return id, nil
}

// Pagination is validated uniformly across REST endpoints (GWHTTP-003):
// omitted -> downstream default; otherwise 1..maxPageLimit.
const (
	maxPageLimit = 200
	maxSyncItems = 100
)

func parseLimit(raw string) (int32, error) {
	if raw == "" {
		return 0, nil
	}
	v, err := strconv.ParseInt(raw, 10, 32)
	if err != nil || v <= 0 || v > maxPageLimit {
		return 0, errno.New(errno.InvalidParam, "limit 不合法")
	}
	return int32(v), nil
}

func parseOptionalInt64(raw string) (int64, error) {
	if raw == "" {
		return 0, nil
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v < 0 {
		return 0, errno.New(errno.InvalidParam, "参数不合法")
	}
	return v, nil
}

func parsePageNumber(raw string) (int32, error) {
	if raw == "" {
		return 0, nil
	}
	v, err := strconv.ParseInt(raw, 10, 32)
	if err != nil || v < 0 {
		return 0, errno.New(errno.InvalidParam, "page 不合法")
	}
	return int32(v), nil
}
