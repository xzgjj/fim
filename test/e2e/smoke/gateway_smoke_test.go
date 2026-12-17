//go:build e2e

package smoke_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"

	authcfg "fim/app/auth/rpc/config"
	authlogic "fim/app/auth/rpc/logic"
	"fim/app/gateway/config"
	"fim/app/gateway/hub"
	"fim/app/gateway/server"
	userlogic "fim/app/user/rpc/logic"
	"fim/pkg/ratelimit"
	"fim/pkg/validate"
	"fim/pkg/wsproto"
	"fim/test/helpers/fakes"
)

type smokeEnv struct {
	t     *testing.T
	srv   *httptest.Server
	hub   *hub.Hub
	redis *miniredis.Miniredis
}

func repoConfigPath(t *testing.T, name string) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve caller path")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "..", "configs", name)
}

func buildSmokeEnv(t *testing.T) *smokeEnv {
	t.Helper()
	cfg, err := authcfg.Load(repoConfigPath(t, "auth.yaml"))
	if err != nil {
		t.Fatalf("load auth config: %v", err)
	}
	validator, err := validate.New(cfg.Rules())
	if err != nil {
		t.Fatalf("validator: %v", err)
	}
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa: %v", err)
	}
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	userSvc, err := userlogic.New(userlogic.Options{
		Store: fakes.NewUserStore(), NicknameMin: cfg.Auth.NicknameMin,
		NicknameMax: cfg.Auth.NicknameMax, SignatureMax: 64, AvatarMax: 5 << 20,
		Logger: logger,
	})
	if err != nil {
		t.Fatalf("user logic: %v", err)
	}
	var seq atomic.Int64
	seq.Store(1000)
	authSvc, err := authlogic.New(authlogic.Options{
		Store: fakes.NewAuthStore(), Cache: &authlogic.RedisCache{RDB: rdb}, Users: userSvc,
		PrivateKey: priv, AccessTokenTTL: cfg.JWT.AccessTokenTTL,
		RefreshTokenTTL: cfg.JWT.RefreshTokenTTL, WSTicketTTL: cfg.Auth.WSTicketTTL,
		PendingTTL: cfg.Auth.PendingTTL, BcryptCost: cfg.Auth.BcryptCost,
		Producer: cfg.Auth.Producer, SessionCacheTTL: cfg.Auth.SessionCacheTTL,
		Validator: validator, IDs: func() int64 { return seq.Add(1) }, Logger: logger,
	})
	if err != nil {
		t.Fatalf("auth logic: %v", err)
	}
	gwCfg := smokeGatewayConfig()
	limiter := ratelimit.New(rdb, gwCfg.Rules(), logger, nil)
	wsHub, err := hub.New(hub.Options{
		Config: gwCfg.WS, Redis: rdb, Limiter: limiter, Logger: logger,
		AllowedOrigins: gwCfg.HTTP.AllowOrigins,
	})
	if err != nil {
		t.Fatalf("hub: %v", err)
	}
	app, err := server.New(server.Options{
		Config: gwCfg, Redis: rdb, Auth: authSvc, Users: userSvc,
		PublicKey: &priv.PublicKey, Logger: logger, Limiter: limiter, WSHandler: wsHub,
	})
	if err != nil {
		t.Fatalf("server: %v", err)
	}
	srv := httptest.NewServer(app.Handler())
	t.Cleanup(func() {
		wsHub.Shutdown(context.Background())
		srv.Close()
		_ = rdb.Close()
	})
	return &smokeEnv{t: t, srv: srv, hub: wsHub, redis: mr}
}

func smokeGatewayConfig() config.Config {
	rule := ratelimit.Rule{Limit: 100, Window: time.Minute}
	return config.Config{
		Name: "gateway-e2e",
		HTTP: config.HTTPConfig{MaxBodyBytes: 1 << 20, AllowOrigins: []string{"http://allowed.test"}},
		RateLimit: config.RateLimitConfig{
			LoginIP: rule, LoginAccount: rule, APIUser: rule, WSHandshake: rule,
		},
		WS: config.WSConfig{
			InstanceID: "gw-e2e", HeartbeatInterval: 100 * time.Millisecond,
			PongTimeout: 500 * time.Millisecond, ConnTTL: 2 * time.Second,
			WriteTimeout: 200 * time.Millisecond, SendBufferSize: 16, MaxFrameBytes: 4096,
			MaxConnsPerUser: 3, InboundRateLimit: 100, InboundBurst: 50,
			SessionCheckInterval: 2 * time.Second, ShutdownGrace: 200 * time.Millisecond,
		},
	}
}

type apiResult struct {
	status int
	code   int
	msg    string
	data   json.RawMessage
}

