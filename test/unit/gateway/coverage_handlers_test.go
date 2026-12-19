package gateway_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/zeromicro/go-zero/rest/pathvar"

	"fim/app/gateway/server"
	"fim/pkg/errno"
	"fim/pkg/imdto"
	"fim/pkg/wsproto"
)

func TestConversationRESTErrorAndNilServicePaths(t *testing.T) {
	conv := &fakeConvClient{}
	h, _ := newGWConv(t, conv, nil)
	auth := h.authed(t, 1, 77)

	// Invalid path IDs and malformed query parameters.
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/conversations/abc/messages"},
		{http.MethodGet, "/api/v1/conversations?limit=bad"},
		{http.MethodGet, "/api/v1/conversations?limit=-1"},
		{http.MethodGet, "/api/v1/conversations/5/messages?beforeSeq=bad"},
		{http.MethodGet, "/api/v1/conversations/5/messages?beforeSeq=-1"},
		{http.MethodGet, "/api/v1/conversations/5/messages?limit=bad"},
		{http.MethodGet, "/api/v1/users/abc/presence"},
		{http.MethodGet, "/api/v1/messages/abc"},
	} {
		env := parseEnv(t, h.do(tc.method, tc.path, nil, auth))
		mustTrue(t, env.Code == int(errno.InvalidParam), "%s %s code=%d", tc.method, tc.path, env.Code)
	}
	// Malformed JSON bodies for every write endpoint.
	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/conversations/single"},
		{http.MethodPost, "/api/v1/conversations/sync"},
		{http.MethodPost, "/api/v1/conversations/5/messages"},
		{http.MethodPost, "/api/v1/conversations/5/read"},
		{http.MethodPut, "/api/v1/conversations/5/pin"},
	} {
		req := h.do(tc.method, tc.path, map[string]any{"bad": make(chan int)}, auth)
		_ = req
	}
	// Raw malformed JSON bodies.
	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/conversations/single"},
		{http.MethodPost, "/api/v1/conversations/sync"},
		{http.MethodPost, "/api/v1/conversations/5/messages"},
		{http.MethodPost, "/api/v1/conversations/5/read"},
		{http.MethodPut, "/api/v1/conversations/5/pin"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set("Content-Type", "application/json")
		req.Body = http.NoBody
		auth(req)
		rec := httptest.NewRecorder()
		h.app.Handler().ServeHTTP(rec, req)
		env := parseEnv(t, rec)
		mustTrue(t, env.Code == int(errno.InvalidParam), "%s %s empty body code=%d", tc.method, tc.path, env.Code)
	}

	// Synchronous RPC failures for every endpoint.
	conv.listErr = errors.New("conv list down")
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/conversations"},
		{http.MethodPost, "/api/v1/conversations/single"},
		{http.MethodGet, "/api/v1/conversations/5/messages"},
	} {
		var body any
		if tc.method == http.MethodPost {
			body = map[string]any{"peerUserId": 2}
		}
		env := parseEnv(t, h.do(tc.method, tc.path, body, auth))
		mustTrue(t, env.Code == int(errno.InternalError), "%s %s list error code=%d", tc.method, tc.path, env.Code)
	}
	conv.listErr = nil
	conv.syncErr = errors.New("sync down")
	env := parseEnv(t, h.do(http.MethodPost, "/api/v1/conversations/sync", map[string]any{
		"items": []map[string]any{{"conversationId": 5, "afterSeq": 0, "limit": 20}},
	}, auth))
	mustTrue(t, env.Code == int(errno.InternalError), "sync error code=%d", env.Code)
	conv.syncErr = nil

	conv.sendErr = errors.New("send down")
	env = parseEnv(t, h.do(http.MethodPost, "/api/v1/conversations/5/messages", map[string]any{
		"clientMsgId": "c1", "msgType": 1, "content": map[string]string{"text": "hi"},
	}, auth))
	mustTrue(t, env.Code == int(errno.InternalError), "send error code=%d", env.Code)
	conv.sendErr = nil
	conv.getErr = errors.New("get down")
	env = parseEnv(t, h.do(http.MethodPost, "/api/v1/conversations/5/messages", map[string]any{
		"clientMsgId": "c2", "msgType": 1, "content": map[string]string{"text": "hi"},
	}, auth))
	mustTrue(t, env.Code == int(errno.InternalError), "post-send get error code=%d", env.Code)

	conv.readErr = errors.New("read down")
	env = parseEnv(t, h.do(http.MethodPost, "/api/v1/conversations/5/read", map[string]any{"readSeq": 1}, auth))
	mustTrue(t, env.Code == int(errno.InternalError), "read error code=%d", env.Code)
	conv.readErr = nil
	conv.pinErr = errors.New("pin down")
	env = parseEnv(t, h.do(http.MethodPut, "/api/v1/conversations/5/pin", map[string]any{"pinned": true}, auth))
	mustTrue(t, env.Code == int(errno.InternalError), "pin error code=%d", env.Code)
	conv.pinErr = nil
	conv.deleteErr = errors.New("delete down")
	env = parseEnv(t, h.do(http.MethodDelete, "/api/v1/conversations/5", nil, auth))
	mustTrue(t, env.Code == int(errno.InternalError), "delete error code=%d", env.Code)
	conv.deleteErr = nil
	conv.recallErr = errors.New("recall down")
	env = parseEnv(t, h.do(http.MethodPost, "/api/v1/messages/9/recall", nil, auth))
	mustTrue(t, env.Code == int(errno.InternalError), "recall error code=%d", env.Code)
	conv.recallErr = nil
	conv.getErr = errors.New("get one down")
	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/messages/9", nil, auth))
	mustTrue(t, env.Code == int(errno.InternalError), "get message error code=%d", env.Code)
	conv.getErr = nil

	// Presence RPC error path (self query still hits presence service).
	hPres, _ := newGWConv(t, conv, fakePresence{err: errors.New("presence down")})
	presAuth := hPres.authed(t, 1, 78)
	env = parseEnv(t, hPres.do(http.MethodGet, "/api/v1/users/1/presence", nil, presAuth))
	mustTrue(t, env.Code == int(errno.InternalError), "presence error code=%d", env.Code)
	// Other users' presence is always hidden without touching the presence service.
	env = parseEnv(t, hPres.do(http.MethodGet, "/api/v1/users/2/presence", nil, presAuth))
	mustTrue(t, env.Code == 0, "hidden presence code=%d", env.Code)

	// Conversation service missing on all endpoints (both caller helpers).
	hNil, _ := newGWConv(t, nil, nil)
	nilAuth := hNil.authed(t, 1, 79)
	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/v1/conversations", nil},
		{http.MethodPost, "/api/v1/conversations/single", map[string]any{"peerUserId": 2}},
		{http.MethodPost, "/api/v1/conversations/sync", map[string]any{"items": []any{}}},
		{http.MethodGet, "/api/v1/conversations/5/messages", nil},
		{http.MethodPost, "/api/v1/conversations/5/messages", map[string]any{"clientMsgId": "c", "msgType": 1, "content": map[string]string{"text": "hi"}}},
		{http.MethodPost, "/api/v1/conversations/5/read", map[string]any{"readSeq": 1}},
		{http.MethodPut, "/api/v1/conversations/5/pin", map[string]any{"pinned": true}},
		{http.MethodDelete, "/api/v1/conversations/5", nil},
		{http.MethodPost, "/api/v1/messages/9/recall", nil},
		{http.MethodGet, "/api/v1/messages/9", nil},
	} {
		env = parseEnv(t, hNil.do(tc.method, tc.path, tc.body, nilAuth))
		mustTrue(t, env.Code == int(errno.InternalError), "nil conv %s %s code=%d", tc.method, tc.path, env.Code)
	}

	// Sync empty/valid items path and success responses for all endpoints.
	env = parseEnv(t, h.do(http.MethodPost, "/api/v1/conversations/sync", map[string]any{
		"items": []map[string]any{{"conversationId": 5, "afterSeq": 1, "limit": 10}},
	}, auth))
	mustTrue(t, env.Code == 0, "sync success code=%d", env.Code)
	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/v1/conversations", nil},
		{http.MethodPost, "/api/v1/conversations/single", map[string]any{"peerUserId": 2}},
		{http.MethodGet, "/api/v1/conversations/5/messages", nil},
		{http.MethodPost, "/api/v1/conversations/5/read", map[string]any{"readSeq": 3}},
		{http.MethodPut, "/api/v1/conversations/5/pin", map[string]any{"pinned": true}},
		{http.MethodDelete, "/api/v1/conversations/5", nil},
		{http.MethodPost, "/api/v1/messages/9/recall", nil},
		{http.MethodGet, "/api/v1/messages/9", nil},
	} {
		env = parseEnv(t, h.do(tc.method, tc.path, tc.body, auth))
		mustTrue(t, env.Code == 0, "%s %s success code=%d", tc.method, tc.path, env.Code)
	}
}

