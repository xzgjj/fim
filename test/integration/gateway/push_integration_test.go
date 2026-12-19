//go:build integration

package gateway_integration_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc"

	convpb "fim/app/conversation/rpc/pb"
	"fim/app/gateway/config"
	"fim/app/gateway/hub"
	"fim/app/gateway/push"
	"fim/app/gateway/rpcapi"
	"fim/app/gateway/server"
	"fim/pkg/imdto"
	"fim/pkg/ratelimit"
	"fim/pkg/redisx"
	"fim/pkg/rpcboot"
	"fim/pkg/wsproto"
	"fim/test/helpers/fakes"
)

type intConvClient struct {
	sendResp *convpb.SendMessageResp
	sendErr  error
	lastSend *convpb.SendMessageReq
}

func (c *intConvClient) SendMessage(_ context.Context, req *convpb.SendMessageReq) (*convpb.SendMessageResp, error) {
	c.lastSend = req
	if c.sendErr != nil {
		return nil, c.sendErr
	}
	return c.sendResp, nil
}
func (c *intConvClient) RecallMessage(context.Context, *convpb.RecallMessageReq) (*convpb.RecallMessageResp, error) {
	return &convpb.RecallMessageResp{}, nil
}
func (c *intConvClient) EditMessage(context.Context, *convpb.EditMessageReq) (*convpb.EditMessageResp, error) {
	return &convpb.EditMessageResp{}, nil
}
func (c *intConvClient) MarkRead(context.Context, *convpb.MarkReadReq) (*convpb.MarkReadResp, error) {
	return &convpb.MarkReadResp{}, nil
}
func (c *intConvClient) SyncMessages(context.Context, *convpb.SyncMessagesReq) (*convpb.SyncMessagesResp, error) {
	return &convpb.SyncMessagesResp{}, nil
}
func (c *intConvClient) ListMessages(context.Context, *convpb.ListMessagesReq) (*convpb.ListMessagesResp, error) {
	return &convpb.ListMessagesResp{}, nil
}
func (c *intConvClient) ListConversations(context.Context, *convpb.ListConversationsReq) (*convpb.ListConversationsResp, error) {
	return &convpb.ListConversationsResp{}, nil
}
func (c *intConvClient) CreateSingleConversation(context.Context, *convpb.CreateSingleConversationReq) (*convpb.CreateSingleConversationResp, error) {
	return &convpb.CreateSingleConversationResp{}, nil
}
func (c *intConvClient) PinConversation(context.Context, *convpb.PinConversationReq) (*convpb.PinConversationResp, error) {
	return &convpb.PinConversationResp{}, nil
}
func (c *intConvClient) DeleteConversation(context.Context, *convpb.DeleteConversationReq) (*convpb.DeleteConversationResp, error) {
	return &convpb.DeleteConversationResp{}, nil
}
func (c *intConvClient) GetMessage(context.Context, *convpb.GetMessageReq) (*convpb.GetMessageResp, error) {
	return &convpb.GetMessageResp{}, nil
}
func (c *intConvClient) AppendCallRecord(_ context.Context, req *convpb.AppendCallRecordReq) (*convpb.AppendCallRecordResp, error) {
	return &convpb.AppendCallRecordResp{MessageID: 1, Seq: 1, ConversationID: 5}, nil
}
func (c *intConvClient) ListChatFiles(context.Context, *convpb.ListChatFilesReq) (*convpb.ListChatFilesResp, error) {
	return &convpb.ListChatFilesResp{}, nil
}
func (c *intConvClient) AddFavorite(context.Context, *convpb.AddFavoriteReq) (*convpb.AddFavoriteResp, error) {
	return &convpb.AddFavoriteResp{}, nil
}
func (c *intConvClient) ListFavorites(context.Context, *convpb.ListFavoritesReq) (*convpb.ListFavoritesResp, error) {
	return &convpb.ListFavoritesResp{}, nil
}
func (c *intConvClient) DeleteFavorite(context.Context, *convpb.DeleteFavoriteReq) (*convpb.DeleteFavoriteResp, error) {
	return &convpb.DeleteFavoriteResp{}, nil
}

