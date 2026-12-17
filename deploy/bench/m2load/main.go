// Command m2load drives the deployed FIM stack over the public REST and
// WebSocket interfaces to collect M2 handshake, frame, and push latency data.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"fim/pkg/wsproto"
)

type apiEnvelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

type userSession struct {
	ID       int64  `json:"userId"`
	Token    string `json:"accessToken"`
	DeviceID string `json:"deviceId"`
}

type report struct {
	Users          int       `json:"users"`
	ConversationID int64     `json:"conversationId"`
	HandshakesMs   []float64 `json:"handshakesMs"`
	PingRttMs      []float64 `json:"pingRttMs"`
	AckRttMs       []float64 `json:"ackRttMs"`
	PushLatencyMs  []float64 `json:"pushLatencyMs"`
	PushReceived   int       `json:"pushReceived"`
	PushExpected   int       `json:"pushExpected"`
	Errors         []string  `json:"errors,omitempty"`
	Summary        summary   `json:"summary"`
}

type summary struct {
	HandshakeP50 float64 `json:"handshakeP50Ms"`
	HandshakeP95 float64 `json:"handshakeP95Ms"`
	PingP50      float64 `json:"pingP50Ms"`
	PingP95      float64 `json:"pingP95Ms"`
	AckP50       float64 `json:"ackP50Ms"`
	AckP95       float64 `json:"ackP95Ms"`
	PushP50      float64 `json:"pushP50Ms"`
	PushP95      float64 `json:"pushP95Ms"`
	PushP99      float64 `json:"pushP99Ms"`
}

type pushTracker struct {
	mu       sync.Mutex
	expected map[string]time.Time
	received map[string]time.Time
	latency  []float64
}

func newPushTracker() *pushTracker {
	return &pushTracker{expected: map[string]time.Time{}, received: map[string]time.Time{}}
}

func (p *pushTracker) expect(clientMsgID string, at time.Time) {
	p.mu.Lock()
	p.expected[clientMsgID] = at
	p.mu.Unlock()
}

func (p *pushTracker) onFrame(raw []byte, now func() time.Time) {
	var frame wsproto.Frame
	if json.Unmarshal(raw, &frame) != nil || frame.Cmd != wsproto.CmdMsgPush {
		return
	}
	var body struct {
		Message struct {
			ClientMsgID string `json:"clientMsgId"`
		} `json:"message"`
	}
	if json.Unmarshal(frame.Data, &body) != nil || body.Message.ClientMsgID == "" {
		return
	}
	id := body.Message.ClientMsgID
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, seen := p.received[id]; seen {
		return
	}
	p.received[id] = now()
	if sentAt, ok := p.expected[id]; ok {
		p.latency = append(p.latency, float64(now().Sub(sentAt).Microseconds())/1000.0)
	}
}

func (p *pushTracker) waitAll(timeout time.Duration) (int, int) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		p.mu.Lock()
		rece, exp := len(p.received), len(p.expected)
		p.mu.Unlock()
		if rece >= exp {
			return rece, exp
		}
		time.Sleep(20 * time.Millisecond)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.received), len(p.expected)
}

func main() {
	base := flag.String("base", "http://127.0.0.1:8888/api/v1", "gateway REST base")
	wsBase := flag.String("ws-base", "ws://127.0.0.1:8888", "gateway WS base")
	messages := flag.Int("messages", 40, "REST messages for push latency")
	pings := flag.Int("pings", 30, "WS ping frames")
	wsSends := flag.Int("ws-sends", 10, "WS msg.send frames")
	reportPath := flag.String("report", "", "optional JSON report path")
	flag.Parse()

	rep, err := run(*base, *wsBase, *messages, *pings, *wsSends)
	if err != nil {
		fmt.Fprintln(os.Stderr, "m2load failed:", err)
		os.Exit(1)
	}
	rep.Summary = summarize(rep)
	out, _ := json.MarshalIndent(rep, "", "  ")
	fmt.Println(string(out))
	if *reportPath != "" {
		_ = os.WriteFile(*reportPath, out, 0o644)
	}
	if rep.PushReceived < rep.PushExpected {
		os.Exit(1)
	}
}

