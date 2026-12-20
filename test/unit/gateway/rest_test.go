package gateway_test

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	authpb "fim/app/auth/rpc/pb"
	"fim/app/gateway/config"
	"fim/app/gateway/response"
	"fim/app/gateway/server"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/jwtx"
	"fim/pkg/middleware"
	"fim/pkg/ratelimit"
	"fim/pkg/redisx"
	"fim/test/helpers/fakes"
)

const testDevice = "dev-1"

var (
	gwKeyOnce sync.Once
	gwKey     *rsa.PrivateKey
)

func testKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	gwKeyOnce.Do(func() {
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			panic(err)
		}
		gwKey = k
	})
	return gwKey
}

type gwHarness struct {
	t        *testing.T
	app      *server.App
	auth     *fakes.GatewayAuth
	users    *fakes.GatewayUsers
	group    *fakeGroupClient
	system   *fakeSystem
	logQuery *fakeLogQuery
	logPub   *fakeLogPublisher
	mr       *miniredis.Miniredis
	rdb      *redis.Client
	key      *rsa.PrivateKey
}

func newGW(t *testing.T, mutate func(*config.Config)) *gwHarness {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr(), MaxRetries: -1, DialTimeout: 50 * time.Millisecond})
	t.Cleanup(func() { _ = rdb.Close() })
	cfg := config.Config{
		Name: "fim-gateway",
		HTTP: config.HTTPConfig{MaxBodyBytes: 1024, AllowOrigins: []string{"http://allowed.test"}},
		RateLimit: config.RateLimitConfig{
			LoginIP:      ratelimitRule(100),
			LoginAccount: ratelimitRule(100),
			APIUser:      ratelimitRule(100),
			WSHandshake:  ratelimitRule(100),
		},
	}
	cfg.Admin.Token = "admin-internal"
	if mutate != nil {
		mutate(&cfg)
	}
	key := testKey(t)
	auth := &fakes.GatewayAuth{}
	users := &fakes.GatewayUsers{}
	group := &fakeGroupClient{}
	system := &fakeSystem{}
	logQuery := &fakeLogQuery{}
	logPub := &fakeLogPublisher{}
	app, err := server.New(server.Options{
		Config: cfg, Redis: rdb, Auth: auth, Users: users, Group: group, System: system,
		LogQuery: logQuery, LogPub: logPub,
		PublicKey: &key.PublicKey,
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	return &gwHarness{
		t: t, app: app, auth: auth, users: users, group: group, system: system,
		logQuery: logQuery, logPub: logPub, mr: mr, rdb: rdb, key: key,
	}
}

func ratelimitRule(limit int) ratelimit.Rule {
	return ratelimit.Rule{Limit: limit, Window: time.Minute}
}

type envelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
	TraceID string          `json:"traceId"`
}

func (h *gwHarness) token(t *testing.T, uid int64, did string, sid int64) string {
	t.Helper()
	tok, err := jwtx.SignAccess(h.key, uid, did, sid, 15*time.Minute)
	if err != nil {
		t.Fatalf("sign access: %v", err)
	}
	return tok
}

func (h *gwHarness) markSession(sid int64) {
	_ = h.mr.Set(redisx.SessionKey(sid), "1")
}

func (h *gwHarness) do(method, path string, body any, setup func(*http.Request)) *httptest.ResponseRecorder {
	var reader io.Reader
	switch v := body.(type) {
	case nil:
	case string:
		reader = strings.NewReader(v)
	default:
		buf, _ := json.Marshal(v)
		reader = bytes.NewReader(buf)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	if setup != nil {
		setup(req)
	}
	rec := httptest.NewRecorder()
	h.app.Handler().ServeHTTP(rec, req)
	return rec
}

func parseEnv(t *testing.T, rec *httptest.ResponseRecorder) envelope {
	t.Helper()
	var env envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("invalid json envelope %q: %v", rec.Body.String(), err)
	}
	if env.TraceID == "" {
		t.Fatalf("traceId missing in envelope: %s", rec.Body.String())
	}
	return env
}

func bearer(tok string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok) }
}

