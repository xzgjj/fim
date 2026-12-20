package hub

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"

	"fim/app/gateway/config"
	"fim/app/gateway/response"
	"fim/pkg/errno"
	"fim/pkg/observability"
	"fim/pkg/ratelimit"
	"fim/pkg/redisx"
	"fim/pkg/safe"
	"fim/pkg/wsproto"
)

// Sentinel errors returned by LocalDeliver.
var (
	ErrNotLocal     = errors.New("hub: connection not local")
	ErrSlowConsumer = errors.New("hub: send queue full or write timeout")
)

// FrameHandler handles business WS frames (msg.*, conv.pin) for a connection.
type FrameHandler interface {
	HandleFrame(ctx context.Context, userID int64, deviceID string, f *wsproto.Frame) [][]byte
}

// Options carries Hub dependencies.
type Options struct {
	Config         config.WSConfig
	Redis          redis.Cmdable
	Limiter        *ratelimit.Limiter
	HandshakeRule  ratelimit.Rule
	Logger         *slog.Logger
	AllowedOrigins []string
	Now            func() time.Time
	Frames         FrameHandler
	OnOpen         func(userID int64, deviceID string)
	OnActivity     func(userID int64)
	OnClose        func(userID int64, deviceID string)
}

// Hub owns all local WebSocket connections and their lifecycle.
type Hub struct {
	cfg        config.WSConfig
	rdb        redis.Cmdable
	limiter    *ratelimit.Limiter
	logger     *slog.Logger
	now        func() time.Time
	reg        *registry
	upgrader   websocket.Upgrader
	seq        atomic.Int64
	draining   atomic.Bool
	connMu     sync.Mutex // guards closing + wg.Add in startConn vs Shutdown
	closing    bool
	wg         sync.WaitGroup
	frames     FrameHandler
	onOpen     func(userID int64, deviceID string)
	onActivity func(userID int64)
	onClose    func(userID int64, deviceID string)
}

