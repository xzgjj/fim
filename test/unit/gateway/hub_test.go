package gateway_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"

	"fim/app/gateway/config"
	"fim/app/gateway/hub"
	"fim/app/gateway/response"
	"fim/app/gateway/server"
	"fim/pkg/ratelimit"
	"fim/pkg/redisx"
	"fim/pkg/wsproto"
	"fim/test/helpers/fakes"
)

func testWSConfig() config.WSConfig {
	return config.WSConfig{
		InstanceID:           "gw-a",
		HeartbeatInterval:    60 * time.Millisecond,
		PongTimeout:          250 * time.Millisecond,
		ConnTTL:              time.Second,
		WriteTimeout:         100 * time.Millisecond,
		SendBufferSize:       8,
		MaxFrameBytes:        1024,
		MaxConnsPerUser:      2,
		InboundRateLimit:     1000,
		InboundBurst:         100,
		SessionCheckInterval: 150 * time.Millisecond,
		ShutdownGrace:        80 * time.Millisecond,
	}
}

type hubHarness struct {
	hub  *hub.Hub
	mr   *miniredis.Miniredis
	rdb  *redis.Client
	srv  *httptest.Server
	wsCf config.WSConfig
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newHubHarness(t *testing.T, wsCfg config.WSConfig, handshakeLimit int) *hubHarness {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr(), MaxRetries: -1, DialTimeout: 50 * time.Millisecond})
	limitRule := ratelimit.Rule{Limit: handshakeLimit, Window: time.Minute}
	rules := map[string]ratelimit.Rule{"ws-handshake": limitRule}
	limiter := ratelimit.New(rdb, rules, discardLogger(), nil)
	wsHub, err := hub.New(hub.Options{
		Config: wsCfg, Redis: rdb, Limiter: limiter, HandshakeRule: limitRule,
		Logger: discardLogger(), AllowedOrigins: []string{"http://allowed.test"},
	})
	if err != nil {
		t.Fatalf("hub.New: %v", err)
	}
	key := testKey(t)
	gwCfg := config.Config{
		Name: "fim-gateway",
		HTTP: config.HTTPConfig{MaxBodyBytes: 1024, AllowOrigins: []string{"http://allowed.test"}},
		RateLimit: config.RateLimitConfig{
			LoginIP: ratelimitRule(100), LoginAccount: ratelimitRule(100),
			APIUser: ratelimitRule(100), WSHandshake: limitRule,
		},
	}
	app, err := server.New(server.Options{
		Config: gwCfg, Redis: rdb, Auth: &fakes.GatewayAuth{}, Users: &fakes.GatewayUsers{},
		PublicKey: &key.PublicKey, Logger: discardLogger(), Limiter: limiter, WSHandler: wsHub,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	srv := httptest.NewServer(app.Handler())
	t.Cleanup(func() {
		srv.Close()
		_ = rdb.Close()
	})
	return &hubHarness{hub: wsHub, mr: mr, rdb: rdb, srv: srv, wsCf: wsCfg}
}

func (h *hubHarness) issueTicket(ticket string, uid int64, did string, sid int64) {
	_ = h.mr.Set(redisx.WSTicketKey(ticket), fmt.Sprintf("%d:%s:%d", uid, did, sid))
}

func (h *hubHarness) markSession(sid int64) {
	_ = h.mr.Set(redisx.SessionKey(sid), "1")
}

func (h *hubHarness) wsURL(ticket string) string {
	return "ws" + strings.TrimPrefix(h.srv.URL, "http") + "/ws?ticket=" + url.QueryEscape(ticket)
}

func (h *hubHarness) connect(t *testing.T, ticket string, uid int64, did string, sid int64) *websocket.Conn {
	t.Helper()
	h.markSession(sid)
	h.issueTicket(ticket, uid, did, sid)
	conn, resp, err := websocket.DefaultDialer.Dial(h.wsURL(ticket), nil)
	if err != nil {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		t.Fatalf("dial %s: status=%d err=%v", ticket, status, err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func getEnvelope(t *testing.T, h *hubHarness, path string) (int, response.Envelope) {
	t.Helper()
	resp, err := http.Get(h.srv.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	var env response.Envelope
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("decode envelope for %s: %v", path, err)
	}
	return resp.StatusCode, env
}

func readFrame(t *testing.T, c *websocket.Conn, timeout time.Duration) (wsproto.Frame, error) {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(timeout))
	_, raw, err := c.ReadMessage()
	if err != nil {
		return wsproto.Frame{}, err
	}
	var f wsproto.Frame
	if err := json.Unmarshal(raw, &f); err != nil {
		return wsproto.Frame{}, err
	}
	return f, nil
}

// waitCmd reads frames (skipping server heartbeat pings) until cmd matches.
func waitCmd(t *testing.T, c *websocket.Conn, want string, timeout time.Duration) wsproto.Frame {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		f, err := readFrame(t, c, time.Until(deadline))
		if err != nil {
			t.Fatalf("waiting for %q: %v", want, err)
		}
		if f.Cmd == want {
			return f
		}
	}
}

func waitClosed(t *testing.T, c *websocket.Conn, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		_ = c.SetReadDeadline(deadline)
		_, _, err := c.ReadMessage()
		if err != nil {
			var ne interface{ Timeout() bool }
			if errors.As(err, &ne) && ne.Timeout() {
				t.Fatalf("connection still open after %s", timeout)
			}
			return
		}
	}
}

func waitFor(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("condition not met within %s", timeout)
}

func TestHubHandshakeTicketValidation(t *testing.T) {
	h := newHubHarness(t, testWSConfig(), 100)
	status, env := getEnvelope(t, h, "/ws")
	if status != 200 || env.Code != 10001 {
		t.Fatalf("missing ticket: status=%d env=%+v", status, env)
	}
	status, env = getEnvelope(t, h, "/ws?ticket=nope")
	if status != 401 || env.Code != 20004 {
		t.Fatalf("unknown ticket: status=%d env=%+v", status, env)
	}
	for _, bad := range []string{"garbage", "12:dev", "0:dev:1", "12:dev:0", "x:dev:1", "12::1"} {
		h.issueTicket("bad-"+bad, 12, "dev-1", 5)
		_ = h.mr.Set(redisx.WSTicketKey("bad-"+bad), bad)
		status, env = getEnvelope(t, h, "/ws?ticket="+url.QueryEscape("bad-"+bad))
		if status != 401 || env.Code != 20004 {
			t.Fatalf("malformed ticket value %q: status=%d env=%+v", bad, status, env)
		}
		if h.mr.Exists(redisx.WSTicketKey("bad-" + bad)) {
			t.Fatalf("ticket %q not consumed", bad)
		}
	}
	conn := h.connect(t, "tkt-1", 7, "dev-1", 9)
	waitFor(t, time.Second, func() bool { return len(h.hub.OnlineDevices(7)) == 1 })
	if h.mr.Exists(redisx.WSTicketKey("tkt-1")) {
		t.Fatal("ticket key still exists after GETDEL")
	}
	waitFor(t, time.Second, func() bool { return h.mr.HGet(redisx.ConnKey(7, "dev-1"), "gatewayId") == "gw-a" })
	if !h.mr.Exists(redisx.ConnKey(7, "dev-1")) {
		t.Fatal("conn registry key missing")
	}
	// Same ticket cannot be reused.
	_, resp, err := websocket.DefaultDialer.Dial(h.wsURL("tkt-1"), nil)
	if err == nil || resp == nil || resp.StatusCode != 401 {
		t.Fatalf("reused ticket should be rejected with 401: resp=%v err=%v", resp, err)
	}
	_ = conn.Close()
	waitFor(t, time.Second, func() bool { return h.hub.ConnCount() == 0 })
}

func TestHubHandshakeRateLimit(t *testing.T) {
	h := newHubHarness(t, testWSConfig(), 1)
	_ = h.connect(t, "tkt-rl", 7, "dev-1", 9)
	status, env := getEnvelope(t, h, "/ws?ticket=any")
	if status != 429 || env.Code != 90001 {
		t.Fatalf("rate limited handshake: status=%d env=%+v", status, env)
	}
}

func TestHubFailedUpgradeConsumesTicket(t *testing.T) {
	h := newHubHarness(t, testWSConfig(), 100)
	h.markSession(9)
	h.issueTicket("tkt-plain", 7, "dev-1", 9)
	// A plain HTTP GET is not a WebSocket upgrade: ticket is consumed before Upgrade.
	resp, err := http.Get(h.srv.URL + "/ws?ticket=tkt-plain")
	if err != nil {
		t.Fatalf("plain GET: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusSwitchingProtocols || resp.StatusCode == 401 {
		t.Fatalf("plain GET should fail upgrade, got status=%d", resp.StatusCode)
	}
	if h.mr.Exists(redisx.WSTicketKey("tkt-plain")) {
		t.Fatal("ticket should be consumed before upgrade")
	}
	_, dialResp, dialErr := websocket.DefaultDialer.Dial(h.wsURL("tkt-plain"), nil)
	if dialErr == nil || dialResp == nil || dialResp.StatusCode != 401 {
		t.Fatalf("reuse after failed upgrade should be 401: resp=%v err=%v", dialResp, dialErr)
	}
	status, env := getEnvelope(t, h, "/ws?ticket=tkt-plain")
	if status != 401 || env.Code != 20004 {
		t.Fatalf("consumed ticket status=%d env=%+v", status, env)
	}
}

func TestHubFrameContract(t *testing.T) {
	h := newHubHarness(t, testWSConfig(), 100)
	c := h.connect(t, "tkt-frames", 7, "dev-1", 9)
	send := func(raw string) {
		if err := c.WriteMessage(websocket.TextMessage, []byte(raw)); err != nil {
			t.Fatalf("write %s: %v", raw, err)
		}
	}
	send(`{"cmd":"ping","reqId":"r1","ts":123,"data":{"ts":456}}`)
	pong := waitCmd(t, c, wsproto.CmdPong, time.Second)
	var pongData struct {
		Ts int64 `json:"ts"`
	}
	_ = json.Unmarshal(pong.Data, &pongData)
	if pong.ReqID != "r1" || pong.TS != 456 || pongData.Ts != 456 {
		t.Fatalf("pong frame=%+v data=%+v", pong, pongData)
	}
	send(`{"cmd":"ping","reqId":"r2","ts":999}`)
	pong = waitCmd(t, c, wsproto.CmdPong, time.Second)
	if pong.TS != 999 || pong.ReqID != "r2" {
		t.Fatalf("pong empty-data echo=%+v", pong)
	}
	send(`not-json`)
	ef := waitCmd(t, c, wsproto.CmdError, time.Second)
	assertErrorCode(t, ef, 10001)
	send(`{"cmd":"unknown.cmd","reqId":"r3","ts":1}`)
	ef = waitCmd(t, c, wsproto.CmdError, time.Second)
	assertErrorCode(t, ef, 10001)
	if ef.ReqID != "r3" {
		t.Fatalf("error frame reqId=%q want r3", ef.ReqID)
	}
	send(`{"cmd":"msg.send","reqId":"r4","ts":1}`)
	ef = waitCmd(t, c, wsproto.CmdError, time.Second)
	assertErrorCode(t, ef, 10001)
	send(`{"cmd":"ping","reqId":"r5","ts":5}`)
	if f := waitCmd(t, c, wsproto.CmdPong, time.Second); f.ReqID != "r5" {
		t.Fatalf("connection should stay open, got %+v", f)
	}
}

func assertErrorCode(t *testing.T, f wsproto.Frame, want int) {
	t.Helper()
	var data wsproto.ErrorData
	if err := json.Unmarshal(f.Data, &data); err != nil {
		t.Fatalf("error frame data invalid: %+v err=%v", f, err)
	}
	if data.Code != want {
		t.Fatalf("error code=%d want %d (frame=%+v)", data.Code, want, f)
	}
}

func TestHubConnectionLimitAndReconnect(t *testing.T) {
	cfg := testWSConfig()
	cfg.MaxConnsPerUser = 1
	h := newHubHarness(t, cfg, 100)
	c1 := h.connect(t, "tkt-a", 7, "dev-1", 9)
	waitFor(t, time.Second, func() bool { return len(h.hub.OnlineDevices(7)) == 1 })
	h.markSession(10)
	h.issueTicket("tkt-b", 7, "dev-2", 10)
	c2, resp, err := websocket.DefaultDialer.Dial(h.wsURL("tkt-b"), nil)
	if err != nil {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		t.Fatalf("over-limit dial should upgrade then send error frame: status=%d err=%v", status, err)
	}
	t.Cleanup(func() { _ = c2.Close() })
	ef := waitCmd(t, c2, wsproto.CmdError, time.Second)
	assertErrorCode(t, ef, 90001)
	waitClosed(t, c2, time.Second)
	if got := h.hub.OnlineDevices(7); len(got) != 1 || got[0] != "dev-1" {
		t.Fatalf("over-limit conn must not take a slot: %v", got)
	}
	// Reconnecting the same device replaces the old connection.
	c3 := h.connect(t, "tkt-c", 7, "dev-1", 9)
	waitClosed(t, c1, time.Second)
	if got := h.hub.OnlineDevices(7); len(got) != 1 || got[0] != "dev-1" || h.hub.ConnCount() != 1 {
		t.Fatalf("reconnect state devices=%v count=%d", got, h.hub.ConnCount())
	}
	_ = c3.Close()
	waitFor(t, time.Second, func() bool { return h.hub.ConnCount() == 0 })
}

func TestHubOversizeFrameClosesConnection(t *testing.T) {
	h := newHubHarness(t, testWSConfig(), 100)
	c := h.connect(t, "tkt-big", 7, "dev-1", 9)
	big := `{"cmd":"ping","ts":1,"pad":"` + strings.Repeat("x", 2000) + `"}`
	_ = c.WriteMessage(websocket.TextMessage, []byte(big))
	waitClosed(t, c, time.Second)
	waitFor(t, time.Second, func() bool { return h.hub.ConnCount() == 0 })
}

func TestHubInboundRateLimit(t *testing.T) {
	cfg := testWSConfig()
	cfg.InboundRateLimit = 0.001
	cfg.InboundBurst = 1
	h := newHubHarness(t, cfg, 100)
	c := h.connect(t, "tkt-rate", 7, "dev-1", 9)
	sendPing := func() {
		_ = c.WriteMessage(websocket.TextMessage, []byte(`{"cmd":"ping","ts":7,"data":{"ts":7}}`))
	}
	// First frame consumes the single burst token; subsequent ones are limited.
	for i := 0; i < 6; i++ {
		sendPing()
	}
	sawError := false
	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		f, err := readFrame(t, c, time.Until(deadline))
		if err != nil {
			break
		}
		if f.Cmd == wsproto.CmdError {
			var data wsproto.ErrorData
			_ = json.Unmarshal(f.Data, &data)
			if data.Code == 90001 {
				sawError = true
			}
		}
	}
	if !sawError {
		t.Fatal("expected error 90001 frame for inbound rate limit")
	}
	waitClosed(t, c, time.Second)
}

func TestHubLocalDeliverKickAndErrors(t *testing.T) {
	h := newHubHarness(t, testWSConfig(), 100)
	c := h.connect(t, "tkt-deliver", 7, "dev-1", 9)
	waitFor(t, time.Second, func() bool { return len(h.hub.OnlineDevices(7)) == 1 })
	frame := wsproto.MustEncode(wsproto.CmdPong, "d1", map[string]int64{"ts": 11})
	if err := h.hub.LocalDeliver(7, "dev-1", frame); err != nil {
		t.Fatalf("LocalDeliver: %v", err)
	}
	if f := waitCmd(t, c, wsproto.CmdPong, time.Second); f.ReqID != "d1" {
		t.Fatalf("delivered frame=%+v", f)
	}
	if err := h.hub.LocalDeliver(7, "missing", frame); !errors.Is(err, hub.ErrNotLocal) {
		t.Fatalf("missing device err=%v want ErrNotLocal", err)
	}
	h.hub.Kick(7, "dev-1", "banned")
	kf := waitCmd(t, c, wsproto.CmdKick, time.Second)
	var kd map[string]string
	_ = json.Unmarshal(kf.Data, &kd)
	if kd["reason"] != "banned" {
		t.Fatalf("kick frame data=%v", kd)
	}
	waitClosed(t, c, time.Second)
	waitFor(t, time.Second, func() bool { return h.hub.ConnCount() == 0 })
}

func TestHubSlowConnectionClosed(t *testing.T) {
	cfg := testWSConfig()
	cfg.SendBufferSize = 1
	cfg.WriteTimeout = 30 * time.Millisecond
	h := newHubHarness(t, cfg, 100)
	_ = h.connect(t, "tkt-slow", 7, "dev-1", 9)
	waitFor(t, time.Second, func() bool { return len(h.hub.OnlineDevices(7)) == 1 })
	big := wsproto.MustEncode(wsproto.CmdKick, "", map[string]string{"reason": strings.Repeat("x", 128*1024)})
	var deliverErr error
	for i := 0; i < 500; i++ {
		if deliverErr = h.hub.LocalDeliver(7, "dev-1", big); deliverErr != nil {
			break
		}
	}
	if deliverErr == nil {
		t.Fatal("slow connection should eventually reject delivery")
	}
	if !errors.Is(deliverErr, hub.ErrSlowConsumer) && !errors.Is(deliverErr, hub.ErrNotLocal) {
		t.Fatalf("unexpected slow consumer error: %v", deliverErr)
	}
	waitFor(t, 2*time.Second, func() bool { return h.hub.ConnCount() == 0 })
}

func TestHubGracefulShutdown(t *testing.T) {
	h := newHubHarness(t, testWSConfig(), 100)
	c := h.connect(t, "tkt-shut", 7, "dev-1", 9)
	waitFor(t, time.Second, func() bool { return len(h.hub.OnlineDevices(7)) == 1 })
	done := make(chan struct{})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		h.hub.Shutdown(ctx)
		close(done)
	}()
	rf := waitCmd(t, c, wsproto.CmdServerReconnect, time.Second)
	var rd map[string]string
	_ = json.Unmarshal(rf.Data, &rd)
	if rd["reason"] != "shutdown" {
		t.Fatalf("reconnect reason=%v", rd)
	}
	status, env := getEnvelope(t, h, "/ws?ticket=late")
	if status != 429 || env.Code != 90001 {
		t.Fatalf("draining should reject handshakes: status=%d env=%+v", status, env)
	}
	waitClosed(t, c, time.Second)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Shutdown did not return")
	}
	if !h.hub.Draining() || h.hub.ConnCount() != 0 {
		t.Fatalf("hub state after shutdown draining=%v count=%d", h.hub.Draining(), h.hub.ConnCount())
	}
}

