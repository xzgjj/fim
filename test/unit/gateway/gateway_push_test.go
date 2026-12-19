package gateway_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	convpb "fim/app/conversation/rpc/pb"
	"fim/app/gateway/config"
	"fim/app/gateway/push"
	"fim/app/gateway/rpcapi"
	"fim/app/gateway/server"
	"fim/pkg/errno"
	"fim/pkg/imdto"
	"fim/pkg/ratelimit"
	"fim/pkg/wsproto"
	"fim/test/helpers/fakes"
)

func newMiniredis(t *testing.T) *miniredis.Miniredis { return miniredis.RunT(t) }

func newRedisClient(t *testing.T, mr *miniredis.Miniredis) *redis.Client {
	t.Helper()
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr(), MaxRetries: -1, DialTimeout: 50 * time.Millisecond})
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

func testGatewayConfig() config.Config {
	return config.Config{
		Name: "fim-gateway",
		HTTP: config.HTTPConfig{MaxBodyBytes: 1024, AllowOrigins: []string{"http://allowed.test"}},
		RateLimit: config.RateLimitConfig{
			LoginIP:      ratelimit.Rule{Limit: 100, Window: time.Minute},
			LoginAccount: ratelimit.Rule{Limit: 100, Window: time.Minute},
			APIUser:      ratelimit.Rule{Limit: 100, Window: time.Minute},
			WSHandshake:  ratelimit.Rule{Limit: 100, Window: time.Minute},
		},
	}
}

type fakeConvClient struct {
	lastSend       *convpb.SendMessageReq
	lastSync       *convpb.SyncMessagesReq
	lastRead       *convpb.MarkReadReq
	lastPin        *convpb.PinConversationReq
	lastRecall     *convpb.RecallMessageReq
	lastEdit       *convpb.EditMessageReq
	lastGet        *convpb.GetMessageReq
	lastCallRecord *convpb.AppendCallRecordReq
	lastListMsg    *convpb.ListMessagesReq
	lastDelete     *convpb.DeleteConversationReq
	lastChatFiles  *convpb.ListChatFilesReq
	lastAddFav     *convpb.AddFavoriteReq
	lastListFav    *convpb.ListFavoritesReq
	lastDelFav     *convpb.DeleteFavoriteReq
	sendErr        error
	listErr        error
	syncErr        error
	readErr        error
	pinErr         error
	recallErr      error
	editErr        error
	getErr         error
	deleteErr      error
	message        *imdto.MessageDTO
	messages       map[int64]*imdto.MessageDTO
	syncMessages   []imdto.MessageDTO
}

func (f *fakeConvClient) SendMessage(_ context.Context, req *convpb.SendMessageReq) (*convpb.SendMessageResp, error) {
	f.lastSend = req
	if f.sendErr != nil {
		return nil, f.sendErr
	}
	return &convpb.SendMessageResp{MessageID: 100, Seq: 7, ConversationID: req.ConversationID, CreatedAt: 1700}, nil
}

func (f *fakeConvClient) RecallMessage(_ context.Context, req *convpb.RecallMessageReq) (*convpb.RecallMessageResp, error) {
	f.lastRecall = req
	if f.recallErr != nil {
		return nil, f.recallErr
	}
	return &convpb.RecallMessageResp{MessageID: req.MessageID, ConversationID: 5, OperatorID: req.UserID, RecalledAt: 1800}, nil
}

func (f *fakeConvClient) EditMessage(_ context.Context, req *convpb.EditMessageReq) (*convpb.EditMessageResp, error) {
	f.lastEdit = req
	if f.editErr != nil {
		return nil, f.editErr
	}
	dto := imdto.MessageDTO{ID: req.MessageID, ConversationID: 5, Seq: 7, SenderID: req.UserID, MsgType: 1, Content: req.Content, EditedAt: 1800}
	return &convpb.EditMessageResp{
		MessageID: req.MessageID, ConversationID: 5, OperatorID: req.UserID, EditedAt: 1800, Message: &dto,
	}, nil
}

func (f *fakeConvClient) MarkRead(_ context.Context, req *convpb.MarkReadReq) (*convpb.MarkReadResp, error) {
	f.lastRead = req
	if f.readErr != nil {
		return nil, f.readErr
	}
	return &convpb.MarkReadResp{ConversationID: req.ConversationID, UserID: req.UserID, ReadSeq: req.ReadSeq}, nil
}