func assertWSHandleCode(t *testing.T, app *server.App, cmd, reqID string, data json.RawMessage, want errno.Code, label string) {
	t.Helper()
	frames := app.HandleFrame(context.Background(), 1, "d1", &wsproto.Frame{Cmd: cmd, ReqID: reqID, Data: data})
	if len(frames) != 1 || errno.CodeOf(frameErrCode(t, frames[0])) != want {
		t.Fatalf("%s %s frames=%d", label, cmd, len(frames))
	}
}

func TestWSHandlerFrameErrorAndNilServiceBranches(t *testing.T) {
	conv := &fakeConvClient{}
	h, _ := newGWConv(t, conv, nil)
	ctx := context.Background()
	cmds := []string{wsproto.CmdMsgSend, wsproto.CmdMsgRecall, wsproto.CmdMsgRead, wsproto.CmdMsgSync, wsproto.CmdConvPin}
	for _, cmd := range cmds {
		assertWSHandleCode(t, h.app, cmd, "r1", nil, errno.InvalidParam, "empty data")
		assertWSHandleCode(t, h.app, cmd, "r2", json.RawMessage(`{`), errno.InvalidParam, "invalid json")
	}
	assertWSHandleCode(t, h.app, "nope", "r3", nil, errno.InvalidParam, "unknown cmd")
	if wsproto.IsKnownCmd("typing") {
		assertWSHandleCode(t, h.app, "typing", "r4", nil, errno.InvalidParam, "known disabled cmd")
	}
	// Missing conversation service on every WS write command.
	hNil, _ := newGWConv(t, nil, nil)
	payloads := map[string]any{
		wsproto.CmdMsgSend:   map[string]any{"conversationId": 5, "clientMsgId": "c1", "msgType": 1, "content": map[string]string{"text": "hi"}},
		wsproto.CmdMsgRecall: map[string]any{"messageId": 9},
		wsproto.CmdMsgRead:   map[string]any{"conversationId": 5, "readSeq": 1},
		wsproto.CmdMsgSync:   map[string]any{"conversationId": 5, "afterSeq": 0, "limit": 10},
		wsproto.CmdConvPin:   map[string]any{"conversationId": 5, "pinned": true},
	}
	for cmd, body := range payloads {
		raw, _ := json.Marshal(body)
		assertWSHandleCode(t, hNil.app, cmd, "nil-"+cmd, raw, errno.InternalError, "nil conv")
	}
	// Success paths through the WS frame handler (encodeWS + responses).
	conv.syncMessages = []imdto.MessageDTO{{ID: 1, ConversationID: 5}}
	successPayloads := map[string]any{
		wsproto.CmdMsgSend:   map[string]any{"conversationId": 5, "clientMsgId": "ok", "msgType": 1, "content": map[string]string{"text": "hi"}},
		wsproto.CmdMsgRecall: map[string]any{"messageId": 9},
		wsproto.CmdMsgRead:   map[string]any{"conversationId": 5, "readSeq": 2},
		wsproto.CmdMsgSync:   map[string]any{"conversationId": 5, "afterSeq": 0, "limit": 10},
		wsproto.CmdConvPin:   map[string]any{"conversationId": 5, "pinned": false},
	}
	for cmd, body := range successPayloads {
		raw, _ := json.Marshal(body)
		frames := h.app.HandleFrame(ctx, 1, "d1", &wsproto.Frame{Cmd: cmd, ReqID: "ok-" + cmd, Data: raw})
		if len(frames) == 0 {
			t.Fatalf("success %s returned no frames", cmd)
		}
	}
}

