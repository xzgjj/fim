//go:build integration

package gateway_integration_test

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	authpb "fim/app/auth/rpc/pb"
	"fim/app/gateway/config"
	"fim/app/gateway/server"
	"fim/pkg/jwtx"
	"fim/pkg/ratelimit"
	"fim/test/helpers/fakes"
)

func TestGatewayAuthFallbackWhenRedisUnavailable(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer func() { _ = rdb.Close() }()
	priv, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatalf("rsa: %v", err)
	}
	rule := ratelimit.Rule{Limit: 100, Window: time.Minute}
	cfg := config.Config{
		Name: "gateway-rest-int",
		HTTP: config.HTTPConfig{MaxBodyBytes: 1 << 20},
		RateLimit: config.RateLimitConfig{
			LoginIP: rule, LoginAccount: rule, APIUser: rule, WSHandshake: rule,
		},
	}
	authFake := &fakes.GatewayAuth{
		CheckResp: &authpb.CheckTokenResp{Valid: true, UserID: 7, DeviceID: "dev-1"},
	}
	app, err := server.New(server.Options{
		Config: cfg, Redis: rdb, Auth: authFake, Users: &fakes.GatewayUsers{},
		PublicKey: &priv.PublicKey, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	srv := httptest.NewServer(app.Handler())
	defer srv.Close()
	mr.Close() // force Redis unavailable so session check falls back to CheckToken
	token, err := jwtx.SignAccess(priv, 7, "dev-1", 55, time.Hour)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/users/me", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Device-Id", "dev-1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	var env struct {
		Code int             `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&env)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || env.Code != 0 {
		t.Fatalf("fallback valid status=%d env=%+v", resp.StatusCode, env)
	}
	authFake.CheckResp = &authpb.CheckTokenResp{Valid: false}
	resp2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request 2: %v", err)
	}
	var env2 struct {
		Code int `json:"code"`
	}
	_ = json.NewDecoder(resp2.Body).Decode(&env2)
	_ = resp2.Body.Close()
	if resp2.StatusCode != 401 || env2.Code != 20002 {
		t.Fatalf("fallback invalid status=%d code=%d want 401/20002", resp2.StatusCode, env2.Code)
	}
}
