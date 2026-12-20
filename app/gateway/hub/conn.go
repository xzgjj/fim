package hub

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"fim/pkg/errno"
	"fim/pkg/ratelimit"
	"fim/pkg/redisx"
	"fim/pkg/safe"
	"fim/pkg/wsproto"
)

// outMsg is one queued outbound frame; done (optional) is closed after write.
type outMsg struct {
	data []byte
	done chan struct{}
}

// Conn is one WebSocket connection: readPump and writePump are its only loops
// touching the socket (writePump is the single writer, R-02).
type Conn struct {
	id        string
	userID    int64
	deviceID  string
	sessionID int64
	ws        *websocket.Conn
	hub       *Hub
	send      chan outMsg
	refresh   chan struct{}
	closed    chan struct{}
	closeOnce sync.Once
}

// close tears down the socket once; pumps observe closed and exit.
func (c *Conn) close() {
	c.closeOnce.Do(func() {
		close(c.closed)
		_ = c.ws.Close()
	})
}

// trySend is the non-blocking delivery entry (R-03): a full queue closes the
// slow connection instead of blocking the caller.
func (c *Conn) trySend(data []byte) bool {
	select {
	case <-c.closed:
		return false
	default:
	}
	select {
	case c.send <- outMsg{data: data}:
		return true
	case <-c.closed:
		return false
	default:
		c.hub.logger.Warn("ws send buffer full, closing slow connection",
			slog.Int64("userId", c.userID), slog.String("deviceId", c.deviceID))
		c.close()
		return false
	}
}

// sendSync enqueues a frame and waits until writePump has written it (bounded
// by ws.write_timeout). It is used for final frames before closing.
func (c *Conn) sendSync(data []byte) bool {
	select {
	case <-c.closed:
		return false
	default:
	}
	done := make(chan struct{})
	timer := time.NewTimer(c.hub.cfg.WriteTimeout)
	defer timer.Stop()
	select {
	case c.send <- outMsg{data: data, done: done}:
	case <-c.closed:
		return false
	case <-timer.C:
		c.close()
		return false
	}
	select {
	case <-done:
		return true
	case <-c.closed:
		return false
	case <-timer.C:
		return false
	}
}

func (c *Conn) writePump() {
	heartbeat := time.NewTicker(c.hub.cfg.HeartbeatInterval)
	defer heartbeat.Stop()
	for {
		select {
		case <-c.closed:
			return
		case msg := <-c.send:
			if !c.writeFrame(msg.data) {
				c.close()
				return
			}
			if msg.done != nil {
				close(msg.done)
			}
		case <-heartbeat.C:
			ping := wsproto.MustEncode(wsproto.CmdPing, "", map[string]int64{"ts": c.hub.now().UnixMilli()})
			if !c.trySend(ping) {
				return
			}
			// TTL refresh runs on the connection's refresh worker, never in
			// the socket write pump (GWRT-007); notifications are coalesced.
			select {
			case c.refresh <- struct{}{}:
			default:
			}
		}
	}
}

// refreshPump serializes registry TTL refresh and presence activity for one
// connection off the write path, coalescing bursts via a 1-slot channel.
func (c *Conn) refreshPump() {
	for {
		select {
		case <-c.closed:
			return
		case <-c.refresh:
			c.hub.refreshConn(c)
		}
	}
}

func (c *Conn) writeFrame(data []byte) bool {
	_ = c.ws.SetWriteDeadline(c.hub.now().Add(c.hub.cfg.WriteTimeout))
	if err := c.ws.WriteMessage(websocket.TextMessage, data); err != nil {
		c.hub.logger.Debug("ws write failed", slog.Any("error", err))
		return false
	}
	return true
}

