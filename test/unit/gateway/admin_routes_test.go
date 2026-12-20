package gateway_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/rest/pathvar"

	"fim/app/gateway/config"
	logpb "fim/app/log/rpc/pb"
	"fim/pkg/jwtx"
)

type fakeLogQuery struct {
	req *logpb.QueryLogsReq
}

func (f *fakeLogQuery) QueryLogs(_ context.Context, req *logpb.QueryLogsReq) (*logpb.QueryLogsResp, error) {
	f.req = req
	return &logpb.QueryLogsResp{}, nil
}

type fakeLogPublisher struct {
	topic string
	key   string
	value []byte
	sends int
}

func (f *fakeLogPublisher) Send(_ context.Context, topic, key string, value []byte) error {
	f.topic = topic
	f.key = key
	f.value = append([]byte(nil), value...)
	f.sends++
	return nil
}

type logEnvelope struct {
	EventType string `json:"eventType"`
	Payload   struct {
		Source  string          `json:"source"`
		UserID  int64           `json:"userId"`
		Level   string          `json:"level"`
		Message string          `json:"message"`
		Page    string          `json:"page"`
		Detail  json.RawMessage `json:"detail"`
	} `json:"payload"`
}

func adminBearer(t *testing.T, h *gwHarness, role string, mustChange bool) func(*http.Request) {
	t.Helper()
	tok, err := jwtx.SignAdmin(h.key, 1, "admin", role, mustChange, time.Hour)
	if err != nil {
		t.Fatalf("sign admin: %v", err)
	}
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok) }
}

func decodeLogEnvelope(t *testing.T, raw []byte) logEnvelope {
	t.Helper()
	var env logEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("decode log envelope %s: %v", raw, err)
	}
	return env
}

func mustEnvCode(t *testing.T, rec *httptest.ResponseRecorder, want int) envelope {
	t.Helper()
	env := parseEnv(t, rec)
	if env.Code != want {
		t.Fatalf("code=%d want=%d message=%s", env.Code, want, env.Message)
	}
	return env
}

func clientLogAuth(t *testing.T, h *gwHarness) func(*http.Request) {
	t.Helper()
	return func(r *http.Request) {
		tok := h.token(t, 7, testDevice, 61)
		h.markSession(61)
		withDevice(testDevice, bearer(tok))(r)
	}
}

func TestGatewayClientLogPublishesValidPayload(t *testing.T) {
	h := newGW(t, func(cfg *config.Config) { cfg.HTTP.MaxBodyBytes = 8192 })
	rec := h.do(http.MethodPost, "/api/v1/logs/client", map[string]any{
		"level": "ERROR", "message": "boom", "page": "/chat", "detail": map[string]any{"k": "v"},
	}, clientLogAuth(t, h))
	mustEnvCode(t, rec, 0)
	if h.logPub.topic != "im.log.client" || h.logPub.key != "7" || h.logPub.sends != 1 {
		t.Fatalf("publish topic=%q key=%q sends=%d", h.logPub.topic, h.logPub.key, h.logPub.sends)
	}
	pub := decodeLogEnvelope(t, h.logPub.value)
	if pub.EventType != "log.client" || pub.Payload.Source != "client" || pub.Payload.UserID != 7 ||
		pub.Payload.Level != "error" || pub.Payload.Message != "boom" || pub.Payload.Page != "/chat" {
		t.Fatalf("published envelope=%+v", pub)
	}
	if !strings.Contains(string(pub.Payload.Detail), `"k":"v"`) {
		t.Fatalf("detail=%s", pub.Payload.Detail)
	}
}

func TestGatewayClientLogRejectsInvalidInput(t *testing.T) {
	h := newGW(t, func(cfg *config.Config) { cfg.HTTP.MaxBodyBytes = 8192 })
	auth := clientLogAuth(t, h)
	for name, body := range map[string]map[string]any{
		"bad level":   {"level": "trace", "message": "x"},
		"empty msg":   {"level": "info", "message": " "},
		"long msg":    {"level": "info", "message": strings.Repeat("m", 1025)},
		"missing lvl": {"message": "x"},
	} {
		env := mustEnvCode(t, h.do(http.MethodPost, "/api/v1/logs/client", body, auth), 10001)
		if env.Message == "" {
			t.Fatalf("%s: missing error message", name)
		}
	}
	if h.logPub.sends != 0 {
		t.Fatalf("invalid requests must not publish: sends=%d", h.logPub.sends)
	}
}

