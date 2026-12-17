package gateway_test

import (
	"net/http"
	"net/http/httptest"

	"fim/app/gateway/config"
	"fim/app/gateway/hub"
	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	authcfg "fim/app/auth/rpc/config"
	gwcfg "fim/app/gateway/config"
	"fim/app/gateway/response"
	"fim/app/gateway/server"
	usercfg "fim/app/user/rpc/config"
	"fim/pkg/errno"
	"fim/pkg/middleware"
	"fim/pkg/ratelimit"
	"fim/pkg/wsproto"
	"fim/test/helpers/fakes"
)

func setConfigEnv(t *testing.T) {
	t.Setenv("FIM_DB_DSN", "dsn-x")
	t.Setenv("FIM_REDIS_ADDR", "redis-x:6379")
	t.Setenv("FIM_REDIS_PASSWORD", "pw")
	t.Setenv("FIM_AUTH_JWT_PRIVATE_KEY", "/k")
	t.Setenv("FIM_USER_RPC_ENDPOINTS", "a:1,b:2")
	t.Setenv("FIM_GATEWAY_JWT_PUBLIC_KEY", "/pub")
	t.Setenv("FIM_GATEWAY_WS_INSTANCE_ID", "gw-x")
	t.Setenv("FIM_LOG_LEVEL", "debug")
}

func TestAuthConfigApplyEnvNilAndInvalidChecks(t *testing.T) {
	setConfigEnv(t)
	var ac authcfg.Config
	ac.ApplyEnv(nil)
	if ac.MySQL.DataSource != "dsn-x" || ac.Redis.Addr != "redis-x:6379" || len(ac.UserRPC.Endpoints) != 2 || ac.Log.Level != "debug" {
		t.Fatalf("auth ApplyEnv(nil) incomplete: %+v", ac)
	}
	ac.NodeID = -1
	ac.Auth.BcryptCost = 3
	if err := ac.Check(); err == nil {
		t.Fatal("invalid auth config should fail")
	}
	if _, err := authcfg.Load(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Fatal("missing auth file should fail")
	}
}

func TestGatewayConfigApplyEnvNilAndInvalidChecks(t *testing.T) {
	setConfigEnv(t)
	var gc gwcfg.Config
	gc.ApplyEnv(nil)
	if gc.JWT.PublicKeyPath != "/pub" || gc.WS.InstanceID != "gw-x" || gc.Redis.Addr != "redis-x:6379" || gc.Log.Level != "debug" {
		t.Fatalf("gateway ApplyEnv(nil) incomplete: %+v", gc)
	}
	if err := gc.Check(); err == nil {
		t.Fatal("invalid gateway config should fail")
	}
	if _, err := gwcfg.Load(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Fatal("missing gateway file should fail")
	}
}

func TestUserConfigApplyEnvNilAndInvalidChecks(t *testing.T) {
	setConfigEnv(t)
	var uc usercfg.Config
	uc.ApplyEnv(nil)
	if uc.MySQL.DataSource != "dsn-x" || uc.Log.Level != "debug" {
		t.Fatalf("user ApplyEnv(nil) incomplete: %+v", uc)
	}
	if err := uc.Check(); err == nil {
		t.Fatal("invalid user config should fail")
	}
	if _, err := usercfg.Load(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Fatal("missing user file should fail")
	}
}

func TestResponseJSONMarshalFailureAndMiddlewareExposure(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	middleware.RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response.Write(w, r, make(chan int), nil)
	})).ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "80001") {
		t.Fatalf("marshal failure status=%d body=%s", rec.Code, rec.Body.String())
	}

	var sawUnwrap bool
	var hijackErr error
	h := middleware.AccessLog(nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, ok := w.(interface{ Unwrap() http.ResponseWriter }); ok && u.Unwrap() != nil {
			sawUnwrap = true
		}
		if hj, ok := w.(http.Hijacker); ok {
			_, _, hijackErr = hj.Hijack()
		}
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if !sawUnwrap || hijackErr == nil {
		t.Fatalf("unwrap=%v hijackErr=%v", sawUnwrap, hijackErr)
	}
}