// New validates opts and builds a Hub.
func New(opts Options) (*Hub, error) {
	if opts.Redis == nil {
		return nil, errors.New("hub: Redis is required")
	}
	if err := validateConfig(opts.Config); err != nil {
		return nil, err
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	limiter := opts.Limiter
	if limiter == nil {
		if !opts.HandshakeRule.Valid() {
			return nil, errors.New("hub: limiter or valid handshake rule is required")
		}
		limiter = ratelimit.New(opts.Redis, map[string]ratelimit.Rule{"ws-handshake": opts.HandshakeRule}, opts.Logger, opts.Now)
	}
	allowed := append([]string(nil), opts.AllowedOrigins...)
	h := &Hub{
		cfg: opts.Config, rdb: opts.Redis, limiter: limiter, logger: opts.Logger,
		now: opts.Now, reg: newRegistry(), frames: opts.Frames,
		onOpen: opts.OnOpen, onActivity: opts.OnActivity, onClose: opts.OnClose,
	}
	h.upgrader = websocket.Upgrader{CheckOrigin: func(r *http.Request) bool {
		return originAllowed(r.Header.Get("Origin"), allowed)
	}}
	return h, nil
}

func validateConfig(cfg config.WSConfig) error {
	var problems []string
	if cfg.InstanceID == "" {
		problems = append(problems, "instanceId is required")
	}
	if cfg.HeartbeatInterval <= 0 || cfg.PongTimeout <= 0 || cfg.WriteTimeout <= 0 || cfg.SessionCheckInterval <= 0 || cfg.ShutdownGrace <= 0 {
		problems = append(problems, "ws durations must be positive")
	}
	if cfg.ConnTTL <= cfg.HeartbeatInterval {
		problems = append(problems, "connTTL must exceed heartbeatInterval")
	}
	if cfg.PongTimeout <= cfg.HeartbeatInterval {
		problems = append(problems, "pongTimeout must exceed heartbeatInterval")
	}
	if cfg.SendBufferSize <= 0 || cfg.MaxFrameBytes <= 0 || cfg.MaxConnsPerUser <= 0 {
		problems = append(problems, "ws buffer/frame/conn limits must be positive")
	}
	if cfg.InboundRateLimit <= 0 || cfg.InboundBurst <= 0 {
		problems = append(problems, "ws inbound rate limit/burst must be positive")
	}
	if len(problems) > 0 {
		return errors.New("hub: invalid config: " + strings.Join(problems, "; "))
	}
	return nil
}

func originAllowed(origin string, allowed []string) bool {
	if origin == "" {
		return true
	}
	for _, item := range allowed {
		if item == "*" || strings.EqualFold(strings.TrimRight(item, "/"), origin) {
			return true
		}
	}
	return false
}

// ServeHTTP lets Hub be mounted directly as the /ws route handler.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) { h.ServeWS(w, r) }

// ServeWS handles GET /ws?ticket=<ticket> (handshake + upgrade).
func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request) {
	if h.draining.Load() {
		observability.Default().Inc("fim_ws_handshake_total", map[string]string{"result": "draining"})
		response.Write(w, r, nil, errno.New(errno.RateLimited, "服务正在下线"))
		return
	}
	if !h.limiter.Allow(r.Context(), "ws-handshake", clientIP(r)) {
		observability.Default().Inc("fim_ws_handshake_total", map[string]string{"result": "rate_limited"})
		response.Write(w, r, nil, errno.New(errno.RateLimited, ""))
		return
	}
	ticket := r.URL.Query().Get("ticket")
	if ticket == "" {
		observability.Default().Inc("fim_ws_handshake_total", map[string]string{"result": "invalid"})
		response.Write(w, r, nil, errno.New(errno.InvalidParam, "缺少 ticket"))
		return
	}
	val, err := redisx.TakeOnce(r.Context(), h.rdb, redisx.WSTicketKey(ticket))
	if err != nil {
		observability.Default().Inc("fim_ws_handshake_total", map[string]string{"result": "ticket_error"})
		h.handleTakeError(w, r, err)
		return
	}
	uid, did, sid, ok := parseTicketValue(val)
	if !ok {
		observability.Default().Inc("fim_ws_handshake_total", map[string]string{"result": "invalid"})
		response.Write(w, r, nil, errno.New(errno.WsTicketInvalid, ""))
		return
	}
	if h.reg.full(uid, did, h.cfg.MaxConnsPerUser) {
		observability.Default().Inc("fim_ws_handshake_total", map[string]string{"result": "rate_limited"})
		h.rejectAfterUpgrade(w, r, errno.New(errno.RateLimited, "连接数超限"))
		return
	}
	ws, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		observability.Default().Inc("fim_ws_handshake_total", map[string]string{"result": "upgrade_failed"})
		h.logger.Warn("ws upgrade failed", slog.Any("error", err))
		return
	}
	c := h.newConn(uid, did, sid, ws)
	if !h.registerAndStart(c) {
		observability.Default().Inc("fim_ws_handshake_total", map[string]string{"result": "rejected"})
		h.writeAndClose(ws, errno.New(errno.RateLimited, "服务正在下线"))
		return
	}
	observability.Default().Inc("fim_ws_handshake_total", map[string]string{"result": "ok"})
	if h.onOpen != nil {
		go safe.Call(h.logger, "presence onOpen", func() { h.onOpen(uid, did) })
	}
}

func (h *Hub) handleTakeError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, redis.Nil) {
		response.Write(w, r, nil, errno.New(errno.WsTicketInvalid, ""))
		return
	}
	h.logger.Error("ws ticket consume failed", slog.Any("error", err))
	response.Write(w, r, nil, errno.New(errno.InternalError, "票据校验失败"))
}