type intProducer struct {
	mu   sync.Mutex
	msgs []push.Message
	ch   chan push.Message
}

func (p *intProducer) Publish(_ context.Context, topic, key string, value []byte) error {
	m := push.Message{Topic: topic, Key: key, Value: value}
	p.mu.Lock()
	p.msgs = append(p.msgs, m)
	p.mu.Unlock()
	if p.ch != nil {
		select {
		case p.ch <- m:
		default:
		}
	}
	return nil
}
func (p *intProducer) Close() error { return nil }
func (p *intProducer) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.msgs)
}

type intFriends map[int64][]int64

func (f intFriends) ListFriendIDs(_ context.Context, uid int64) ([]int64, error) { return f[uid], nil }

type intGateway struct {
	hub    *hub.Hub
	server *httptest.Server
	mr     *miniredis.Miniredis
	cfg    config.Config
}

func newIntGateway(t *testing.T, mr *miniredis.Miniredis, rdb *redis.Client, instanceID string, conv server.ConversationClient, presence *push.Presence) *intGateway {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := integrationCfg()
	cfg.WS.InstanceID = instanceID
	limiter := ratelimit.New(rdb, map[string]ratelimit.Rule{"ws-handshake": cfg.RateLimit.WSHandshake}, logger, nil)
	hopts := hub.Options{
		Config: cfg.WS, Redis: rdb, Limiter: limiter, Logger: logger,
		AllowedOrigins: cfg.HTTP.AllowOrigins,
	}
	if presence != nil {
		hopts.OnOpen = presence.OnOpen
		hopts.OnActivity = presence.OnActivity
		hopts.OnClose = presence.OnClose
	}
	h, err := hub.New(hopts)
	if err != nil {
		t.Fatalf("hub.New: %v", err)
	}
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatalf("rsa: %v", err)
	}
	app, err := server.New(server.Options{
		Config: cfg, Redis: rdb,
		Auth: &fakes.GatewayAuth{}, Users: &fakes.GatewayUsers{}, Conv: conv,
		PublicKey: &key.PublicKey, Logger: logger, Limiter: limiter, WSHandler: h,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	h.SetFrameHandler(app)
	srv := httptest.NewServer(app.Handler())
	t.Cleanup(func() {
		h.Shutdown(context.Background())
		srv.Close()
	})
	return &intGateway{hub: h, server: srv, mr: mr, cfg: cfg}
}

func (g *intGateway) connect(t *testing.T, ticket string, uid int64, device string, sid int64) *websocket.Conn {
	t.Helper()
	_ = g.mr.Set(redisx.WSTicketKey(ticket), ticketValue(uid, device, sid))
	_ = g.mr.Set(redisx.SessionKey(sid), "1")
	url := "ws" + strings.TrimPrefix(g.server.URL, "http") + "/ws?ticket=" + ticket
	c, resp, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial %s: %v (resp=%v)", ticket, err, resp)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func expectFrame(t *testing.T, c *websocket.Conn, cmd string, timeout time.Duration) *wsproto.Frame {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		f, err := readFrame(t, c, time.Until(deadline))
		if err != nil {
			t.Fatalf("waiting for %s: %v", cmd, err)
		}
		if f.Cmd == cmd {
			return f
		}
	}
	t.Fatalf("timed out waiting for frame %s", cmd)
	return nil
}

type intBroker struct{}

func (b *intBroker) Fetch(ctx context.Context) (push.Message, error) {
	return push.Message{}, context.Canceled
}
func (b *intBroker) Commit(context.Context, push.Message) error { return nil }
func (b *intBroker) Close() error                               { return nil }

func waitConnRegistered(t *testing.T, rdb *redis.Client, uid int64, device string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		ok, err := rdb.Exists(context.Background(), redisx.ConnKey(uid, device)).Result()
		if err == nil && ok == 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("conn %d/%s not registered", uid, device)
}

func intMust(t *testing.T, ok bool, format string, args ...any) {
	t.Helper()
	if !ok {
		t.Fatalf(format, args...)
	}
}

func intNoErr(t *testing.T, err error, what string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
}