func withDevice(did string, extra ...func(*http.Request)) func(*http.Request) {
	return func(r *http.Request) {
		r.Header.Set("X-Device-Id", did)
		for _, fn := range extra {
			if fn != nil {
				fn(r)
			}
		}
	}
}

func TestResponseEnvelopeAndStatusMapping(t *testing.T) {
	cases := []struct {
		code   errno.Code
		status int
	}{
		{errno.Unauthorized, 401}, {errno.SessionRevoked, 401}, {errno.WsTicketInvalid, 401},
		{errno.Forbidden, 403}, {errno.RateLimited, 429}, {errno.PayloadTooLarge, 413},
		{errno.InvalidParam, 200}, {errno.InternalError, 200}, {errno.UserNotFound, 200},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		middleware.RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			response.Write(w, r, map[string]int{"n": 1}, errno.New(c.code, ""))
		})).ServeHTTP(rec, req)
		if rec.Code != c.status {
			t.Fatalf("code %d: http status=%d want %d", c.code, rec.Code, c.status)
		}
		env := parseEnv(t, rec)
		if env.Code != int(c.code) || env.Message == "" || string(env.Data) != "null" {
			t.Fatalf("code %d: envelope=%+v", c.code, env)
		}
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	middleware.RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response.Write(w, r, "ok-data", nil)
	})).ServeHTTP(rec, req)
	env := parseEnv(t, rec)
	if rec.Code != 200 || env.Code != 0 || env.Message != "ok" || string(env.Data) != `"ok-data"` {
		t.Fatalf("success envelope=%+v status=%d", env, rec.Code)
	}
}

func TestHealthzWhitelist(t *testing.T) {
	h := newGW(t, nil)
	rec := h.do(http.MethodGet, "/healthz", nil, nil)
	env := parseEnv(t, rec)
	if rec.Code != 200 || env.Code != 0 {
		t.Fatalf("healthz status=%d env=%+v", rec.Code, env)
	}
	var data map[string]string
	_ = json.Unmarshal(env.Data, &data)
	if data["status"] != "ok" || data["service"] != "fim-gateway" {
		t.Fatalf("healthz data=%v", data)
	}
}

func TestRegisterFlowAndErrors(t *testing.T) {
	h := newGW(t, nil)
	h.auth.RegisterResp = &authpb.RegisterResp{UserID: 1001}
	rec := h.do(http.MethodPost, "/api/v1/auth/register",
		map[string]string{"account": "alice", "password": "pass1234", "nickname": "爱丽丝"}, nil)
	env := parseEnv(t, rec)
	if rec.Code != 200 || env.Code != 0 {
		t.Fatalf("register status=%d env=%+v", rec.Code, env)
	}
	var data map[string]int64
	_ = json.Unmarshal(env.Data, &data)
	if data["userId"] != 1001 {
		t.Fatalf("register data=%v", data)
	}
	if rec.Header().Get("X-Request-Id") == "" || rec.Header().Get("X-Request-Id") != env.TraceID {
		t.Fatalf("request id header not echoed: header=%q env=%q", rec.Header().Get("X-Request-Id"), env.TraceID)
	}
}

func TestRegisterDecodeAndRPCMapping(t *testing.T) {
	h := newGW(t, nil)
	rec := h.do(http.MethodPost, "/api/v1/auth/register", "{bad json", nil)
	if env := parseEnv(t, rec); rec.Code != 200 || env.Code != int(errno.InvalidParam) {
		t.Fatalf("malformed json status=%d env=%+v", rec.Code, env)
	}
	h.auth.Err = errno.New(errno.AccountExists, "")
	rec = h.do(http.MethodPost, "/api/v1/auth/register", map[string]string{"account": "a"}, nil)
	if env := parseEnv(t, rec); rec.Code != 200 || env.Code != int(errno.AccountExists) {
		t.Fatalf("business error status=%d env=%+v", rec.Code, env)
	}
	h.auth.Err = errors.New("boom")
	rec = h.do(http.MethodPost, "/api/v1/auth/register", map[string]string{"account": "a"}, nil)
	if env := parseEnv(t, rec); rec.Code != 200 || env.Code != int(errno.InternalError) {
		t.Fatalf("unknown error status=%d env=%+v", rec.Code, env)
	}
}