func parseTicketValue(val string) (uid int64, did string, sid int64, ok bool) {
	parts := strings.SplitN(val, ":", 3)
	if len(parts) != 3 {
		return 0, "", 0, false
	}
	uid, err1 := strconv.ParseInt(parts[0], 10, 64)
	sid, err2 := strconv.ParseInt(parts[2], 10, 64)
	if err1 != nil || err2 != nil || uid <= 0 || sid <= 0 || parts[1] == "" {
		return 0, "", 0, false
	}
	return uid, parts[1], sid, true
}

func (h *Hub) newConn(uid int64, did string, sid int64, ws *websocket.Conn) *Conn {
	return &Conn{
		id: fmt.Sprintf("%s-%d", h.cfg.InstanceID, h.seq.Add(1)), userID: uid, deviceID: did, sessionID: sid,
		ws: ws, hub: h, send: make(chan outMsg, h.cfg.SendBufferSize), refresh: make(chan struct{}, 1),
		closed: make(chan struct{}),
	}
}

// rejectAfterUpgrade upgrades briefly to deliver an error frame, then closes.
func (h *Hub) rejectAfterUpgrade(w http.ResponseWriter, r *http.Request, e error) {
	ws, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	h.writeAndClose(ws, e)
}

func (h *Hub) writeAndClose(ws *websocket.Conn, e error) {
	ee := errno.FromError(e)
	_ = ws.SetWriteDeadline(h.now().Add(h.cfg.WriteTimeout))
	_ = ws.WriteMessage(websocket.TextMessage, wsproto.ErrorFrame("", ee.Code, ee.Msg))
	_ = ws.Close()
}

func (h *Hub) registerAndStart(c *Conn) bool {
	h.connMu.Lock()
	if h.closing || h.draining.Load() {
		h.connMu.Unlock()
		return false
	}
	old, ok := h.reg.add(c, h.cfg.MaxConnsPerUser)
	if !ok {
		h.connMu.Unlock()
		h.writeAndClose(c.ws, errno.New(errno.RateLimited, "连接数超限"))
		return false
	}
	h.wg.Add(4)
	h.connMu.Unlock()
	if old != nil {
		old.close()
	}
	observability.Default().Set("fim_ws_connections", nil, float64(h.ConnCount()))
	h.registerConn(c)
	go h.runPump(c, "write", c.writePump)
	go h.runPump(c, "refresh", c.refreshPump)
	go h.runPump(c, "session", c.sessionCheckLoop)
	go func() {
		defer h.wg.Done()
		defer func() {
			if r := recover(); r != nil {
				h.logger.Error("ws read pump panic recovered",
					slog.Any("panic", r), slog.String("stack", string(debug.Stack())))
			}
			c.close()
			h.cleanupConn(c)
		}()
		c.readPump()
	}()
	return true
}

// runPump executes one connection pump goroutine with panic recovery and
// WaitGroup tracking so Shutdown waits for every pump to exit.
func (h *Hub) runPump(c *Conn, label string, fn func()) {
	defer h.wg.Done()
	defer func() {
		if r := recover(); r != nil {
			h.logger.Error("ws pump panic recovered", slog.String("pump", label),
				slog.Any("panic", r), slog.String("stack", string(debug.Stack())))
			c.close()
		}
	}()
	fn()
}

// registerConn writes im:conn:* fail-open (FB-04): failures only warn.
func (h *Hub) registerConn(c *Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), h.cfg.WriteTimeout)
	defer cancel()
	rec := redisx.ConnRecord{GatewayID: h.cfg.InstanceID, ConnID: c.id, ConnectedAt: h.now()}
	if err := redisx.UpsertConn(ctx, h.rdb, c.userID, c.deviceID, rec, h.cfg.ConnTTL); err != nil {
		h.logger.Warn("ws conn registry write failed (fail-open)", slog.Any("error", err))
	}
}

func (h *Hub) refreshConn(c *Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), h.cfg.WriteTimeout)
	defer cancel()
	if err := redisx.RefreshConnTTL(ctx, h.rdb, c.userID, c.deviceID, h.cfg.ConnTTL); err != nil {
		h.logger.Debug("ws conn registry refresh failed", slog.Any("error", err))
	}
	if h.onActivity != nil {
		safe.Call(h.logger, "presence onActivity", func() { h.onActivity(c.userID) })
	}
}

