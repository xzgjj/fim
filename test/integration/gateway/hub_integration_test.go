//go:build integration

package gateway_integration_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"

	"fim/app/gateway/config"
	"fim/app/gateway/hub"
	"fim/app/gateway/server"
	"fim/pkg/ratelimit"
	"fim/pkg/redisx"
	"fim/pkg/wsproto"
	"fim/test/helpers/fakes"
)

type wsHarness struct {
	t       *testing.T
	mr      *miniredis.Miniredis
	hub     *hub.Hub
	srv     *httptest.Server
	cfg     config.Config
	baseURL string
}

func integrationCfg() config.Config {
	return config.Config{
		Name: "gateway-int",
		HTTP: config.HTTPConfig{
			AllowOrigins: []string{"http://allowed.test"},
		},
		RateLimit: config.RateLimitConfig{
			WSHandshake: ratelimit.Rule{Limit: 100, Window: time.Minute},
		},
		WS: config.WSConfig{
			InstanceID:           "gw-int",
			HeartbeatInterval:    40 * time.Millisecond,
			PongTimeout:          160 * time.Millisecond,
			ConnTTL:              2 * time.Second,
			WriteTimeout:         100 * time.Millisecond,
			SendBufferSize:       8,
			MaxFrameBytes:        1024,
			MaxConnsPerUser:      2,
			InboundRateLimit:     1000,
			InboundBurst:         100,
			SessionCheckInterval: 80 * time.Millisecond,
			ShutdownGrace:        120 * time.Millisecond,
		},
	}
}

func newWSHarness(t *testing.T) *wsHarness {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := integrationCfg()
	limiter := ratelimit.New(rdb, map[string]ratelimit.Rule{
		"ws-handshake": cfg.RateLimit.WSHandshake,
	}, logger, nil)
	h, err := hub.New(hub.Options{
		Config: cfg.WS, Redis: rdb, Limiter: limiter, Logger: logger,
		AllowedOrigins: cfg.HTTP.AllowOrigins,
	})
	if err != nil {
		t.Fatalf("hub.New: %v", err)
	}
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatalf("rsa: %v", err)
	}
	app, err := server.New(server.Options{
		Config: cfg, Redis: rdb,
		Auth: &fakes.GatewayAuth{}, Users: &fakes.GatewayUsers{},
		PublicKey: &key.PublicKey, Logger: logger, Limiter: limiter,
		WSHandler: h,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	srv := httptest.NewServer(app.Handler())
	t.Cleanup(func() {
		h.Shutdown(context.Background())
		srv.Close()
		_ = rdb.Close()
	})
	return &wsHarness{t: t, mr: mr, hub: h, srv: srv, cfg: cfg, baseURL: srv.URL}
}

func (h *wsHarness) connect(ticket string, uid int64, device string, sid int64) *websocket.Conn {
	h.t.Helper()
	if ticket != "" {
		_ = h.mr.Set(redisx.WSTicketKey(ticket), ticketValue(uid, device, sid))
	}
	_ = h.mr.Set(redisx.SessionKey(sid), "1")
	url := "ws" + strings.TrimPrefix(h.srv.URL, "http") + "/ws?ticket=" + ticket
	c, resp, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		h.t.Fatalf("dial %s: %v (resp=%v)", ticket, err, resp)
	}
	return c
}

func ticketValue(uid int64, device string, sid int64) string {
	return strconv.FormatInt(uid, 10) + ":" + device + ":" + strconv.FormatInt(sid, 10)
}

func readFrame(t *testing.T, c *websocket.Conn, timeout time.Duration) (*wsproto.Frame, error) {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(timeout))
	for {
		_, raw, err := c.ReadMessage()
		if err != nil {
			return nil, err
		}
		f, err := wsproto.Decode(raw, 1<<20)
		if err != nil {
			t.Fatalf("decode frame: %v", err)
		}
		if f.Cmd == wsproto.CmdPing {
			continue
		}
		return f, nil
	}
}