func TestBodyTooLarge(t *testing.T) {
	h := newGW(t, nil)
	big := strings.Repeat("x", 2000)
	rec := h.do(http.MethodPost, "/api/v1/auth/register", `{"account":"`+big+`"}`, nil)
	if env := parseEnv(t, rec); rec.Code != 413 || env.Code != int(errno.PayloadTooLarge) {
		t.Fatalf("content-length limit status=%d env=%+v", rec.Code, env)
	}
	rec = h.do(http.MethodPost, "/api/v1/auth/register", `{"account":"`+big+`"}`, func(r *http.Request) {
		r.ContentLength = -1
	})
	if env := parseEnv(t, rec); rec.Code != 413 || env.Code != int(errno.PayloadTooLarge) {
		t.Fatalf("stream limit status=%d env=%+v", rec.Code, env)
	}
}

func TestLoginDeviceHeaderAndFlow(t *testing.T) {
	h := newGW(t, nil)
	h.auth.LoginResp = &authpb.LoginResp{
		AccessToken: "at", RefreshToken: "rt", ExpiresIn: 900,
		User: &authpb.UserInfo{UserID: 7, Account: "alice", Nickname: "爱丽丝"},
	}
	body := map[string]string{"account": "alice", "password": "pass1234", "deviceId": testDevice, "deviceName": "手机"}
	rec := h.do(http.MethodPost, "/api/v1/auth/login", body, nil)
	if env := parseEnv(t, rec); rec.Code != 200 || env.Code != int(errno.InvalidParam) {
		t.Fatalf("missing header status=%d env=%+v", rec.Code, env)
	}
	rec = h.do(http.MethodPost, "/api/v1/auth/login", body, withDevice("other"))
	if env := parseEnv(t, rec); rec.Code != 200 || env.Code != int(errno.InvalidParam) {
		t.Fatalf("mismatched header status=%d env=%+v", rec.Code, env)
	}
	rec = h.do(http.MethodPost, "/api/v1/auth/login", body, withDevice(testDevice, func(r *http.Request) {
		r.Header.Set("User-Agent", "unit-test")
	}))
	env := parseEnv(t, rec)
	if rec.Code != 200 || env.Code != 0 {
		t.Fatalf("login status=%d env=%+v", rec.Code, env)
	}
	var data struct {
		AccessToken string `json:"accessToken"`
		User        struct {
			UserID   int64  `json:"userId"`
			Nickname string `json:"nickname"`
		} `json:"user"`
	}
	_ = json.Unmarshal(env.Data, &data)
	if data.AccessToken != "at" || data.User.UserID != 7 || data.User.Nickname != "爱丽丝" {
		t.Fatalf("login data=%+v", data)
	}
	if h.auth.LastLogin.IP == "" || h.auth.LastLogin.UserAgent != "unit-test" || h.auth.LastLogin.DeviceID != testDevice {
		t.Fatalf("login req not forwarded correctly: %+v", h.auth.LastLogin)
	}
}

func TestLoginRateLimits(t *testing.T) {
	h := newGW(t, func(c *config.Config) { c.RateLimit.LoginIP.Limit = 1 })
	body := map[string]string{"account": "alice", "password": "pass1234", "deviceId": testDevice}
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/auth/login", body, withDevice(testDevice))); env.Code != 0 {
		t.Fatalf("first login should pass: %+v", env)
	}
	rec := h.do(http.MethodPost, "/api/v1/auth/login", body, withDevice(testDevice))
	if env := parseEnv(t, rec); rec.Code != 429 || env.Code != int(errno.RateLimited) {
		t.Fatalf("second login should be limited: status=%d env=%+v", rec.Code, env)
	}
	h2 := newGW(t, func(c *config.Config) { c.RateLimit.LoginAccount.Limit = 1 })
	if env := parseEnv(t, h2.do(http.MethodPost, "/api/v1/auth/login", body, withDevice(testDevice))); env.Code != 0 {
		t.Fatalf("first account login should pass: %+v", env)
	}
	body["account"] = "ALICE"
	rec = h2.do(http.MethodPost, "/api/v1/auth/login", body, withDevice(testDevice))
	if env := parseEnv(t, rec); rec.Code != 429 || env.Code != int(errno.RateLimited) {
		t.Fatalf("account limit should be case-insensitive: status=%d env=%+v", rec.Code, env)
	}
}