func run(base, wsBase string, messages, pings, wsSends int) (*report, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	rep := &report{Users: 2, PushExpected: messages + wsSends}
	alice, bob, err := setupUsers(client, base)
	if err != nil {
		return nil, err
	}
	rep.Users = 2
	convID, err := createSingle(client, base, alice, bob.ID)
	if err != nil {
		return nil, err
	}
	rep.ConversationID = convID

	tracker := newPushTracker()
	bobConn, tracker, err := dialWithTracker(client, base, wsBase, bob, tracker, rep)
	if err != nil {
		return nil, err
	}
	defer bobConn.Close()
	aliceConn, _, err := dialWithTracker(client, base, wsBase, alice, tracker, rep)
	if err != nil {
		return nil, err
	}
	defer aliceConn.Close()
	go bobReader(bobConn, tracker)

	if err := measurePing(aliceConn, pings, rep); err != nil {
		return nil, err
	}
	if err := sendRESTBurst(client, base, alice, convID, messages, tracker, rep); err != nil {
		return nil, err
	}
	if err := sendWSFrames(aliceConn, convID, wsSends, tracker, rep); err != nil {
		return nil, err
	}
	received, expected := tracker.waitAll(15 * time.Second)
	rep.PushReceived, rep.PushExpected = received, expected
	tracker.mu.Lock()
	rep.PushLatencyMs = append(rep.PushLatencyMs, tracker.latency...)
	tracker.mu.Unlock()
	return rep, nil
}

func setupUsers(client *http.Client, base string) (userSession, userSession, error) {
	suffix := fmt.Sprintf("%x", time.Now().UnixNano()%1_000_000_000)
	password := "Passw0rd123"
	alice, err := registerAndLogin(client, base, "loada"+suffix, password)
	if err != nil {
		return userSession{}, userSession{}, err
	}
	bob, err := registerAndLogin(client, base, "loadb"+suffix, password)
	if err != nil {
		return userSession{}, userSession{}, err
	}
	return alice, bob, nil
}

func registerAndLogin(client *http.Client, base, account, password string) (userSession, error) {
	regBody := map[string]any{"account": account, "password": password, "nickname": account}
	var reg struct {
		UserID int64 `json:"userId"`
	}
	if err := callAPI(client, http.MethodPost, base+"/auth/register", nil, regBody, &reg); err != nil {
		return userSession{}, err
	}
	device := "m2-" + account
	loginBody := map[string]any{"account": account, "password": password, "deviceId": device, "deviceName": "m2load"}
	headers := map[string]string{"X-Device-Id": device}
	var login struct {
		AccessToken string `json:"accessToken"`
	}
	if err := callAPIWithHeaders(client, http.MethodPost, base+"/auth/login", headers, loginBody, &login); err != nil {
		return userSession{}, err
	}
	return userSession{ID: reg.UserID, Token: login.AccessToken, DeviceID: device}, nil
}

func createSingle(client *http.Client, base string, alice userSession, peerID int64) (int64, error) {
	var data struct {
		ConversationID int64 `json:"conversationId"`
	}
	headers := authHeaders(alice)
	if err := callAPIWithHeaders(client, http.MethodPost, base+"/conversations/single", headers, map[string]any{"peerUserId": peerID}, &data); err != nil {
		return 0, err
	}
	return data.ConversationID, nil
}

func dialWithTracker(client *http.Client, base, wsBase string, u userSession, tracker *pushTracker, rep *report) (*websocket.Conn, *pushTracker, error) {
	start := time.Now()
	var ticket struct {
		Ticket string `json:"ticket"`
	}
	if err := callAPIWithHeaders(client, http.MethodPost, base+"/auth/ws-ticket", authHeaders(u), nil, &ticket); err != nil {
		return nil, tracker, err
	}
	header := http.Header{}
	header.Set("Origin", "http://127.0.0.1:5173")
	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	conn, _, err := dialer.Dial(wsBase+"/ws?ticket="+ticket.Ticket, header)
	if err != nil {
		return nil, tracker, err
	}
	rep.HandshakesMs = append(rep.HandshakesMs, float64(time.Since(start).Microseconds())/1000.0)
	return conn, tracker, nil
}

func bobReader(conn *websocket.Conn, tracker *pushTracker) {
	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			return
		}
		tracker.onFrame(raw, time.Now)
	}
}

func measurePing(conn *websocket.Conn, count int, rep *report) error {
	for i := 0; i < count; i++ {
		reqID := fmt.Sprintf("ping-%d", i)
		frame := wsproto.Frame{Cmd: wsproto.CmdPing, ReqID: reqID, TS: time.Now().UnixMilli()}
		start := time.Now()
		if err := writeFrame(conn, frame); err != nil {
			return err
		}
		if err := waitFrame(conn, wsproto.CmdPong, reqID, 5*time.Second); err != nil {
			return err
		}
		rep.PingRttMs = append(rep.PingRttMs, float64(time.Since(start).Microseconds())/1000.0)
		time.Sleep(40 * time.Millisecond)
	}
	return nil
}