func newTwoGateways(t *testing.T) (*redis.Client, *intGateway, *intGateway, *intConvClient) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	convA := &intConvClient{sendResp: &convpb.SendMessageResp{
		MessageID: 55, Seq: 3, ConversationID: 5, CreatedAt: 1700,
	}}
	gwA := newIntGateway(t, mr, rdb, "gw-a", convA, nil)
	gwB := newIntGateway(t, mr, rdb, "gw-b", &intConvClient{}, nil)
	return rdb, gwA, gwB, convA
}

func startPushPeer(t *testing.T, h *hub.Hub) *push.PeerSet {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	intNoErr(t, err, "listen")
	addr := lis.Addr().String()
	_ = lis.Close()
	pushSrv, err := rpcboot.NewServer(rpcboot.ServerConfig{
		Name: "gateway-b-push", ListenOn: addr, Timeout: 2000,
	}, func(gs *grpc.Server) { rpcapi.RegisterPushRPCServer(gs, &push.RemoteServer{Hub: h}) })
	intNoErr(t, err, "push rpc server")
	go pushSrv.Start()
	t.Cleanup(pushSrv.Stop)
	deadline := time.Now().Add(2 * time.Second)
	for {
		conn, dialErr := net.DialTimeout("tcp", addr, 50*time.Millisecond)
		if dialErr == nil {
			_ = conn.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("push rpc did not start on %s: %v", addr, dialErr)
		}
		time.Sleep(10 * time.Millisecond)
	}
	peers, err := push.NewPeerSet(map[string]string{"gw-b": addr}, time.Second)
	intNoErr(t, err, "peer set")
	t.Cleanup(peers.Close)
	return peers
}