func TestRefreshFlow(t *testing.T) {
	h := newGW(t, nil)
	h.auth.RefreshResp = &authpb.RefreshResp{AccessToken: "at2", RefreshToken: "rt2", ExpiresIn: 900}
	body := map[string]string{"refreshToken": "rt1", "deviceId": testDevice}
	rec := h.do(http.MethodPost, "/api/v1/auth/refresh", body, withDevice(testDevice))
	env := parseEnv(t, rec)
	if rec.Code != 200 || env.Code != 0 {
		t.Fatalf("refresh status=%d env=%+v", rec.Code, env)
	}
	if h.auth.LastRefresh.DeviceID != testDevice || h.auth.LastRefresh.RefreshToken != "rt1" {
		t.Fatalf("refresh req=%+v", h.auth.LastRefresh)
	}
	h.auth.Err = errno.New(errno.SessionRevoked, "")
	rec = h.do(http.MethodPost, "/api/v1/auth/refresh", body, withDevice(testDevice))
	if env := parseEnv(t, rec); rec.Code != 401 || env.Code != int(errno.SessionRevoked) {
		t.Fatalf("refresh revoked status=%d env=%+v", rec.Code, env)
	}
	rec = h.do(http.MethodPost, "/api/v1/auth/refresh", body, nil)
	if env := parseEnv(t, rec); rec.Code != 200 || env.Code != int(errno.InvalidParam) {
		t.Fatalf("refresh missing device header: %+v", env)
	}
}

func TestAuthRejectsBadTokens(t *testing.T) {
	h := newGW(t, nil)
	rec := h.do(http.MethodGet, "/api/v1/auth/sessions", nil, nil)
	if env := parseEnv(t, rec); rec.Code != 401 || env.Code != int(errno.Unauthorized) {
		t.Fatalf("missing token status=%d env=%+v", rec.Code, env)
	}
	rec = h.do(http.MethodGet, "/api/v1/auth/sessions", nil, bearer("not-a-jwt"))
	if env := parseEnv(t, rec); rec.Code != 401 || env.Code != int(errno.Unauthorized) {
		t.Fatalf("bad token status=%d env=%+v", rec.Code, env)
	}
	tok := h.token(t, 7, testDevice, 55)
	h.markSession(55)
	rec = h.do(http.MethodGet, "/api/v1/auth/sessions", nil, withDevice("other", bearer(tok)))
	if env := parseEnv(t, rec); rec.Code != 401 || env.Code != int(errno.Unauthorized) {
		t.Fatalf("device mismatch status=%d env=%+v", rec.Code, env)
	}
}

func TestSessionRevokedWhenRedisMarkerMissing(t *testing.T) {
	h := newGW(t, nil)
	tok := h.token(t, 7, testDevice, 55)
	h.auth.CheckResp = &authpb.CheckTokenResp{Valid: true, UserID: 7, DeviceID: testDevice}
	rec := h.do(http.MethodGet, "/api/v1/auth/sessions", nil, bearer(tok))
	if env := parseEnv(t, rec); rec.Code != 401 || env.Code != int(errno.SessionRevoked) {
		t.Fatalf("missing redis marker status=%d env=%+v", rec.Code, env)
	}
}