func (f *fakeConvClient) SyncMessages(_ context.Context, req *convpb.SyncMessagesReq) (*convpb.SyncMessagesResp, error) {
	f.lastSync = req
	if f.syncErr != nil {
		return nil, f.syncErr
	}
	return &convpb.SyncMessagesResp{Results: []convpb.SyncResult{{
		ConversationID: 5, LastSeq: 9, HasMore: false, Messages: f.syncMessages,
	}}}, nil
}

func (f *fakeConvClient) ListMessages(_ context.Context, req *convpb.ListMessagesReq) (*convpb.ListMessagesResp, error) {
	f.lastListMsg = req
	if f.listErr != nil {
		return nil, f.listErr
	}
	return &convpb.ListMessagesResp{Items: []imdto.MessageDTO{{ID: 1, ConversationID: req.ConversationID}}, HasMore: true, NextCursor: 1}, nil
}

func (f *fakeConvClient) ListConversations(_ context.Context, _ *convpb.ListConversationsReq) (*convpb.ListConversationsResp, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return &convpb.ListConversationsResp{Items: []imdto.ConversationDTO{{ID: 5, Type: 1}}, HasMore: true, NextCursor: "c2"}, nil
}

func (f *fakeConvClient) CreateSingleConversation(_ context.Context, _ *convpb.CreateSingleConversationReq) (*convpb.CreateSingleConversationResp, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return &convpb.CreateSingleConversationResp{ConversationID: 5}, nil
}

func (f *fakeConvClient) PinConversation(_ context.Context, req *convpb.PinConversationReq) (*convpb.PinConversationResp, error) {
	f.lastPin = req
	if f.pinErr != nil {
		return nil, f.pinErr
	}
	return &convpb.PinConversationResp{ConversationID: req.ConversationID, Pinned: req.Pinned, PinnedAt: 1900}, nil
}

func (f *fakeConvClient) DeleteConversation(_ context.Context, req *convpb.DeleteConversationReq) (*convpb.DeleteConversationResp, error) {
	f.lastDelete = req
	if f.deleteErr != nil {
		return nil, f.deleteErr
	}
	return &convpb.DeleteConversationResp{}, nil
}

func (f *fakeConvClient) GetMessage(_ context.Context, req *convpb.GetMessageReq) (*convpb.GetMessageResp, error) {
	f.lastGet = req
	if f.getErr != nil {
		return nil, f.getErr
	}
	if f.messages != nil {
		if msg, ok := f.messages[req.MessageID]; ok {
			return &convpb.GetMessageResp{Message: msg}, nil
		}
	}
	if f.message != nil {
		return &convpb.GetMessageResp{Message: f.message}, nil
	}
	return &convpb.GetMessageResp{Message: &imdto.MessageDTO{ID: req.MessageID, ConversationID: 5, Seq: 7}}, nil
}

func (f *fakeConvClient) AppendCallRecord(_ context.Context, req *convpb.AppendCallRecordReq) (*convpb.AppendCallRecordResp, error) {
	f.lastCallRecord = req
	if f.sendErr != nil {
		return nil, f.sendErr
	}
	return &convpb.AppendCallRecordResp{MessageID: 200, Seq: 8, ConversationID: 5, CreatedAt: 1700}, nil
}

func (f *fakeConvClient) ListChatFiles(_ context.Context, req *convpb.ListChatFilesReq) (*convpb.ListChatFilesResp, error) {
	f.lastChatFiles = req
	if f.listErr != nil {
		return nil, f.listErr
	}
	return &convpb.ListChatFilesResp{
		Items: []convpb.ChatFileDTO{{
			MessageID: 11, ConversationID: 5, SenderID: 7, MsgType: 3,
			Content: []byte(`{"fileId":9,"name":"spec.pdf","size":1024}`), CreatedAt: 1700,
		}},
		HasMore: true, NextCursor: 11,
	}, nil
}

func (f *fakeConvClient) AddFavorite(_ context.Context, req *convpb.AddFavoriteReq) (*convpb.AddFavoriteResp, error) {
	f.lastAddFav = req
	if f.listErr != nil {
		return nil, f.listErr
	}
	return &convpb.AddFavoriteResp{Favorite: &convpb.FavoriteDTO{
		FavoriteID: 31, MessageID: req.MessageID, ConversationID: 5, SenderID: 7, MsgType: 1,
		Content: []byte(`{"text":"hello"}`), CreatedAt: 1700,
	}}, nil
}