func newIntLoop(t *testing.T, rdb *redis.Client, hub *hub.Hub, self string, peers *push.PeerSet, translator *push.Translator, prod *intProducer) *push.ConsumerLoop {
	t.Helper()
	router := &push.Router{
		SelfID: self, Redis: rdb, Hub: hub, Peers: peers, ScanCount: 10,
		Timeout: time.Second, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	loop, err := push.NewConsumerLoop(push.ConsumerOptions{
		Broker: &intBroker{}, Producer: prod, Translator: translator, Router: router,
		Redis: rdb, Retry: 1, RetryBackoff: time.Millisecond, Timeout: time.Second,
		DedupTTL: time.Minute, DLQTopic: push.TopicDLQ,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	intNoErr(t, err, "consumer")
	return loop
}

func messageEvent(t *testing.T, eventID string, members []int64, messageID, seq int64) push.Message {
	t.Helper()
	payload, err := json.Marshal(push.MessageCreatedPayload{
		ConversationID: 5, ConversationType: 1, MemberIDs: members,
		Conversation: imdto.ConversationSummary{ID: 5, LastSeq: seq, LastMessageID: messageID},
		Message:      imdto.MessageDTO{ID: messageID, ConversationID: 5, Seq: seq, SenderID: 1, Content: json.RawMessage(`{"text":"pushed"}`)},
	})
	intNoErr(t, err, "marshal payload")
	envRaw, err := json.Marshal(push.Envelope{EventID: eventID, EventType: "message.created", Payload: payload})
	intNoErr(t, err, "marshal envelope")
	return push.Message{Topic: push.TopicMessage, Key: "5", Value: envRaw}
}

func frameMap(t *testing.T, f *wsproto.Frame) map[string]any {
	t.Helper()
	var data map[string]any
	intNoErr(t, json.Unmarshal(f.Data, &data), "decode frame data")
	return data
}

func TestGatewayWSMsgSendAckAndCrossNodePush(t *testing.T) {
	rdb, gwA, gwB, convA := newTwoGateways(t)
	ctx := context.Background()

	clientA := gwA.connect(t, "t-a", 1, "d1", 101)
	raw, _ := wsproto.Encode(wsproto.CmdMsgSend, "req-1", map[string]any{
		"conversationId": 5, "clientMsgId": "c-1", "msgType": 1, "content": map[string]string{"text": "hi"},
	})
	intNoErr(t, clientA.WriteMessage(websocket.TextMessage, raw), "write msg.send")
	ack := expectFrame(t, clientA, wsproto.CmdMsgAck, 2*time.Second)
	intMust(t, ack.ReqID == "req-1", "ack reqId=%q", ack.ReqID)
	ackData := frameMap(t, ack)
	intMust(t, ackData["messageId"].(float64) == 55 && ackData["clientMsgId"] == "c-1", "ack data: %v", ackData)
	intMust(t, ackData["seq"].(float64) == 3, "ack data: %v", ackData)
	intMust(t, convA.lastSend.SenderID == 1 && convA.lastSend.DeviceID == "d1", "send req: %+v", convA.lastSend)

	clientB := gwB.connect(t, "t-b", 2, "d2", 102)
	waitConnRegistered(t, rdb, 2, "d2")
	peers := startPushPeer(t, gwB.hub)
	prod := &intProducer{}
	loop := newIntLoop(t, rdb, gwA.hub, "gw-a", peers, &push.Translator{}, prod)
	msg := messageEvent(t, "evt-1", []int64{2}, 88, 3)
	intNoErr(t, loop.Handle(ctx, msg), "handle message.created")
	pushData := frameMap(t, expectFrame(t, clientB, wsproto.CmdMsgPush, 2*time.Second))
	intMust(t, pushData["message"].(map[string]any)["id"].(float64) == 88, "msg.push data: %v", pushData)
	expectFrame(t, clientB, wsproto.CmdConvUpdate, 2*time.Second)

	// Duplicate eventId must not be pushed again.
	intNoErr(t, loop.Handle(ctx, msg), "duplicate handle")
	if f, err := readFrame(t, clientB, 150*time.Millisecond); err == nil {
		t.Fatalf("duplicate event delivered frame: %+v", f)
	}
	// Offline target: no error, offset committable.
	offline := messageEvent(t, "evt-offline", []int64{999}, 89, 4)
	intNoErr(t, loop.Handle(ctx, offline), "offline handle")
	// Poison event retries then lands in DLQ.
	intNoErr(t, loop.Handle(ctx, push.Message{Topic: push.TopicMessage, Key: "bad", Value: []byte(`{`)}), "poison handle")
	intMust(t, prod.count() == 1 && prod.msgs[0].Topic == push.TopicDLQ, "expected DLQ publish, got %+v", prod.msgs)
}

func TestPresenceOpenPublishesAndNotifiesFriend(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()
	prod := &intProducer{ch: make(chan push.Message, 4)}
	presence, err := push.NewPresence(push.PresenceOptions{
		Redis: rdb, Producer: prod, SelfID: "gw-b", Debounce: 20 * time.Millisecond,
		TTL: time.Minute, ScanCount: 10, Timeout: time.Second,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	intNoErr(t, err, "presence")
	defer presence.Stop()
	gwB := newIntGateway(t, mr, rdb, "gw-b", &intConvClient{}, presence)
	friendConn := gwB.connect(t, "t-friend", 99, "d99", 201)
	waitConnRegistered(t, rdb, 99, "d99")
	targetConn := gwB.connect(t, "t-target", 42, "d42", 202)
	waitConnRegistered(t, rdb, 42, "d42")
	stopPing := make(chan struct{})
	defer close(stopPing)
	var friendMu, targetMu sync.Mutex
	go sendPings(friendConn, &friendMu, 20*time.Millisecond, stopPing)
	go sendPings(targetConn, &targetMu, 20*time.Millisecond, stopPing)

	evMsg := waitPresenceOnline(t, prod.ch, 42)
	intMust(t, evMsg.Topic == push.TopicPresence, "presence topic=%s", evMsg.Topic)
	loop := newIntLoop(t, rdb, gwB.hub, "gw-b", nil, &push.Translator{Friends: intFriends{42: {99}}}, prod)
	ctx := context.Background()
	intNoErr(t, loop.Handle(ctx, evMsg), "handle presence")
	frame := expectFrame(t, friendConn, wsproto.CmdPresenceUpdate, 2*time.Second)
	data := frameMap(t, frame)
	intMust(t, data["userId"].(float64) == 42 && data["online"] == true, "presence.update data: %v", data)
	assertNoPresenceFrame(t, targetConn, 120*time.Millisecond)
}

func waitPresenceOnline(t *testing.T, ch <-chan push.Message, uid int64) push.Message {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case evMsg := <-ch:
			var env push.Envelope
			intNoErr(t, json.Unmarshal(evMsg.Value, &env), "presence envelope")
			intMust(t, env.EventType == "presence.online", "eventType=%s", env.EventType)
			var payload push.PresenceEventPayload
			intNoErr(t, json.Unmarshal(env.Payload, &payload), "presence payload")
			if payload.UserID == uid {
				return evMsg
			}
		case <-deadline:
			t.Fatal("timed out waiting for presence.online event")
		}
	}
}

func assertNoPresenceFrame(t *testing.T, c *websocket.Conn, dur time.Duration) {
	t.Helper()
	checkUntil := time.Now().Add(dur)
	for time.Now().Before(checkUntil) {
		f, err := readFrame(t, c, time.Until(checkUntil))
		if err != nil {
			return
		}
		if f.Cmd == wsproto.CmdPresenceUpdate {
			t.Fatalf("target should not receive presence frame: %+v", f)
		}
	}
}

func TestPresenceMultiInstanceSharedRedis(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	prod := &intProducer{ch: make(chan push.Message, 16)}
	newPresence := func(selfID string) *push.Presence {
		p, err := push.NewPresence(push.PresenceOptions{
			Redis: rdb, Producer: prod, SelfID: selfID, Debounce: 20 * time.Millisecond,
			TTL: time.Minute, ScanCount: 10, Timeout: time.Second, Logger: logger,
		})
		intNoErr(t, err, "presence "+selfID)
		t.Cleanup(p.Stop)
		return p
	}
	presenceA := newPresence("gw-a")
	presenceB := newPresence("gw-b")
	gwA := newIntGateway(t, mr, rdb, "gw-a", &intConvClient{}, presenceA)
	gwB := newIntGateway(t, mr, rdb, "gw-b", &intConvClient{}, presenceB)
	connA := gwA.connect(t, "multi-t-a", 42, "d42a", 301)
	connB := gwB.connect(t, "multi-t-b", 42, "d42b", 302)
	waitConnRegistered(t, rdb, 42, "d42a")
	waitConnRegistered(t, rdb, 42, "d42b")

	waitPresenceEvent(t, prod.ch, "presence.online", 42, 2)
	st, err := presenceA.Query(context.Background(), 42, 42, nil)
	intNoErr(t, err, "presence query both online")
	intMust(t, st.Online, "expected online across two gateway instances: %+v", st)

	// Closing the device on gw-a must keep the user online because gw-b still
	// holds d42b in shared Redis.
	_ = connA.Close()
	waitConnRemoved(t, rdb, 42, "d42a")
	time.Sleep(120 * time.Millisecond)
	st, err = presenceB.Query(context.Background(), 42, 42, nil)
	intNoErr(t, err, "presence query after one instance closes")
	intMust(t, st.Online, "user went offline while another instance still connected: %+v", st)

	_ = connB.Close()
	waitConnRemoved(t, rdb, 42, "d42b")
	waitPresenceEvent(t, prod.ch, "presence.offline", 42, 0)
	st, err = presenceA.Query(context.Background(), 42, 42, nil)
	intNoErr(t, err, "presence query offline")
	intMust(t, !st.Online, "expected offline after last instance closes: %+v", st)
}

func waitPresenceEvent(t *testing.T, ch <-chan push.Message, eventType string, uid int64, minDevices int) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev := <-ch:
			if isPresenceEvent(ev, eventType, uid, minDevices) {
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for multi-instance %s", eventType)
		}
	}
}

func isPresenceEvent(ev push.Message, eventType string, uid int64, minDevices int) bool {
	var env push.Envelope
	var payload push.PresenceEventPayload
	if json.Unmarshal(ev.Value, &env) != nil || json.Unmarshal(env.Payload, &payload) != nil {
		return false
	}
	return env.EventType == eventType && payload.UserID == uid && len(payload.Devices) >= minDevices
}

func waitConnRemoved(t *testing.T, rdb *redis.Client, uid int64, device string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		ok, err := rdb.Exists(context.Background(), redisx.ConnKey(uid, device)).Result()
		if err == nil && ok == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("conn %d/%s still registered", uid, device)
}