func TestGatewayClientLogTruncatesOversizedDetail(t *testing.T) {
	h := newGW(t, func(cfg *config.Config) { cfg.HTTP.MaxBodyBytes = 8192 })
	rec := h.do(http.MethodPost, "/api/v1/logs/client", map[string]any{
		"level": "warn", "message": "big", "detail": strings.Repeat("x", 3000),
	}, clientLogAuth(t, h))
	mustEnvCode(t, rec, 0)
	pub := decodeLogEnvelope(t, h.logPub.value)
	if string(pub.Payload.Detail) != `{"truncated":true}` {
		t.Fatalf("oversized detail=%s", pub.Payload.Detail)
	}
}

func TestAdminRolesAllowReadsAndBlockOperatorWrites(t *testing.T) {
	h := newGW(t, nil)
	mustEnvCode(t, h.do(http.MethodGet, "/api/v1/admin/users", nil, nil), 20001)
	operator := adminBearer(t, h, jwtx.AdminRoleOperator, false)
	mustEnvCode(t, h.do(http.MethodGet, "/api/v1/admin/users?keyword=a&page=2&pageSize=10", nil, operator), 0)
	mustEnvCode(t, h.do(http.MethodGet, "/api/v1/admin/configs", nil, operator), 0)
	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPut, "/api/v1/admin/users/7/status", map[string]any{"status": 2}},
		{http.MethodPut, "/api/v1/admin/groups/9/status", map[string]any{"status": 2}},
		{http.MethodPut, "/api/v1/admin/configs/conv.recall_window", map[string]any{"value": 60}},
		{http.MethodDelete, "/api/v1/admin/configs/conv.recall_window", nil},
		{http.MethodPost, "/api/v1/admin/announcements", map[string]any{"title": "t", "content": "c"}},
		{http.MethodDelete, "/api/v1/admin/announcements/12", nil},
	} {
		mustEnvCode(t, h.do(tc.method, tc.path, tc.body, operator), 20003)
	}
}

func TestAdminLogQueryBindsFilters(t *testing.T) {
	h := newGW(t, nil)
	operator := adminBearer(t, h, jwtx.AdminRoleOperator, false)
	rec := h.do(http.MethodGet,
		"/api/v1/admin/logs?category=client&service=gw&level=error&keyword=k&userId=7&traceId=t1&from=100&to=200&page=2&limit=30",
		nil, operator)
	mustEnvCode(t, rec, 0)
	req := h.logQuery.req
	if req == nil || req.UserID != 7 || req.TraceID != "t1" || req.From != 100 || req.To != 200 ||
		req.Page != 2 || req.PageSize != 30 || req.Level != "error" || req.Keyword != "k" {
		t.Fatalf("log query req=%+v", req)
	}
	if req.Category != "client" || req.Service != "gw" {
		t.Fatalf("log query req=%+v", req)
	}
	mustEnvCode(t, h.do(http.MethodGet, "/api/v1/admin/logs?level=trace", nil, operator), 10001)
}

func TestAdminStdlibUserGroupPathParams(t *testing.T) {
	h := newGW(t, nil)
	super := adminBearer(t, h, jwtx.AdminRoleSuper, false)
	mustEnvCode(t, h.do(http.MethodPut, "/api/v1/admin/users/7/status",
		map[string]any{"status": 2, "reason": "spam"}, super), 0)
	req := h.system.userStatusReq
	if req == nil || req.UserID != 7 || req.Status != 2 || req.Reason != "spam" {
		t.Fatalf("user status req=%+v", req)
	}
	mustEnvCode(t, h.do(http.MethodPut, "/api/v1/admin/groups/9/status",
		map[string]any{"status": 2, "reason": "abuse"}, super), 0)
	if h.system.groupStatusReq == nil || h.system.groupStatusReq.GroupID != 9 || h.system.groupStatusReq.Status != 2 {
		t.Fatalf("group status req=%+v", h.system.groupStatusReq)
	}
	mustEnvCode(t, h.do(http.MethodPut, "/api/v1/admin/users/abc/status",
		map[string]any{"status": 2}, super), 10001)
}