func (h *Hub) cleanupConn(c *Conn) {
	h.reg.remove(c)
	observability.Default().Set("fim_ws_connections", nil, float64(h.ConnCount()))
	ctx, cancel := context.WithTimeout(context.Background(), h.cfg.WriteTimeout)
	defer cancel()
	if _, err := redisx.RemoveConnIfMatch(ctx, h.rdb, c.userID, c.deviceID, h.cfg.InstanceID, c.id); err != nil {
		h.logger.Warn("ws conn registry cleanup failed", slog.Any("error", err))
	}
	if h.onClose != nil {
		go safe.Call(h.logger, "presence onClose", func() { h.onClose(c.userID, c.deviceID) })
	}
}

// LocalDeliver pushes a pre-encoded frame to a local device connection.
func (h *Hub) LocalDeliver(userID int64, deviceID string, frame []byte) error {
	c := h.reg.get(userID, deviceID)
	if c == nil {
		return ErrNotLocal
	}
	if !c.trySend(frame) {
		return ErrSlowConsumer
	}
	return nil
}

// LocalDeliverChecked pushes a frame only when the local connection still
// matches connID (empty connID skips that check).
func (h *Hub) LocalDeliverChecked(userID int64, deviceID, connID string, frame []byte) error {
	c := h.reg.get(userID, deviceID)
	if c == nil || (connID != "" && c.id != connID) {
		return ErrNotLocal
	}
	if !c.trySend(frame) {
		return ErrSlowConsumer
	}
	return nil
}

// SetFrameHandler installs the business frame handler after Hub construction
// (breaks the Hub <-> App wiring cycle).
func (h *Hub) SetFrameHandler(f FrameHandler) { h.frames = f }

// UserCount returns the number of users with at least one local connection.
func (h *Hub) UserCount() int { return h.reg.userCount() }

// Kick sends a kick frame and closes the matching local connections (all
// devices of the user when deviceID is empty).
func (h *Hub) Kick(userID int64, deviceID, reason string) {
	conns := h.reg.userConns(userID)
	for _, c := range conns {
		if deviceID != "" && c.deviceID != deviceID {
			continue
		}
		target := c
		go safe.Call(h.logger, "ws kick", func() {
			frame := wsproto.MustEncode(wsproto.CmdKick, "", map[string]string{"reason": reason})
			target.sendSync(frame)
			target.close()
		})
	}
}

// OnlineDevices returns locally connected device ids of userID (sorted).
func (h *Hub) OnlineDevices(userID int64) []string { return h.reg.devices(userID) }

// ConnCount returns the number of local connections.
func (h *Hub) ConnCount() int { return h.reg.count() }

// Draining reports whether Shutdown has started.
func (h *Hub) Draining() bool { return h.draining.Load() }

// Shutdown rejects new handshakes, broadcasts server.reconnect, waits up to
// ws.shutdown_grace (or ctx cancellation) and then closes every connection.
func (h *Hub) Shutdown(ctx context.Context) {
	if !h.draining.CompareAndSwap(false, true) {
		return
	}
	h.connMu.Lock()
	h.closing = true
	conns := h.reg.all()
	h.connMu.Unlock()
	frame := wsproto.MustEncode(wsproto.CmdServerReconnect, "", map[string]string{"reason": "shutdown"})
	var notify sync.WaitGroup
	for _, c := range conns {
		notify.Add(1)
		go func(target *Conn) {
			defer notify.Done()
			target.sendSync(frame)
		}(c)
	}
	notify.Wait()
	timer := time.NewTimer(h.cfg.ShutdownGrace)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
	}
	for _, c := range h.reg.all() {
		c.close()
	}
	done := make(chan struct{})
	go func() {
		h.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