func (f *fakeConvClient) ListFavorites(_ context.Context, req *convpb.ListFavoritesReq) (*convpb.ListFavoritesResp, error) {
	f.lastListFav = req
	if f.listErr != nil {
		return nil, f.listErr
	}
	return &convpb.ListFavoritesResp{
		Items:      []convpb.FavoriteDTO{{FavoriteID: 31, MessageID: 11, ConversationID: 5, MsgType: 1, CreatedAt: 1700}},
		HasMore:    false,
		NextCursor: 31,
	}, nil
}

func (f *fakeConvClient) DeleteFavorite(_ context.Context, req *convpb.DeleteFavoriteReq) (*convpb.DeleteFavoriteResp, error) {
	f.lastDelFav = req
	if f.listErr != nil {
		return nil, f.listErr
	}
	return &convpb.DeleteFavoriteResp{FavoriteID: req.FavoriteID}, nil
}

type fakePresence struct {
	state server.PresenceState
	err   error
}

func (f fakePresence) QueryPresence(_ context.Context, callerID, targetID int64) (server.PresenceState, error) {
	if f.err != nil {
		return server.PresenceState{}, f.err
	}
	st := f.state
	st.UserID = targetID
	return st, nil
}

func newGWConv(t *testing.T, conv server.ConversationClient, presence server.PresenceQuerier) (*gwHarness, *fakeConvClient) {
	t.Helper()
	mr := newMiniredis(t)
	rdb := newRedisClient(t, mr)
	cfg := testGatewayConfig()
	key := testKey(t)
	auth := &fakes.GatewayAuth{}
	users := &fakes.GatewayUsers{}
	app, err := server.New(server.Options{
		Config: cfg, Redis: rdb, Auth: auth, Users: users, Conv: conv, Presence: presence,
		PublicKey: &key.PublicKey,
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	fc, _ := conv.(*fakeConvClient)
	return &gwHarness{t: t, app: app, auth: auth, users: users, mr: mr, rdb: rdb, key: key}, fc
}

func (h *gwHarness) authed(t *testing.T, uid, sid int64) func(*http.Request) {
	t.Helper()
	h.markSession(sid)
	return withDevice(testDevice, bearer(h.token(t, uid, testDevice, sid)))
}

func decodeData(t *testing.T, env envelope, v any) {
	t.Helper()
	mustNoErr(t, json.Unmarshal(env.Data, v), "decode data")
}

func TestGatewayConversationRESTList(t *testing.T) {
	conv := &fakeConvClient{}
	h, _ := newGWConv(t, conv, nil)
	auth := h.authed(t, 1, 77)

	env := parseEnv(t, h.do(http.MethodGet, "/api/v1/conversations?limit=20", nil, auth))
	mustTrue(t, env.Code == 0, "list conversations: %+v", env)
	var list struct {
		Items      []imdto.ConversationDTO `json:"items"`
		HasMore    bool                    `json:"hasMore"`
		NextCursor string                  `json:"nextCursor"`
	}
	decodeData(t, env, &list)
	mustTrue(t, len(list.Items) == 1, "items=%d", len(list.Items))
	mustTrue(t, list.HasMore && list.NextCursor == "c2", "page=%+v", list)

	env = parseEnv(t, h.do(http.MethodPost, "/api/v1/conversations/single", map[string]any{"peerUserId": 2}, auth))
	mustTrue(t, env.Code == 0, "create single: %+v", env)
	var created map[string]int64
	decodeData(t, env, &created)
	mustTrue(t, created["conversationId"] == 5, "created=%v", created)

	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/conversations/5/messages?beforeSeq=10&limit=5", nil, auth))
	mustTrue(t, env.Code == 0, "list messages: %+v", env)
	mustTrue(t, conv.lastListMsg.BeforeSeq == 10, "beforeSeq=%d", conv.lastListMsg.BeforeSeq)
	mustTrue(t, conv.lastListMsg.Limit == 5 && conv.lastListMsg.ConversationID == 5, "req=%+v", conv.lastListMsg)

	env = parseEnv(t, h.do(http.MethodPost, "/api/v1/conversations/sync", map[string]any{
		"items": []map[string]any{{"conversationId": 5, "afterSeq": 3, "limit": 50}},
	}, auth))
	mustTrue(t, env.Code == 0, "sync: %+v", env)
	mustTrue(t, len(conv.lastSync.Items) == 1 && conv.lastSync.Items[0].AfterSeq == 3, "sync req=%+v", conv.lastSync)
	var syncData struct {
		Items []struct {
			LastSeq  int64 `json:"lastSeq"`
			Messages []any `json:"messages"`
		} `json:"items"`
	}
	decodeData(t, env, &syncData)
	mustTrue(t, len(syncData.Items) == 1 && syncData.Items[0].LastSeq == 9, "sync data=%+v", syncData)
}

func TestGatewayConversationRESTSendMessage(t *testing.T) {
	conv := &fakeConvClient{message: &imdto.MessageDTO{
		ID: 100, ConversationID: 5, Seq: 7, SenderID: 1, Content: json.RawMessage(`{"text":"hello"}`),
	}}
	h, _ := newGWConv(t, conv, nil)
	auth := h.authed(t, 1, 77)
	env := parseEnv(t, h.do(http.MethodPost, "/api/v1/conversations/5/messages", map[string]any{
		"clientMsgId": "c-1", "msgType": 1, "content": map[string]string{"text": "hello"},
	}, auth))
	mustTrue(t, env.Code == 0, "send REST: %+v", env)
	mustTrue(t, conv.lastSend.SenderID == 1 && conv.lastSend.DeviceID == testDevice, "send req=%+v", conv.lastSend)
	mustTrue(t, conv.lastSend.ClientMsgID == "c-1" && conv.lastGet.MessageID == 100, "send/get=%+v", conv.lastSend)
	var msg imdto.MessageDTO
	decodeData(t, env, &msg)
	mustTrue(t, msg.ID == 100 && msg.Seq == 7, "send resp=%+v", msg)
}

func TestGatewayConversationRESTStateChanges(t *testing.T) {
	conv := &fakeConvClient{message: &imdto.MessageDTO{ID: 100, ConversationID: 5, Seq: 7}}
	h, _ := newGWConv(t, conv, fakePresence{state: server.PresenceState{UserID: 2, Online: true, LastActiveAt: 123}})
	auth := h.authed(t, 1, 77)

	env := parseEnv(t, h.do(http.MethodPost, "/api/v1/conversations/5/read", map[string]any{"readSeq": 6}, auth))
	mustTrue(t, env.Code == 0, "read: %+v", env)
	mustTrue(t, conv.lastRead.ReadSeq == 6 && conv.lastRead.UserID == 1, "read req=%+v", conv.lastRead)

	env = parseEnv(t, h.do(http.MethodPut, "/api/v1/conversations/5/pin", map[string]any{"pinned": true}, auth))
	mustTrue(t, env.Code == 0, "pin: %+v", env)
	mustTrue(t, conv.lastPin.Pinned && conv.lastPin.UserID == 1, "pin req=%+v", conv.lastPin)

	env = parseEnv(t, h.do(http.MethodPost, "/api/v1/messages/100/recall", nil, auth))
	mustTrue(t, env.Code == 0, "recall: %+v", env)
	mustTrue(t, conv.lastRecall.MessageID == 100 && conv.lastRecall.UserID == 1, "recall req=%+v", conv.lastRecall)

	env = parseEnv(t, h.do(http.MethodPost, "/api/v1/messages/100/edit", map[string]any{"content": map[string]string{"text": "edited"}}, auth))
	mustTrue(t, env.Code == 0, "edit: %+v", env)
	mustTrue(t, conv.lastEdit.MessageID == 100 && conv.lastEdit.UserID == 1 && string(conv.lastEdit.Content) == `{"text":"edited"}`, "edit req=%+v", conv.lastEdit)
	var edited imdto.MessageDTO
	decodeData(t, env, &edited)
	mustTrue(t, edited.ID == 100 && edited.EditedAt == 1800 && string(edited.Content) == `{"text":"edited"}`, "edit data=%+v", edited)

	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/messages/100", nil, auth))
	mustTrue(t, env.Code == 0, "get message: %+v", env)

	env = parseEnv(t, h.do(http.MethodDelete, "/api/v1/conversations/5", nil, auth))
	mustTrue(t, env.Code == 0, "delete: %+v", env)
	mustTrue(t, conv.lastDelete.ConversationID == 5, "delete req=%+v", conv.lastDelete)
}

func TestGatewayPresenceREST(t *testing.T) {
	h, _ := newGWConv(t, &fakeConvClient{}, fakePresence{state: server.PresenceState{UserID: 2, Online: true, LastActiveAt: 123}})
	auth := h.authed(t, 1, 77)
	// 其他用户的在线状态隐藏：即使底层在线，也只返回 hidden 占位且不泄露 online/lastActiveAt。
	env := parseEnv(t, h.do(http.MethodGet, "/api/v1/users/2/presence", nil, auth))
	mustTrue(t, env.Code == 0, "presence: %+v", env)
	var ps server.PresenceState
	decodeData(t, env, &ps)
	mustTrue(t, ps.UserID == 2 && ps.Hidden && !ps.Online && ps.LastActiveAt == 0, "hidden presence data=%+v", ps)

	// 查询自己仍可读取真实在线态（内部/调试用途）。
	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/users/1/presence", nil, auth))
	mustTrue(t, env.Code == 0, "self presence: %+v", env)
	var self server.PresenceState
	decodeData(t, env, &self)
	mustTrue(t, self.UserID == 1 && !self.Hidden && self.Online && self.LastActiveAt == 123, "self presence data=%+v", self)
}

func TestGatewayConversationRESTValidationErrors(t *testing.T) {
	h, _ := newGWConv(t, &fakeConvClient{}, nil)
	auth := h.authed(t, 1, 77)
	env := parseEnv(t, h.do(http.MethodGet, "/api/v1/conversations/abc/messages", nil, auth))
	mustTrue(t, env.Code == int(errno.InvalidParam), "bad id code=%d", env.Code)
	env = parseEnv(t, h.do(http.MethodPost, "/api/v1/conversations/single", "{bad", auth))
	mustTrue(t, env.Code == int(errno.InvalidParam), "bad body code=%d", env.Code)
	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/conversations?limit=x", nil, auth))
	mustTrue(t, env.Code == int(errno.InvalidParam), "bad limit code=%d", env.Code)
	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/conversations/5/messages?beforeSeq=-1", nil, auth))
	mustTrue(t, env.Code == int(errno.InvalidParam), "bad beforeSeq code=%d", env.Code)
}

func TestGatewayConversationRESTRPCErrorMapping(t *testing.T) {
	conv := &fakeConvClient{sendErr: errno.New(errno.Forbidden, "")}
	h, _ := newGWConv(t, conv, fakePresence{err: errno.New(errno.InternalError, "")})
	auth := h.authed(t, 1, 77)
	cases := []struct {
		setup        func()
		method, path string
		body         any
		code         errno.Code
	}{
		{func() {}, http.MethodPost, "/api/v1/conversations/5/messages", map[string]any{"clientMsgId": "c", "msgType": 1, "content": map[string]string{"text": "x"}}, errno.Forbidden},
		{func() { conv.listErr = errno.New(errno.ConversationNotFound, "") }, http.MethodGet, "/api/v1/conversations", nil, errno.ConversationNotFound},
		{func() { conv.syncErr = errno.New(errno.InvalidParam, "") }, http.MethodPost, "/api/v1/conversations/sync", map[string]any{"items": []any{}}, errno.InvalidParam},
		{func() { conv.readErr = errno.New(errno.Forbidden, "") }, http.MethodPost, "/api/v1/conversations/5/read", map[string]any{"readSeq": 1}, errno.Forbidden},
		{func() { conv.pinErr = errno.New(errno.InvalidParam, "") }, http.MethodPut, "/api/v1/conversations/5/pin", map[string]any{"pinned": true}, errno.InvalidParam},
		{func() { conv.recallErr = errno.New(errno.RecallExpired, "") }, http.MethodPost, "/api/v1/messages/100/recall", nil, errno.RecallExpired},
		{func() { conv.editErr = errno.New(errno.EditExpired, "") }, http.MethodPost, "/api/v1/messages/100/edit", map[string]any{"content": map[string]string{"text": "x"}}, errno.EditExpired},
		{func() { conv.getErr = errno.New(errno.MessageNotFound, "") }, http.MethodGet, "/api/v1/messages/100", nil, errno.MessageNotFound},
		{func() { conv.deleteErr = errno.New(errno.GroupPermissionDenied, "") }, http.MethodDelete, "/api/v1/conversations/5", nil, errno.GroupPermissionDenied},
		{func() {}, http.MethodGet, "/api/v1/users/2/presence", nil, errno.InternalError},
	}
	for _, c := range cases {
		c.setup()
		env := parseEnv(t, h.do(c.method, c.path, c.body, auth))
		mustTrue(t, env.Code == int(c.code), "%s %s code=%d want=%d", c.method, c.path, env.Code, c.code)
	}
}

func TestGatewayConversationRESTNilDependencies(t *testing.T) {
	hNil, _ := newGWConv(t, nil, nil)
	auth := hNil.authed(t, 1, 78)
	env := parseEnv(t, hNil.do(http.MethodGet, "/api/v1/conversations", nil, auth))
	mustTrue(t, env.Code == int(errno.InternalError), "nil conv code=%d", env.Code)
	// Presence nil degrades to offline rather than failing the request.
	env = parseEnv(t, hNil.do(http.MethodGet, "/api/v1/users/2/presence", nil, auth))
	mustTrue(t, env.Code == 0, "nil presence code=%d", env.Code)
	var ps server.PresenceState
	decodeData(t, env, &ps)
	mustTrue(t, ps.UserID == 2 && !ps.Online && ps.Hidden, "nil presence data=%+v", ps)
}

func wsFrame(t *testing.T, cmd, reqID string, data any) *wsproto.Frame {
	t.Helper()
	raw, err := wsproto.Encode(cmd, reqID, data)
	if err != nil {
		t.Fatalf("encode frame: %v", err)
	}
	f, err := wsproto.Decode(raw, 1<<20)
	if err != nil {
		t.Fatalf("decode frame: %v", err)
	}
	return f
}

func mustOneFrame(t *testing.T, out [][]byte) (wsproto.Frame, map[string]any) {
	t.Helper()
	if len(out) != 1 {
		t.Fatalf("want 1 frame, got %d", len(out))
	}
	return frameCmd(t, out[0])
}

func TestGatewayWSHandleFrameSendRecallRead(t *testing.T) {
	conv := &fakeConvClient{}
	h, _ := newGWConv(t, conv, nil)
	ctx := context.Background()
	out := h.app.HandleFrame(ctx, 1, "d1", wsFrame(t, wsproto.CmdMsgSend, "r1", map[string]any{
		"conversationId": 5, "clientMsgId": "c-1", "msgType": 1, "content": map[string]string{"text": "hi"},
	}))
	f, data := mustOneFrame(t, out)
	mustTrue(t, f.Cmd == wsproto.CmdMsgAck && f.ReqID == "r1", "ack frame: %+v", f)
	mustTrue(t, data["messageId"].(float64) == 100 && data["seq"].(float64) == 7, "ack data: %v", data)
	mustTrue(t, data["clientMsgId"] == "c-1" && data["createdAt"].(float64) == 1700, "ack data: %v", data)
	mustTrue(t, conv.lastSend.SenderID == 1 && conv.lastSend.DeviceID == "d1", "send req: %+v", conv.lastSend)

	out = h.app.HandleFrame(ctx, 1, "d1", wsFrame(t, wsproto.CmdMsgRecall, "r2", map[string]any{"messageId": 100}))
	f, data = mustOneFrame(t, out)
	mustTrue(t, f.Cmd == wsproto.CmdMsgRecall, "recall frame: %+v", f)
	mustTrue(t, data["messageId"].(float64) == 100 && data["operatorId"].(float64) == 1, "recall data: %v", data)
	mustTrue(t, data["recalledAt"].(float64) == 1800, "recall data: %v", data)

	out = h.app.HandleFrame(ctx, 1, "d1", wsFrame(t, wsproto.CmdMsgEdit, "r2e", map[string]any{
		"messageId": 100, "content": map[string]string{"text": "edited"},
	}))
	f, data = mustOneFrame(t, out)
	mustTrue(t, f.Cmd == wsproto.CmdMsgEdit && f.ReqID == "r2e", "edit frame: %+v", f)
	mustTrue(t, data["messageId"].(float64) == 100 && data["operatorId"].(float64) == 1 && data["editedAt"].(float64) == 1800, "edit data: %v", data)
	mustTrue(t, data["message"].(map[string]any)["editedAt"].(float64) == 1800, "edit message: %v", data["message"])
	mustTrue(t, conv.lastEdit.MessageID == 100 && conv.lastEdit.UserID == 1, "edit req: %+v", conv.lastEdit)

	out = h.app.HandleFrame(ctx, 1, "d1", wsFrame(t, wsproto.CmdMsgRead, "r3", map[string]any{"conversationId": 5, "readSeq": 6}))
	f, data = mustOneFrame(t, out)
	mustTrue(t, f.Cmd == wsproto.CmdMsgRead, "read frame: %+v", f)
	mustTrue(t, data["readSeq"].(float64) == 6 && data["userId"].(float64) == 1, "read data: %v", data)
	mustTrue(t, data["conversationId"].(float64) == 5, "read data: %v", data)
}

func TestGatewayWSHandleFrameSyncAndPin(t *testing.T) {
	conv := &fakeConvClient{syncMessages: []imdto.MessageDTO{{ID: 8, ConversationID: 5, Seq: 8}}}
	h, _ := newGWConv(t, conv, nil)
	ctx := context.Background()
	out := h.app.HandleFrame(ctx, 1, "d1", wsFrame(t, wsproto.CmdMsgSync, "r4", map[string]any{"conversationId": 5, "afterSeq": 7, "limit": 50}))
	mustTrue(t, len(out) == 1, "sync frames=%d", len(out))
	f, data := frameCmd(t, out[0])
	mustTrue(t, f.Cmd == wsproto.CmdMsgPush && f.ReqID == "r4", "sync frame: %+v", f)
	mustTrue(t, data["message"].(map[string]any)["id"].(float64) == 8, "sync data: %v", data)
	mustTrue(t, conv.lastSync.Items[0].AfterSeq == 7 && conv.lastSync.UserID == 1, "sync req: %+v", conv.lastSync)

	out = h.app.HandleFrame(ctx, 1, "d1", wsFrame(t, wsproto.CmdConvPin, "r5", map[string]any{"conversationId": 5, "pinned": true}))
	f, data = mustOneFrame(t, out)
	convData, _ := data["conversation"].(map[string]any)
	mustTrue(t, f.Cmd == wsproto.CmdConvUpdate, "pin frame: %+v", f)
	mustTrue(t, convData["pinned"] == true && convData["pinnedAt"].(float64) == 1900, "pin data: %v", data)
}

func TestGatewayWSHandleFrameErrors(t *testing.T) {
	conv := &fakeConvClient{}
	h, _ := newGWConv(t, conv, nil)
	ctx := context.Background()
	f, data := mustOneFrame(t, h.app.HandleFrame(ctx, 1, "d1", wsFrame(t, wsproto.CmdMsgSend, "r6", "not-an-object")))
	mustTrue(t, f.Cmd == wsproto.CmdError && data["code"].(float64) == float64(errno.InvalidParam), "malformed: %+v %v", f, data)
	empty := &wsproto.Frame{Cmd: wsproto.CmdMsgRead, ReqID: "r7"}
	f, data = mustOneFrame(t, h.app.HandleFrame(ctx, 1, "d1", empty))
	mustTrue(t, f.Cmd == wsproto.CmdError && data["code"].(float64) == float64(errno.InvalidParam), "empty: %+v %v", f, data)

	conv.sendErr = errno.New(errno.Forbidden, "")
	f, data = mustOneFrame(t, h.app.HandleFrame(ctx, 1, "d1", wsFrame(t, wsproto.CmdMsgSend, "r8", map[string]any{
		"conversationId": 5, "clientMsgId": "c-2", "msgType": 1, "content": map[string]string{"text": "x"},
	})))
	mustTrue(t, f.Cmd == wsproto.CmdError && data["code"].(float64) == float64(errno.Forbidden), "rpc err: %+v %v", f, data)
	conv.recallErr = errno.New(errno.MessageNotFound, "")
	f, _ = mustOneFrame(t, h.app.HandleFrame(ctx, 1, "d1", wsFrame(t, wsproto.CmdMsgRecall, "r9", map[string]any{"messageId": 1})))
	mustTrue(t, f.Cmd == wsproto.CmdError, "recall err: %+v", f)
	conv.readErr = errno.New(errno.InvalidParam, "")
	f, _ = mustOneFrame(t, h.app.HandleFrame(ctx, 1, "d1", wsFrame(t, wsproto.CmdMsgRead, "r10", map[string]any{"conversationId": 5, "readSeq": 1})))
	mustTrue(t, f.Cmd == wsproto.CmdError, "read err: %+v", f)
	conv.syncErr = errno.New(errno.InternalError, "")
	f, _ = mustOneFrame(t, h.app.HandleFrame(ctx, 1, "d1", wsFrame(t, wsproto.CmdMsgSync, "r11", map[string]any{"conversationId": 5, "afterSeq": 1})))
	mustTrue(t, f.Cmd == wsproto.CmdError, "sync err: %+v", f)
	conv.pinErr = errno.New(errno.Forbidden, "")
	f, _ = mustOneFrame(t, h.app.HandleFrame(ctx, 1, "d1", wsFrame(t, wsproto.CmdConvPin, "r12", map[string]any{"conversationId": 5, "pinned": true})))
	mustTrue(t, f.Cmd == wsproto.CmdError, "pin err: %+v", f)

	f, data = mustOneFrame(t, h.app.HandleFrame(ctx, 1, "d1", wsFrame(t, wsproto.CmdCallInvite, "r13", map[string]any{})))
	mustTrue(t, f.Cmd == wsproto.CmdError && data["code"].(float64) == float64(errno.InternalError) && data["message"] == "通话服务未接入", "call unavailable: %+v %v", f, data)
	f, data = mustOneFrame(t, h.app.HandleFrame(ctx, 1, "d1", wsFrame(t, "bogus.cmd", "r14", map[string]any{})))
	mustTrue(t, f.Cmd == wsproto.CmdError && data["message"] == "未知命令", "unknown: %+v %v", f, data)
}

func TestGatewayWSHandleFrameNilConv(t *testing.T) {
	hNil, _ := newGWConv(t, nil, nil)
	ctx := context.Background()
	f, data := mustOneFrame(t, hNil.app.HandleFrame(ctx, 1, "d1", wsFrame(t, wsproto.CmdMsgSend, "r15", map[string]any{
		"conversationId": 5, "clientMsgId": "c-3", "msgType": 1, "content": map[string]string{"text": "x"},
	})))
	mustTrue(t, f.Cmd == wsproto.CmdError && data["code"].(float64) == float64(errno.InternalError), "nil conv: %+v %v", f, data)
}

func TestPushRemoteServer(t *testing.T) {
	hub := &fakeLocalHub{conns: 3, users: 2}
	srv := &push.RemoteServer{Hub: hub}
	ctx := context.Background()
	_, err := srv.Push(ctx, &rpcapi.PushReq{})
	mustTrue(t, err != nil, "want invalid param error for empty push")
	resp, err := srv.Push(ctx, &rpcapi.PushReq{UserID: 1, DeviceID: "d1", ConnID: "c1", Frame: []byte(`{}`)})
	mustTrue(t, err == nil && resp.Delivered, "push: %+v %v", resp, err)
	hub.err = context.DeadlineExceeded
	resp, err = srv.Push(ctx, &rpcapi.PushReq{UserID: 1, DeviceID: "d1", ConnID: "c1", Frame: []byte(`{}`)})
	mustTrue(t, err == nil && !resp.Delivered, "push failure: %+v %v", resp, err)
	_, err = srv.Kick(ctx, &rpcapi.KickReq{})
	mustTrue(t, err != nil, "want invalid param error for empty kick")
	_, err = srv.Kick(ctx, &rpcapi.KickReq{UserID: 1, DeviceID: "d1", Reason: "banned"})
	mustNoErr(t, err, "kick")
	mustTrue(t, len(hub.kicks) == 1 && hub.kicks[0] == "d1:banned", "kicks=%v", hub.kicks)
	count, err := srv.OnlineCount(ctx, &rpcapi.OnlineCountReq{})
	mustTrue(t, err == nil && count.Connections == 3 && count.Users == 2, "count: %+v %v", count, err)
}