func TestSessionFallbackToCheckToken(t *testing.T) {
	h := newGW(t, nil)
	tok := h.token(t, 7, testDevice, 55)
	h.mr.Close()
	h.auth.CheckResp = &authpb.CheckTokenResp{Valid: true, UserID: 7, DeviceID: testDevice}
	rec := h.do(http.MethodGet, "/api/v1/auth/sessions", nil, bearer(tok))
	if env := parseEnv(t, rec); rec.Code != 200 || env.Code != 0 {
		t.Fatalf("fallback valid status=%d env=%+v", rec.Code, env)
	}
	h.auth.CheckResp = &authpb.CheckTokenResp{Valid: false}
	rec = h.do(http.MethodGet, "/api/v1/auth/sessions", nil, bearer(tok))
	if env := parseEnv(t, rec); rec.Code != 401 || env.Code != int(errno.SessionRevoked) {
		t.Fatalf("fallback invalid status=%d env=%+v", rec.Code, env)
	}
	h.auth.CheckErr = errors.New("rpc down")
	rec = h.do(http.MethodGet, "/api/v1/auth/sessions", nil, bearer(tok))
	if env := parseEnv(t, rec); env.Code != int(errno.InternalError) {
		t.Fatalf("fallback rpc outage should be internal error, got status=%d env=%+v", rec.Code, env)
	}
}

func (h *gwHarness) authedRequest(method, path string, body any, uid int64, sid int64) *httptest.ResponseRecorder {
	tok := h.token(h.t, uid, testDevice, sid)
	h.markSession(sid)
	return h.do(method, path, body, withDevice(testDevice, bearer(tok)))
}

func TestLogoutAndWsTicketHandlers(t *testing.T) {
	h := newGW(t, nil)
	rec := h.authedRequest(http.MethodPost, "/api/v1/auth/logout", nil, 7, 55)
	if env := parseEnv(t, rec); rec.Code != 200 || env.Code != 0 {
		t.Fatalf("logout status=%d env=%+v", rec.Code, env)
	}
	if h.auth.LastLogout.UserID != 7 || h.auth.LastLogout.DeviceID != testDevice || h.auth.LastLogout.SessionID != 55 {
		t.Fatalf("logout req=%+v", h.auth.LastLogout)
	}
	// ws-ticket requires X-Device-Id equal to claims.deviceId.
	tok := h.token(t, 7, testDevice, 55)
	rec = h.do(http.MethodPost, "/api/v1/auth/ws-ticket", nil, bearer(tok))
	if env := parseEnv(t, rec); rec.Code != 401 || env.Code != int(errno.Unauthorized) {
		t.Fatalf("ws-ticket without device header: status=%d env=%+v", rec.Code, env)
	}
	h.auth.TicketResp = &authpb.CreateWsTicketResp{Ticket: "tkt", ExpiresIn: 30}
	rec = h.authedRequest(http.MethodPost, "/api/v1/auth/ws-ticket", nil, 7, 55)
	env := parseEnv(t, rec)
	var data map[string]any
	_ = json.Unmarshal(env.Data, &data)
	if rec.Code != 200 || env.Code != 0 || data["ticket"] != "tkt" {
		t.Fatalf("ws-ticket status=%d env=%+v data=%v", rec.Code, env, data)
	}
	if h.auth.LastTicket.UserID != 7 || h.auth.LastTicket.SessionID != 55 {
		t.Fatalf("ticket req=%+v", h.auth.LastTicket)
	}
}

func TestSessionsListAndKickHandlers(t *testing.T) {
	h := newGW(t, nil)
	h.auth.ListResp = &authpb.ListSessionsResp{Items: []authpb.SessionItem{{DeviceID: testDevice, Current: true}}}
	rec := h.authedRequest(http.MethodGet, "/api/v1/auth/sessions", nil, 7, 55)
	env := parseEnv(t, rec)
	var data struct {
		Items []authpb.SessionItem `json:"items"`
	}
	_ = json.Unmarshal(env.Data, &data)
	if rec.Code != 200 || env.Code != 0 || len(data.Items) != 1 || !data.Items[0].Current {
		t.Fatalf("sessions status=%d env=%+v data=%+v", rec.Code, env, data)
	}
	if h.auth.LastList.UserID != 7 || h.auth.LastList.CurrentDeviceID != testDevice {
		t.Fatalf("list req=%+v", h.auth.LastList)
	}
	rec = h.authedRequest(http.MethodDelete, "/api/v1/auth/sessions/dev-2", nil, 7, 55)
	if env := parseEnv(t, rec); rec.Code != 200 || env.Code != 0 {
		t.Fatalf("kick status=%d env=%+v", rec.Code, env)
	}
	if h.auth.LastKick.UserID != 7 || h.auth.LastKick.TargetDeviceID != "dev-2" {
		t.Fatalf("kick req=%+v", h.auth.LastKick)
	}
}