func (c *Conn) readPump() {
	c.ws.SetReadLimit(int64(c.hub.cfg.MaxFrameBytes))
	bucket := ratelimit.NewBucket(c.hub.cfg.InboundRateLimit, c.hub.cfg.InboundBurst)
	overLimit := 0
	for {
		_ = c.ws.SetReadDeadline(c.hub.now().Add(c.hub.cfg.PongTimeout))
		_, raw, err := c.ws.ReadMessage()
		if err != nil {
			return
		}
		if !bucket.Allow() {
			overLimit++
			errFrame := wsproto.ErrorFrame("", errno.RateLimited, "发送过快")
			if overLimit > c.hub.cfg.InboundBurst {
				c.hub.logger.Warn("ws inbound rate exceeded repeatedly, disconnecting",
					slog.Int64("userId", c.userID), slog.String("deviceId", c.deviceID))
				c.sendSync(errFrame)
				return
			}
			c.trySend(errFrame)
			continue
		}
		overLimit = 0
		f, err := wsproto.Decode(raw, c.hub.cfg.MaxFrameBytes)
		if err != nil {
			e := errno.FromError(err)
			c.trySend(wsproto.ErrorFrame("", e.Code, e.Msg))
			continue
		}
		c.dispatch(f)
	}
}

func (c *Conn) dispatch(f *wsproto.Frame) {
	switch f.Cmd {
	case wsproto.CmdPing:
		c.trySend(c.pongFrame(f))
	case wsproto.CmdPong:
		// Inbound frame already refreshed the read deadline.
	default:
		if c.hub.frames != nil {
			c.hub.dispatchFrame(c, f)
			return
		}
		msg := "能力未开放"
		if !wsproto.IsKnownCmd(f.Cmd) {
			msg = "未知命令"
		}
		c.trySend(wsproto.ErrorFrame(f.ReqID, errno.InvalidParam, msg))
	}
}

// dispatchFrame delegates a business frame to the configured handler with a
// bounded RPC timeout so a stuck downstream never blocks the read pump forever.
func (h *Hub) dispatchFrame(c *Conn, f *wsproto.Frame) {
	ctx, cancel := context.WithTimeout(context.Background(), h.cfg.WriteTimeout)
	defer cancel()
	var frames [][]byte
	err := safe.Capture(h.logger, "ws frame dispatch", func() error {
		frames = h.frames.HandleFrame(ctx, c.userID, c.deviceID, f)
		return nil
	})
	if err != nil {
		c.trySend(wsproto.ErrorFrame(f.ReqID, errno.InternalError, ""))
		return
	}
	for _, raw := range frames {
		if !c.trySend(raw) {
			return
		}
	}
}

// pongFrame echoes the ping timestamp in both the frame ts and data.ts.
func (c *Conn) pongFrame(f *wsproto.Frame) []byte {
	ts := pingTimestamp(f)
	if ts == 0 {
		ts = c.hub.now().UnixMilli()
	}
	data, _ := json.Marshal(map[string]int64{"ts": ts})
	raw, _ := json.Marshal(wsproto.Frame{Cmd: wsproto.CmdPong, ReqID: f.ReqID, TS: ts, Data: data})
	return raw
}

func pingTimestamp(f *wsproto.Frame) int64 {
	if len(f.Data) > 0 {
		var d struct {
			Ts int64 `json:"ts"`
		}
		if json.Unmarshal(f.Data, &d) == nil && d.Ts != 0 {
			return d.Ts
		}
	}
	return f.TS
}

// sessionCheckLoop periodically verifies im:session:{sid}. Only an explicit
// missing key closes the connection (R-06); Redis errors keep it alive.
func (c *Conn) sessionCheckLoop() {
	ticker := time.NewTicker(c.hub.cfg.SessionCheckInterval)
	defer ticker.Stop()
	for {
		select {
		case <-c.closed:
			return
		case <-ticker.C:
			if !c.sessionGone() {
				continue
			}
			frame := wsproto.MustEncode(wsproto.CmdAuthExpired, "", map[string]string{"reason": "session_expired"})
			c.sendSync(frame)
			c.close()
			return
		}
	}
}

func (c *Conn) sessionGone() bool {
	ctx, cancel := context.WithTimeout(context.Background(), c.hub.cfg.WriteTimeout)
	defer cancel()
	exists, err := redisx.Exists(ctx, c.hub.rdb, redisx.SessionKey(c.sessionID))
	if err != nil {
		c.hub.logger.Warn("ws session check failed, keeping connection",
			slog.Any("error", err), slog.Int64("sessionId", c.sessionID))
		return false
	}
	return !exists
}