func TestAdminStdlibConfigAndAnnouncementPathParams(t *testing.T) {
	h := newGW(t, nil)
	super := adminBearer(t, h, jwtx.AdminRoleSuper, false)
	mustEnvCode(t, h.do(http.MethodPut, "/api/v1/admin/configs/conv.recall_window",
		map[string]any{"value": 600, "description": "window"}, super), 0)
	setReq := h.system.configSetReq
	if setReq == nil || setReq.Key != "conv.recall_window" || string(setReq.Value) != "600" {
		t.Fatalf("config set req=%+v", setReq)
	}
	mustEnvCode(t, h.do(http.MethodDelete, "/api/v1/admin/configs/conv.recall_window", nil, super), 0)
	if h.system.configDeleteKey != "conv.recall_window" {
		t.Fatalf("config delete key=%q", h.system.configDeleteKey)
	}
	mustEnvCode(t, h.do(http.MethodPut, "/api/v1/admin/announcements/11",
		map[string]any{"title": "t", "content": "c"}, super), 0)
	if h.system.announcementUpdate == nil || h.system.announcementUpdate.ID != 11 {
		t.Fatalf("announcement update=%+v", h.system.announcementUpdate)
	}
	mustEnvCode(t, h.do(http.MethodPost, "/api/v1/admin/announcements/12/publish", map[string]any{}, super), 0)
	if h.system.announcementAction == nil || h.system.announcementAction.ID != 12 {
		t.Fatalf("announcement action=%+v", h.system.announcementAction)
	}
}

func callAdminGoZeroRoute(t *testing.T, h *gwHarness, method, path string, vars map[string]string, body any) envelope {
	t.Helper()
	for _, rt := range h.app.GoZeroRoutes() {
		if rt.Method != method || rt.Path != path {
			continue
		}
		raw := ""
		if body != nil {
			buf, _ := json.Marshal(body)
			raw = string(buf)
		}
		req := httptest.NewRequest(method, strings.ReplaceAll(path, ":", ""), strings.NewReader(raw))
		req = pathvar.WithVars(req, vars)
		req.Header.Set("Content-Type", "application/json")
		adminBearer(t, h, jwtx.AdminRoleSuper, false)(req)
		rec := httptest.NewRecorder()
		rt.Handler.ServeHTTP(rec, req)
		return mustEnvCode(t, rec, 0)
	}
	t.Fatalf("route %s %s not found", method, path)
	return envelope{}
}

func TestAdminGoZeroUserGroupAndConfigPathParams(t *testing.T) {
	h := newGW(t, nil)
	callAdminGoZeroRoute(t, h, http.MethodPut, "/api/v1/admin/users/:id/status",
		map[string]string{"id": "7"}, map[string]any{"status": 2})
	if h.system.userStatusReq == nil || h.system.userStatusReq.UserID != 7 {
		t.Fatalf("go-zero user req=%+v", h.system.userStatusReq)
	}
	callAdminGoZeroRoute(t, h, http.MethodPut, "/api/v1/admin/groups/:id/status",
		map[string]string{"id": "9"}, map[string]any{"status": 2})
	if h.system.groupStatusReq == nil || h.system.groupStatusReq.GroupID != 9 {
		t.Fatalf("go-zero group req=%+v", h.system.groupStatusReq)
	}
	callAdminGoZeroRoute(t, h, http.MethodPut, "/api/v1/admin/configs/:key",
		map[string]string{"key": "conv.recall_window"}, map[string]any{"value": 300})
	if h.system.configSetReq == nil || h.system.configSetReq.Key != "conv.recall_window" {
		t.Fatalf("go-zero config req=%+v", h.system.configSetReq)
	}
}

func TestAdminGoZeroAnnouncementPathParams(t *testing.T) {
	h := newGW(t, nil)
	callAdminGoZeroRoute(t, h, http.MethodPut, "/api/v1/admin/announcements/:id",
		map[string]string{"id": "11"}, map[string]any{"title": "t", "content": "c"})
	if h.system.announcementUpdate == nil || h.system.announcementUpdate.ID != 11 {
		t.Fatalf("go-zero announcement update=%+v", h.system.announcementUpdate)
	}
	callAdminGoZeroRoute(t, h, http.MethodPost, "/api/v1/admin/announcements/:id/offline",
		map[string]string{"id": "12"}, map[string]any{})
	if h.system.announcementAction == nil || h.system.announcementAction.ID != 12 {
		t.Fatalf("go-zero announcement action=%+v", h.system.announcementAction)
	}
}