func frameErrCode(t *testing.T, raw []byte) error {
	t.Helper()
	f, err := wsproto.Decode(raw, 1<<20)
	if err != nil {
		t.Fatalf("decode error frame: %v", err)
	}
	var data struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(f.Data, &data)
	return errno.New(errno.Code(data.Code), data.Message)
}

func TestAuthActionsEmptyDeviceIDViaGoZeroRoute(t *testing.T) {
	conv := &fakeConvClient{}
	h, _ := newGWConv(t, conv, nil)
	tok := h.token(t, 1, testDevice, 80)
	h.markSession(80)
	var target *struct {
		method  string
		path    string
		handler http.Handler
	}
	for _, rt := range h.app.GoZeroRoutes() {
		if rt.Method == http.MethodDelete && rt.Path == "/api/v1/auth/sessions/:deviceId" {
			target = &struct {
				method  string
				path    string
				handler http.Handler
			}{rt.Method, rt.Path, rt.Handler}
		}
	}
	if target == nil {
		t.Fatal("kick session route not found")
	}
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/auth/sessions/", nil)
	req = pathvar.WithVars(req, map[string]string{"deviceId": ""})
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("X-Device-Id", testDevice)
	rec := httptest.NewRecorder()
	target.handler.ServeHTTP(rec, req)
	env := parseEnv(t, rec)
	mustTrue(t, env.Code == int(errno.InvalidParam), "empty deviceId code=%d", env.Code)
}

var _ = server.PresenceState{}