func (e *smokeEnv) do(method, path string, body any, headers map[string]string) apiResult {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			e.t.Fatalf("marshal %s: %v", path, err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, e.srv.URL+path, reader)
	if err != nil {
		e.t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	var env struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	_ = json.Unmarshal(raw, &env)
	return apiResult{status: resp.StatusCode, code: env.Code, msg: env.Message, data: env.Data}
}

func authHeaders(token, device string) map[string]string {
	h := map[string]string{"Authorization": "Bearer " + token}
	if device != "" {
		h["X-Device-Id"] = device
	}
	return h
}

func decodeData(t *testing.T, res apiResult, out any) {
	t.Helper()
	if err := json.Unmarshal(res.data, out); err != nil {
		t.Fatalf("decode data %s: %v", string(res.data), err)
	}
}

func TestGatewayAuthUserWebSocketSmoke(t *testing.T) {
	e := buildSmokeEnv(t)
	const device = "dev-e2e"
	reg := e.do(http.MethodPost, "/api/v1/auth/register", map[string]string{
		"account": "smoke01", "password": "Passw0rd123", "nickname": "Smoke",
	}, nil)
	if reg.status != 200 || reg.code != 0 {
		t.Fatalf("register=%+v", reg)
	}
	var regData struct {
		UserID int64 `json:"userId"`
	}
	decodeData(t, reg, &regData)
	login := e.do(http.MethodPost, "/api/v1/auth/login", map[string]string{
		"account": "smoke01", "password": "Passw0rd123", "deviceId": device, "deviceName": "E2E",
	}, map[string]string{"X-Device-Id": device})
	if login.status != 200 || login.code != 0 {
		t.Fatalf("login=%+v", login)
	}
	var loginData struct {
		AccessToken string `json:"accessToken"`
		User        struct {
			UserID int64 `json:"userId"`
		} `json:"user"`
	}
	decodeData(t, login, &loginData)
	if loginData.AccessToken == "" || loginData.User.UserID != regData.UserID {
		t.Fatalf("login data=%+v want uid=%d", loginData, regData.UserID)
	}
	hdrs := authHeaders(loginData.AccessToken, device)
	me := e.do(http.MethodGet, "/api/v1/users/me", nil, hdrs)
	if me.status != 200 || me.code != 0 {
		t.Fatalf("users/me=%+v", me)
	}
	ticketRes := e.do(http.MethodPost, "/api/v1/auth/ws-ticket", nil, hdrs)
	if ticketRes.status != 200 || ticketRes.code != 0 {
		t.Fatalf("ws-ticket=%+v", ticketRes)
	}
	var ticketData struct {
		Ticket string `json:"ticket"`
	}
	decodeData(t, ticketRes, &ticketData)
	e.verifyWebSocket(ticketData.Ticket)
	e.verifyReusedTicket(ticketData.Ticket)
	if logout := e.do(http.MethodPost, "/api/v1/auth/logout", nil, hdrs); logout.status != 200 || logout.code != 0 {
		t.Fatalf("logout=%+v", logout)
	}
	if after := e.do(http.MethodGet, "/api/v1/users/me", nil, hdrs); after.status != 401 || after.code != 20002 {
		t.Fatalf("users/me after logout=%+v", after)
	}
}

func (e *smokeEnv) wsURL(ticket string) string {
	return "ws" + strings.TrimPrefix(e.srv.URL, "http") + "/ws?ticket=" + ticket
}

func (e *smokeEnv) verifyWebSocket(ticket string) {
	e.t.Helper()
	c, resp, err := websocket.DefaultDialer.Dial(e.wsURL(ticket), nil)
	if err != nil {
		e.t.Fatalf("ws dial: %v resp=%v", err, resp)
	}
	defer func() { _ = c.Close() }()
	if err := c.WriteMessage(websocket.TextMessage, []byte(`{"cmd":"ping","reqId":"e2e-1","ts":42}`)); err != nil {
		e.t.Fatalf("ws write: %v", err)
	}
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	for {
		_, raw, err := c.ReadMessage()
		if err != nil {
			e.t.Fatalf("ws read pong: %v", err)
		}
		f, err := wsproto.Decode(raw, 1<<20)
		if err != nil {
			e.t.Fatalf("ws decode: %v", err)
		}
		if f.Cmd == wsproto.CmdPong {
			if f.ReqID != "e2e-1" || f.TS != 42 {
				e.t.Fatalf("pong=%+v", f)
			}
			return
		}
	}
}

func (e *smokeEnv) verifyReusedTicket(ticket string) {
	e.t.Helper()
	_, resp, err := websocket.DefaultDialer.Dial(e.wsURL(ticket), nil)
	if err == nil || resp == nil {
		e.t.Fatalf("reused ticket should be rejected: err=%v resp=%v", err, resp)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		e.t.Fatalf("reused ticket status=%d want 401", resp.StatusCode)
	}
	_ = resp.Body.Close()
}