func sendRESTBurst(client *http.Client, base string, alice userSession, convID int64, count int, tracker *pushTracker, rep *report) error {
	url := fmt.Sprintf("%s/conversations/%d/messages", base, convID)
	headers := authHeaders(alice)
	for i := 0; i < count; i++ {
		clientMsgID := fmt.Sprintf("rest-%d-%d", time.Now().UnixNano(), i)
		body := map[string]any{
			"clientMsgId": clientMsgID, "msgType": 1,
			"content": map[string]any{"text": fmt.Sprintf("m2load rest %d", i)},
		}
		sentAt := time.Now()
		tracker.expect(clientMsgID, sentAt)
		if err := callAPIWithHeaders(client, http.MethodPost, url, headers, body, nil); err != nil {
			rep.Errors = append(rep.Errors, err.Error())
			return err
		}
	}
	return nil
}

func sendWSFrames(conn *websocket.Conn, convID int64, count int, tracker *pushTracker, rep *report) error {
	for i := 0; i < count; i++ {
		clientMsgID := fmt.Sprintf("ws-%d-%d", time.Now().UnixNano(), i)
		payload, _ := json.Marshal(map[string]any{
			"conversationId": convID, "clientMsgId": clientMsgID, "msgType": 1,
			"content": map[string]any{"text": fmt.Sprintf("m2load ws %d", i)},
		})
		reqID := fmt.Sprintf("send-%d", i)
		frame := wsproto.Frame{Cmd: wsproto.CmdMsgSend, ReqID: reqID, TS: time.Now().UnixMilli(), Data: payload}
		sentAt := time.Now()
		tracker.expect(clientMsgID, sentAt)
		if err := writeFrame(conn, frame); err != nil {
			return err
		}
		if err := waitFrame(conn, wsproto.CmdMsgAck, reqID, 5*time.Second); err != nil {
			return err
		}
		rep.AckRttMs = append(rep.AckRttMs, float64(time.Since(sentAt).Microseconds())/1000.0)
		time.Sleep(60 * time.Millisecond)
	}
	return nil
}

func writeFrame(conn *websocket.Conn, frame wsproto.Frame) error {
	raw, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	return conn.WriteMessage(websocket.TextMessage, raw)
}

func waitFrame(conn *websocket.Conn, cmd, reqID string, timeout time.Duration) error {
	_ = conn.SetReadDeadline(time.Now().Add(timeout))
	defer func() { _ = conn.SetReadDeadline(time.Time{}) }()
	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		var frame wsproto.Frame
		if json.Unmarshal(raw, &frame) != nil {
			continue
		}
		if frame.Cmd == cmd && frame.ReqID == reqID {
			return nil
		}
	}
}

func authHeaders(u userSession) map[string]string {
	return map[string]string{"Authorization": "Bearer " + u.Token, "X-Device-Id": u.DeviceID}
}

func callAPI(client *http.Client, method, url string, headers map[string]string, body any, out any) error {
	return callAPIWithHeaders(client, method, url, headers, body, out)
}

func callAPIWithHeaders(client *http.Client, method, url string, headers map[string]string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, url, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	var env apiEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("decode %s %s: %w (%s)", method, url, err, string(raw))
	}
	if env.Code != 0 {
		return fmt.Errorf("%s %s: code=%d message=%s", method, url, env.Code, env.Message)
	}
	if out != nil && len(env.Data) > 0 && string(env.Data) != "null" {
		if err := json.Unmarshal(env.Data, out); err != nil {
			return fmt.Errorf("decode data %s: %w", url, err)
		}
	}
	return nil
}

func summarize(rep *report) summary {
	return summary{
		HandshakeP50: percentile(rep.HandshakesMs, 50),
		HandshakeP95: percentile(rep.HandshakesMs, 95),
		PingP50:      percentile(rep.PingRttMs, 50),
		PingP95:      percentile(rep.PingRttMs, 95),
		AckP50:       percentile(rep.AckRttMs, 50),
		AckP95:       percentile(rep.AckRttMs, 95),
		PushP50:      percentile(rep.PushLatencyMs, 50),
		PushP95:      percentile(rep.PushLatencyMs, 95),
		PushP99:      percentile(rep.PushLatencyMs, 99),
	}
}

func percentile(values []float64, pct int) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	idx := (pct*len(sorted)+99)/100 - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}