func TestUserEndpoints(t *testing.T) {
	h := newGW(t, nil)
	h.users.GetResp = &userpb.GetUserResp{User: &userpb.UserDTO{UserID: 7, Account: "alice", Nickname: "爱丽丝", CreatedAt: 123}}
	rec := h.authedRequest(http.MethodGet, "/api/v1/users/me", nil, 7, 55)
	env := parseEnv(t, rec)
	if rec.Code != 200 || env.Code != 0 || h.users.LastGetID != 7 {
		t.Fatalf("get me status=%d env=%+v lastID=%d", rec.Code, env, h.users.LastGetID)
	}
	md := h.users.LastMetadata
	if md.Get("x-user-id")[0] != "7" || md.Get("x-device-id")[0] != testDevice || len(md.Get("x-trace-id")) == 0 {
		t.Fatalf("metadata not injected: %v", md)
	}
	rec = h.authedRequest(http.MethodGet, "/api/v1/users/42", nil, 7, 55)
	if env := parseEnv(t, rec); rec.Code != 200 || env.Code != 0 || h.users.LastGetID != 42 {
		t.Fatalf("get user id=%d env=%+v", h.users.LastGetID, env)
	}
	rec = h.authedRequest(http.MethodGet, "/api/v1/users/not-a-number", nil, 7, 55)
	if env := parseEnv(t, rec); rec.Code != 200 || env.Code != int(errno.InvalidParam) {
		t.Fatalf("bad user id env=%+v", env)
	}
}

func TestUpdateMeHandler(t *testing.T) {
	h := newGW(t, nil)
	h.users.UpdateResp = &userpb.UpdateUserResp{User: &userpb.UserDTO{UserID: 7, Nickname: "新名字"}}
	body := map[string]any{"nickname": "新名字", "signature": "hi", "fileId": 9, "gender": 2}
	rec := h.authedRequest(http.MethodPut, "/api/v1/users/me", body, 7, 55)
	env := parseEnv(t, rec)
	if rec.Code != 200 || env.Code != 0 {
		t.Fatalf("update status=%d env=%+v", rec.Code, env)
	}
	up := h.users.LastUpdate
	if up.UserID != 7 || up.Nickname == nil || *up.Nickname != "新名字" || up.Signature == nil || *up.Signature != "hi" {
		t.Fatalf("update req=%+v", up)
	}
	if up.AvatarFileID == nil || *up.AvatarFileID != 9 || up.Gender == nil || *up.Gender != 2 {
		t.Fatalf("update alias/gender not mapped: %+v", up)
	}
	body2 := map[string]any{"avatarFileId": 12}
	rec = h.authedRequest(http.MethodPut, "/api/v1/users/me", body2, 7, 55)
	if env := parseEnv(t, rec); rec.Code != 200 || env.Code != 0 || *h.users.LastUpdate.AvatarFileID != 12 {
		t.Fatalf("update avatarFileId env=%+v req=%+v", env, h.users.LastUpdate)
	}
}

func TestUserRPCErrorMapping(t *testing.T) {
	h := newGW(t, nil)
	h.users.Err = errno.New(errno.UserNotFound, "")
	rec := h.authedRequest(http.MethodGet, "/api/v1/users/me", nil, 7, 55)
	if env := parseEnv(t, rec); rec.Code != 200 || env.Code != int(errno.UserNotFound) {
		t.Fatalf("not found env=%+v status=%d", env, rec.Code)
	}
	h.users.Err = errors.New("rpc down")
	rec = h.authedRequest(http.MethodPut, "/api/v1/users/me", map[string]any{"nickname": "x"}, 7, 55)
	if env := parseEnv(t, rec); rec.Code != 200 || env.Code != int(errno.InternalError) {
		t.Fatalf("internal env=%+v status=%d", env, rec.Code)
	}
}