func TestHubNewValidation(t *testing.T) {
	cfg := testWSConfig()
	if _, err := hub.New(hub.Options{Config: cfg}); err == nil {
		t.Fatal("nil redis must fail")
	}
	bad := cfg
	bad.ConnTTL = bad.HeartbeatInterval
	if _, err := hub.New(hub.Options{Config: bad, Redis: redis.NewClient(&redis.Options{})}); err == nil {
		t.Fatal("connTTL <= heartbeat must fail")
	}
	if _, err := hub.New(hub.Options{Config: cfg, Redis: redis.NewClient(&redis.Options{})}); err == nil {
		t.Fatal("missing limiter and handshake rule must fail")
	}
}

func TestHubUserCountAndDisallowedOrigin(t *testing.T) {
	h := newHubHarness(t, testWSConfig(), 100)
	if h.hub.UserCount() != 0 || h.hub.ConnCount() != 0 {
		t.Fatalf("fresh hub counts users=%d conns=%d", h.hub.UserCount(), h.hub.ConnCount())
	}
	h.markSession(5)
	h.issueTicket("origin-t", 5, "d5", 5)
	hdr := http.Header{"Origin": {"http://evil.test"}}
	conn, resp, err := websocket.DefaultDialer.Dial(h.wsURL("origin-t"), hdr)
	if err == nil {
		_ = conn.Close()
		t.Fatal("disallowed Origin handshake should fail")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		t.Fatalf("disallowed Origin status=%d err=%v", status, err)
	}
	_ = h.connect(t, "ok-t", 5, "d5", 5)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if h.hub.UserCount() == 1 && h.hub.ConnCount() == 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("hub counts after connect users=%d conns=%d", h.hub.UserCount(), h.hub.ConnCount())
}