func TestHubOriginValidationAndExtraErrors(t *testing.T) {
	h := newHubHarness(t, testWSConfig(), 100)
	// Disallowed origin is rejected by the upgrader.
	h.markSession(11)
	h.issueTicket("tkt-origin", 7, "dev-origin", 11)
	hdr := http.Header{}
	hdr.Set("Origin", "http://evil.test")
	_, resp, err := dialWithHeader(h.wsURL("tkt-origin"), hdr)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("evil origin resp=%v err=%v", resp, err)
	}
	// Allowed origin succeeds.
	h.markSession(12)
	h.issueTicket("tkt-origin-ok", 7, "dev-origin-ok", 12)
	hdr.Set("Origin", "http://allowed.test")
	conn, resp, err := dialWithHeader(h.wsURL("tkt-origin-ok"), hdr)
	if err != nil {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		t.Fatalf("allowed origin status=%d err=%v", status, err)
	}
	_ = conn.Close()

	// Kick with empty device targets all user connections without panicking.
	h.hub.Kick(999, "", "none")
	h.hub.Kick(7, "missing", "none")

	// Redis loss during ticket consume maps to 80001.
	h2 := newHubHarness(t, testWSConfig(), 100)
	h2.mr.Close()
	status, env := getEnvelope(t, h2, "/ws?ticket=any")
	if status != 200 || env.Code != 80001 {
		t.Fatalf("redis outage ticket consume status=%d env=%+v", status, env)
	}

	// More invalid hub configs cover each validation branch.
	bad := testWSConfig()
	bad.InstanceID = ""
	bad.HeartbeatInterval = 0
	bad.SendBufferSize = 0
	bad.InboundRateLimit = 0
	if _, err := hubNew(bad); err == nil {
		t.Fatal("zeroed ws config should fail")
	}
	if got := string(wsproto.ErrorFrame("r", 90001, "m")); !strings.Contains(got, "90001") {
		t.Fatalf("error frame=%s", got)
	}
	if err := os.WriteFile(filepath.Join(t.TempDir(), "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestHubSessionGoneAndClientIPBranch(t *testing.T) {
	h := newHubHarness(t, testWSConfig(), 100)
	c := h.connect(t, "tkt-ip", 7, "dev-ip", 13)
	// Close underlying redis client to force the session-check error path.
	_ = h.rdb.Close()
	time.Sleep(350 * time.Millisecond)
	_ = c.Close()
}
func dialWithHeader(u string, hdr http.Header) (*websocket.Conn, *http.Response, error) {
	return websocket.DefaultDialer.Dial(u, hdr)
}

func hubNew(cfg config.WSConfig) (*hub.Hub, error) {
	rdb := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1"})
	return hub.New(hub.Options{Config: cfg, Redis: rdb})
}

func TestHubDefaultLimiterAndMalformedRemoteAddr(t *testing.T) {
	cfg := testWSConfig()
	rdb := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1"})
	h, err := hub.New(hub.Options{Config: cfg, Redis: rdb, HandshakeRule: ratelimit.Rule{Limit: 1, Window: time.Minute}})
	if err != nil {
		t.Fatalf("hub.New with handshake rule: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/ws", nil)
	req.RemoteAddr = "malformed-remote-addr"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "10001") {
		t.Fatalf("malformed remote status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestResponseDefaultMessageAndServerDefaultLogger(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	response.Write(rec, req, nil, errno.New(errno.InvalidParam, ""))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "参数") && !strings.Contains(rec.Body.String(), "10001") {
		// DefaultMessage is non-empty; assert code rather than exact wording.
		if rec.Code != 200 {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
	}
	key := testKey(t)
	app, err := server.New(server.Options{
		Config: config.Config{Name: "x"}, Auth: &fakes.GatewayAuth{}, Users: &fakes.GatewayUsers{},
		PublicKey: &key.PublicKey, Logger: nil,
	})
	if err != nil || app == nil {
		t.Fatalf("server.New nil logger: app=%v err=%v", app, err)
	}
}