func TestCORS(t *testing.T) {
	h := newGW(t, nil)
	rec := h.do(http.MethodGet, "/healthz", nil, func(r *http.Request) { r.Header.Set("Origin", "http://evil.test") })
	if env := parseEnv(t, rec); rec.Code != 403 || env.Code != int(errno.Forbidden) {
		t.Fatalf("disallowed origin status=%d env=%+v", rec.Code, env)
	}
	rec = h.do(http.MethodGet, "/healthz", nil, func(r *http.Request) { r.Header.Set("Origin", "http://allowed.test") })
	if rec.Code != 200 || rec.Header().Get("Access-Control-Allow-Origin") != "http://allowed.test" {
		t.Fatalf("allowed origin status=%d headers=%v", rec.Code, rec.Header())
	}
	rec = h.do(http.MethodOptions, "/api/v1/auth/login", nil, func(r *http.Request) { r.Header.Set("Origin", "http://allowed.test") })
	if rec.Code != http.StatusNoContent {
		t.Fatalf("preflight status=%d", rec.Code)
	}
}

func TestAPIUserRateLimit(t *testing.T) {
	h := newGW(t, func(c *config.Config) { c.RateLimit.APIUser.Limit = 1 })
	if env := parseEnv(t, h.authedRequest(http.MethodGet, "/api/v1/users/me", nil, 7, 55)); env.Code != 0 {
		t.Fatalf("first api call should pass: %+v", env)
	}
	rec := h.authedRequest(http.MethodGet, "/api/v1/users/me", nil, 7, 55)
	if env := parseEnv(t, rec); rec.Code != 429 || env.Code != int(errno.RateLimited) {
		t.Fatalf("second api call status=%d env=%+v", rec.Code, env)
	}
}

func TestGoZeroRoutesAndNewChecks(t *testing.T) {
	h := newGW(t, nil)
	routes := h.app.GoZeroRoutes()
	if len(routes) != len(h.app.Routes()) {
		t.Fatalf("route count mismatch: %d vs %d", len(routes), len(h.app.Routes()))
	}
	found := false
	for _, rt := range routes {
		if rt.Path == "/api/v1/auth/sessions/:deviceId" {
			found = true
		}
	}
	if !found {
		t.Fatal("colon path conversion missing for deviceId route")
	}
	if _, err := server.New(server.Options{}); err == nil {
		t.Fatal("missing dependencies must fail")
	}
}

func TestPreAuthScopesRegisterRefreshAndJWTOrder(t *testing.T) {
	h := newGW(t, func(c *config.Config) {
		c.RateLimit.RegisterIP = ratelimitRule(1)
		c.RateLimit.RefreshIP = ratelimitRule(1)
	})
	h.auth.RegisterResp = &authpb.RegisterResp{UserID: 9}
	body := map[string]string{"account": "bob", "password": "pass1234", "nickname": "鲍勃"}
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/auth/register", body, nil)); env.Code != 0 {
		t.Fatalf("first register should pass: %+v", env)
	}
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/auth/register", body, nil)); env.Code != int(errno.RateLimited) {
		t.Fatalf("second register should be limited: %+v", env)
	}
	h.auth.RefreshResp = &authpb.RefreshResp{AccessToken: "at2", RefreshToken: "rt2", ExpiresIn: 900}
	rbody := map[string]string{"refreshToken": "rt1", "deviceId": testDevice}
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/auth/refresh", rbody, withDevice(testDevice))); env.Code != 0 {
		t.Fatalf("first refresh should pass: %+v", env)
	}
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/auth/refresh", rbody, withDevice(testDevice))); env.Code != int(errno.RateLimited) {
		t.Fatalf("second refresh should be limited: %+v", env)
	}

	beforeJWT := newGW(t, func(c *config.Config) { c.RateLimit.APIUser = ratelimitRule(1) })
	if env := parseEnv(t, beforeJWT.do(http.MethodGet, "/api/v1/users/me", nil, bearer("invalid-token"))); env.Code != int(errno.Unauthorized) {
		t.Fatalf("first invalid token should reach JWT: %+v", env)
	}
	if env := parseEnv(t, beforeJWT.do(http.MethodGet, "/api/v1/users/me", nil, bearer("invalid-token"))); env.Code != int(errno.RateLimited) {
		t.Fatalf("second invalid token should be limited before JWT: %+v", env)
	}
}