func waitConnGone(t *testing.T, mr *miniredis.Miniredis, uid int64, device string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	key := redisx.ConnKey(uid, device)
	for time.Now().Before(deadline) {
		if !mr.Exists(key) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("conn registry key %s still exists", key)
}

func TestHubDeadConnectionTimeoutAndCleanup(t *testing.T) {
	h := newWSHarness(t)
	c := h.connect("tkt-dead", 101, "dev-dead", 501)
	defer func() { _ = c.Close() }()
	// Do not send any frames; server PongTimeout must close and unregister the conn.
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	for {
		if _, _, err := c.ReadMessage(); err != nil {
			break
		}
	}
	waitConnGone(t, h.mr, 101, "dev-dead")
}

func TestHubHeartbeatKeepsAliveAndSessionExpiryFrame(t *testing.T) {
	h := newWSHarness(t)
	c := h.connect("tkt-alive", 102, "dev-alive", 502)
	defer func() { _ = c.Close() }()
	stop := make(chan struct{})
	var writeMu sync.Mutex
	go sendPings(c, &writeMu, h.cfg.WS.PongTimeout/3, stop)
	time.Sleep(5 * h.cfg.WS.PongTimeout)
	_ = h.mr.Del(redisx.SessionKey(502))
	f := readUntilCmd(t, c, wsproto.CmdAuthExpired, time.Second)
	close(stop)
	if f.Cmd != wsproto.CmdAuthExpired {
		t.Fatalf("cmd=%q want auth.expired", f.Cmd)
	}
}

func readUntilCmd(t *testing.T, c *websocket.Conn, want string, timeout time.Duration) *wsproto.Frame {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		f, err := readFrame(t, c, time.Until(deadline))
		if err != nil {
			t.Fatalf("waiting %s: %v", want, err)
		}
		if f.Cmd == want {
			return f
		}
	}
	t.Fatalf("timeout waiting %s", want)
	return nil
}

func sendPings(c *websocket.Conn, mu *sync.Mutex, every time.Duration, stop <-chan struct{}) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			mu.Lock()
			err := c.WriteMessage(websocket.TextMessage, []byte(`{"cmd":"ping","ts":1}`))
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}
}

func TestHubRedisOutageKeepsConnection(t *testing.T) {
	h := newWSHarness(t)
	c := h.connect("tkt-out", 103, "dev-out", 503)
	defer func() { _ = c.Close() }()
	stop := make(chan struct{})
	var writeMu sync.Mutex
	go sendPings(c, &writeMu, h.cfg.WS.PongTimeout/3, stop)
	defer close(stop)
	h.mr.Close()
	time.Sleep(3 * h.cfg.WS.SessionCheckInterval)
	writeMu.Lock()
	err := c.WriteMessage(websocket.TextMessage, []byte(`{"cmd":"ping","reqId":"p1","ts":5}`))
	writeMu.Unlock()
	if err != nil {
		t.Fatalf("write ping after redis outage: %v", err)
	}
	f := readUntilCmd(t, c, wsproto.CmdPong, time.Second)
	if f.Cmd != wsproto.CmdPong {
		t.Fatalf("cmd=%q want pong", f.Cmd)
	}
}

func TestHubGracefulShutdownBroadcast(t *testing.T) {
	h := newWSHarness(t)
	c := h.connect("tkt-sd", 104, "dev-sd", 504)
	defer func() { _ = c.Close() }()
	done := make(chan struct{})
	go func() { h.hub.Shutdown(context.Background()); close(done) }()
	f, err := readFrame(t, c, time.Second)
	if err != nil {
		t.Fatalf("read reconnect frame: %v", err)
	}
	if f.Cmd != wsproto.CmdServerReconnect {
		t.Fatalf("cmd=%q want server.reconnect", f.Cmd)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Shutdown did not return")
	}
	_ = h.mr.Set(redisx.WSTicketKey("tkt-after"), ticketValue(105, "dev-x", 505))
	resp, err := http.Get(h.srv.URL + "/ws?ticket=tkt-after")
	if err != nil {
		t.Fatalf("get after shutdown: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("draining handshake status=%d want 429", resp.StatusCode)
	}
}
