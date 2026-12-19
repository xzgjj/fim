package gateway_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"fim/app/gateway/push"
	"fim/app/gateway/rpcapi"
	"fim/pkg/imdto"
	"fim/pkg/redisx"
	"fim/pkg/wsproto"
)

type fakePushProducer struct {
	mu   sync.Mutex
	msgs []push.Message
	err  error
	ch   chan push.Message
}

func (p *fakePushProducer) Publish(_ context.Context, topic, key string, value []byte) error {
	p.mu.Lock()
	if p.err != nil {
		err := p.err
		p.mu.Unlock()
		return err
	}
	p.msgs = append(p.msgs, push.Message{Topic: topic, Key: key, Value: value})
	msg := p.msgs[len(p.msgs)-1]
	p.mu.Unlock()
	if p.ch != nil {
		select {
		case p.ch <- msg:
		default:
		}
	}
	return nil
}

func (p *fakePushProducer) setErr(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.err = err
}

func (p *fakePushProducer) Close() error { return nil }

func (p *fakePushProducer) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.msgs)
}

func (p *fakePushProducer) last(t *testing.T) push.Envelope {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.msgs) == 0 {
		t.Fatal("no producer messages")
	}
	var env push.Envelope
	if err := json.Unmarshal(p.msgs[len(p.msgs)-1].Value, &env); err != nil {
		t.Fatalf("decode envelope: %v", err)
	}
	return env
}

type fakeFriendResolver struct {
	ids map[int64][]int64
	err error
}

func (f fakeFriendResolver) ListFriendIDs(_ context.Context, uid int64) ([]int64, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.ids[uid], nil
}

func mustEnvelope(t *testing.T, eventID, eventType string, payload any) push.Envelope {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	return push.Envelope{EventID: eventID, EventType: eventType, Payload: raw}
}

func mustTrue(t *testing.T, ok bool, format string, args ...any) {
	t.Helper()
	if !ok {
		t.Fatalf(format, args...)
	}
}

func mustNoErr(t *testing.T, err error, what string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
}

func expectPushCmd(t *testing.T, raw []byte, wantCmd string) wsproto.Frame {
	t.Helper()
	f, _ := frameCmd(t, raw)
	if f.Cmd != wantCmd {
		t.Fatalf("cmd=%s want=%s", f.Cmd, wantCmd)
	}
	return f
}

func frameCmd(t *testing.T, raw []byte) (wsproto.Frame, map[string]any) {
	t.Helper()
	f, err := wsproto.Decode(raw, 1<<20)
	if err != nil {
		t.Fatalf("decode frame: %v", err)
	}
	var data map[string]any
	if len(f.Data) > 0 {
		if err := json.Unmarshal(f.Data, &data); err != nil {
			t.Fatalf("decode frame data: %v", err)
		}
	}
	return *f, data
}

func TestTranslatorMessageCreatedFanout(t *testing.T) {
	tr := &push.Translator{}
	env := mustEnvelope(t, "e1", "message.created", push.MessageCreatedPayload{
		ConversationID: 9, ConversationType: 2, MemberIDs: []int64{1, 2, 0},
		Conversation: imdto.ConversationSummary{ID: 9, GroupID: 88, LastSeq: 5, LastMessageID: 77},
		Message:      imdto.MessageDTO{ID: 77, ConversationID: 9, SenderID: 1, Seq: 5, MsgType: 1, Content: json.RawMessage(`{"text":"hi"}`)},
	})
	actions, err := tr.Translate(context.Background(), push.TopicMessage, &env)
	if err != nil {
		t.Fatalf("translate: %v", err)
	}
	if len(actions) != 4 {
		t.Fatalf("want 2 members * 2 frames = 4 actions, got %d", len(actions))
	}
	for i := 0; i < len(actions); i += 2 {
		if actions[i].UserID != actions[i+1].UserID {
			t.Fatalf("actions not grouped per user: %+v", actions)
		}
		f1, d1 := frameCmd(t, actions[i].Frame)
		if f1.Cmd != wsproto.CmdMsgPush {
			t.Fatalf("want msg.push, got %s", f1.Cmd)
		}
		msg, _ := d1["message"].(map[string]any)
		if msg["id"].(float64) != 77 || msg["content"].(map[string]any)["text"] != "hi" {
			t.Fatalf("unexpected msg.push payload: %v", d1)
		}
		f2, d2 := frameCmd(t, actions[i+1].Frame)
		if f2.Cmd != wsproto.CmdConvUpdate || d2["conversation"] == nil {
			t.Fatalf("want conv.update, got %s %v", f2.Cmd, d2)
		}
		conv, _ := d2["conversation"].(map[string]any)
		if conv["groupId"].(float64) != 88 {
			t.Fatalf("conv.update lost groupId: %v", conv)
		}
	}
	// Unknown event type is ignored without error.
	env.EventType = "message.deleted"
	if got, err := tr.Translate(context.Background(), push.TopicMessage, &env); err != nil || len(got) != 0 {
		t.Fatalf("unexpected unknown message event result: %v %v", got, err)
	}
}

func TestTranslatorConversationFallbackMembers(t *testing.T) {
	ctx := context.Background()
	var calls []int64
	tr := &push.Translator{GroupMembers: func(_ context.Context, _, convID int64) ([]int64, error) {
		calls = append(calls, convID)
		return []int64{11, 12, 13}, nil
	}}
	recall := mustEnvelope(t, "e2", "message.recalled", push.RecallPayload{
		ConversationID: 5, MessageID: 8, OperatorID: 1, RecalledAt: 99, Seq: 8,
	})
	acts, err := tr.Translate(ctx, push.TopicConversation, &recall)
	mustNoErr(t, err, "recall fallback")
	mustTrue(t, len(acts) == 6, "recall fallback actions=%d", len(acts))
	read := mustEnvelope(t, "e3", "conv.read", push.ReadPayload{ConversationID: 5, UserID: 2, ReadSeq: 7})
	acts, err = tr.Translate(ctx, push.TopicConversation, &read)
	mustNoErr(t, err, "read fallback")
	mustTrue(t, len(acts) == 3 && len(calls) == 2, "read fallback actions=%d calls=%v", len(acts), calls)

	empty := &push.Translator{GroupMembers: func(context.Context, int64, int64) ([]int64, error) {
		return nil, nil
	}}
	acts, err = empty.Translate(ctx, push.TopicConversation, &read)
	mustNoErr(t, err, "read actor fallback")
	mustTrue(t, len(acts) == 1 && acts[0].UserID == 2, "read actor fallback=%+v", acts)
	boom := &push.Translator{GroupMembers: func(context.Context, int64, int64) ([]int64, error) {
		return nil, errors.New("members down")
	}}
	if _, err := boom.Translate(ctx, push.TopicConversation, &read); err == nil {
		t.Fatal("member resolver failure should propagate")
	}
}

func TestTranslatorConversationEvents(t *testing.T) {
	ctx := context.Background()
	tr := &push.Translator{}

	recall := mustEnvelope(t, "e2", "message.recalled", push.RecallPayload{
		ConversationID: 5, MemberIDs: []int64{1, 2}, MessageID: 8, OperatorID: 1, RecalledAt: 99, Seq: 8,
	})
	acts, err := tr.Translate(ctx, push.TopicConversation, &recall)
	mustNoErr(t, err, "recall")
	mustTrue(t, len(acts) == 4, "recall actions=%d", len(acts))
	expectPushCmd(t, acts[0].Frame, wsproto.CmdMsgRecall)
	expectPushCmd(t, acts[1].Frame, wsproto.CmdConvUpdate)

	editedDTO := imdto.MessageDTO{ID: 8, ConversationID: 5, Seq: 8, SenderID: 1, MsgType: 1, Content: []byte(`{"text":"new"}`), EditedAt: 1234}
	editLast := mustEnvelope(t, "e2e", "message.edited", push.EditPayload{
		ConversationID: 5, MemberIDs: []int64{1, 2}, MessageID: 8, OperatorID: 1, EditedAt: 1234,
		Conversation: imdto.ConversationSummary{ID: 5, LastSeq: 8, LastMessageID: 8, LastMessageAt: 1000}, Message: editedDTO,
	})
	acts, err = tr.Translate(ctx, push.TopicConversation, &editLast)
	mustNoErr(t, err, "edit last")
	mustTrue(t, len(acts) == 4, "edit last actions=%d", len(acts))
	fe, de := frameCmd(t, acts[0].Frame)
	mustTrue(t, fe.Cmd == wsproto.CmdMsgEdit && de["messageId"].(float64) == 8 && de["editedAt"].(float64) == 1234, "edit frame: %+v %v", fe, de)
	mustTrue(t, de["message"].(map[string]any)["editedAt"].(float64) == 1234, "edit message=%v", de["message"])
	expectPushCmd(t, acts[1].Frame, wsproto.CmdConvUpdate)

	editOlder := mustEnvelope(t, "e2o", "message.edited", push.EditPayload{
		ConversationID: 5, MemberIDs: []int64{1, 2}, MessageID: 8, OperatorID: 1, EditedAt: 1234,
		Conversation: imdto.ConversationSummary{ID: 5, LastSeq: 9, LastMessageID: 9, LastMessageAt: 2000}, Message: editedDTO,
	})
	acts, err = tr.Translate(ctx, push.TopicConversation, &editOlder)
	mustNoErr(t, err, "edit older")
	mustTrue(t, len(acts) == 2, "edit older actions=%d", len(acts))
	expectPushCmd(t, acts[0].Frame, wsproto.CmdMsgEdit)
	expectPushCmd(t, acts[1].Frame, wsproto.CmdMsgEdit)

	read := mustEnvelope(t, "e3", "conv.read", push.ReadPayload{ConversationID: 5, MemberIDs: []int64{1, 2}, UserID: 2, ReadSeq: 7})
	acts, err = tr.Translate(ctx, push.TopicConversation, &read)
	mustNoErr(t, err, "read")
	mustTrue(t, len(acts) == 2, "read actions=%d", len(acts))
	f, d := frameCmd(t, acts[0].Frame)
	mustTrue(t, f.Cmd == wsproto.CmdMsgRead, "read cmd=%s", f.Cmd)
	mustTrue(t, d["readSeq"].(float64) == 7, "read seq=%v", d["readSeq"])

	pin := mustEnvelope(t, "e4", "conv.pin", push.PinPayload{ConversationID: 5, UserID: 2, Pinned: true, PinnedAt: 123})
	acts, err = tr.Translate(ctx, push.TopicConversation, &pin)
	mustTrue(t, err == nil && len(acts) == 1 && acts[0].UserID == 2, "pin: %+v %v", acts, err)
	del := mustEnvelope(t, "e5", "conv.deleted", push.DeletedPayload{ConversationID: 5, UserID: 2})
	acts, err = tr.Translate(ctx, push.TopicConversation, &del)
	mustTrue(t, err == nil && len(acts) == 1 && acts[0].UserID == 2, "deleted: %+v %v", acts, err)
}

func TestTranslatorAuthEvents(t *testing.T) {
	ctx := context.Background()
	tr := &push.Translator{}
	ban := mustEnvelope(t, "e6", "user.banned", push.AuthPayload{UserID: 8})
	acts, err := tr.Translate(ctx, push.TopicAuth, &ban)
	mustTrue(t, err == nil && len(acts) == 1 && acts[0].UserID == 8 && acts[0].KickReason == "banned", "ban: %+v %v", acts, err)
	revoked := mustEnvelope(t, "e7", "session.revoked", push.AuthPayload{UserID: 8, DeviceID: "d1", Reason: "logout"})
	acts, err = tr.Translate(ctx, push.TopicAuth, &revoked)
	mustTrue(t, err == nil && len(acts) == 1 && acts[0].DeviceID == "d1" && acts[0].KickReason == "logout", "revoked: %+v %v", acts, err)
}

func TestTranslatorPresenceFanout(t *testing.T) {
	ctx := context.Background()
	tr := &push.Translator{Friends: fakeFriendResolver{ids: map[int64][]int64{3: {10, 11, 0}}}}
	presence := mustEnvelope(t, "e8", "presence.online", push.PresenceEventPayload{
		UserID: 3, Online: true, Devices: []push.PresenceDevice{{DeviceID: "d1", GatewayID: "gw-a"}}, TS: 456,
	})
	acts, err := tr.Translate(ctx, push.TopicPresence, &presence)
	mustTrue(t, err == nil && len(acts) == 2, "presence: %+v %v", acts, err)
	mustTrue(t, acts[0].UserID == 10 && acts[1].UserID == 11, "presence targets %+v", acts)
	f, d := frameCmd(t, acts[0].Frame)
	mustTrue(t, f.Cmd == wsproto.CmdPresenceUpdate, "presence cmd=%s", f.Cmd)
	mustTrue(t, d["online"] == true, "online=%v", d["online"])
	mustTrue(t, d["lastActiveAt"].(float64) == 456, "lastActiveAt=%v", d["lastActiveAt"])
}

func translateErr(t *testing.T, tr *push.Translator, topic, eventType string) error {
	t.Helper()
	bad := push.Envelope{EventID: "bad", EventType: eventType, Payload: json.RawMessage(`{`)}
	_, err := tr.Translate(context.Background(), topic, &bad)
	return err
}

func TestTranslatorMalformedPayloadsReturnError(t *testing.T) {
	tr := &push.Translator{}
	ctx := context.Background()
	cases := []struct{ topic, eventType string }{
		{push.TopicMessage, "message.created"},
		{push.TopicConversation, "message.recalled"},
		{push.TopicConversation, "message.edited"},
		{push.TopicConversation, "conv.read"},
		{push.TopicConversation, "conv.pin"},
		{push.TopicConversation, "conv.deleted"},
		{push.TopicAuth, "user.banned"},
		{push.TopicPresence, "presence.online"},
	}
	for _, c := range cases {
		mustTrue(t, translateErr(t, tr, c.topic, c.eventType) != nil, "want error for malformed %s", c.eventType)
	}
	missingUser := mustEnvelope(t, "x", "user.banned", push.AuthPayload{})
	_, err := tr.Translate(ctx, push.TopicAuth, &missingUser)
	mustTrue(t, err != nil, "want error for auth event without userId")
	friendErr := &push.Translator{Friends: fakeFriendResolver{err: errors.New("rpc down")}}
	ev := mustEnvelope(t, "p", "presence.online", push.PresenceEventPayload{UserID: 3, Online: true})
	_, err = friendErr.Translate(ctx, push.TopicPresence, &ev)
	mustTrue(t, err != nil, "want friend resolver error propagated")
	unknown := push.Envelope{EventID: "u", EventType: "other"}
	actions, err := tr.Translate(ctx, "unknown.topic", &unknown)
	mustTrue(t, err == nil && len(actions) == 0, "unknown topic: %v %v", actions, err)
}

type fakeLocalHub struct {
	mu        sync.Mutex
	delivered []string
	kicks     []string
	err       error
	conns     int
	users     int
}

func (h *fakeLocalHub) LocalDeliverChecked(userID int64, deviceID, connID string, frame []byte) error {
	if h.err != nil {
		return h.err
	}
	h.mu.Lock()
	h.delivered = append(h.delivered, deviceID+":"+connID)
	h.mu.Unlock()
	return nil
}

func (h *fakeLocalHub) Kick(userID int64, deviceID, reason string) {
	h.mu.Lock()
	h.kicks = append(h.kicks, deviceID+":"+reason)
	h.mu.Unlock()
}

func (h *fakeLocalHub) ConnCount() int { return h.conns }
func (h *fakeLocalHub) UserCount() int { return h.users }

type fakePeerClient struct {
	mu      sync.Mutex
	pushes  []*rpcapi.PushReq
	kicks   []*rpcapi.KickReq
	pushErr error
	kickErr error
}

func (p *fakePeerClient) Push(_ context.Context, gatewayID string, req *rpcapi.PushReq) error {
	if p.pushErr != nil {
		return p.pushErr
	}
	p.mu.Lock()
	p.pushes = append(p.pushes, req)
	p.mu.Unlock()
	return nil
}

func (p *fakePeerClient) Kick(_ context.Context, gatewayID string, req *rpcapi.KickReq) error {
	if p.kickErr != nil {
		return p.kickErr
	}
	p.mu.Lock()
	p.kicks = append(p.kicks, req)
	p.mu.Unlock()
	return nil
}

func TestRouterLocalRemoteAndErrorIsolation(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer func() { _ = rdb.Close() }()
	ctx := context.Background()
	if err := rdb.HSet(ctx, redisx.ConnKey(1, "d1"), "gatewayId", "gw-a", "connId", "c1").Err(); err != nil {
		t.Fatal(err)
	}
	if err := rdb.HSet(ctx, redisx.ConnKey(1, "d2"), "gatewayId", "gw-b", "connId", "c2").Err(); err != nil {
		t.Fatal(err)
	}
	hub := &fakeLocalHub{}
	peers := &fakePeerClient{}
	r := &push.Router{
		SelfID: "gw-a", Redis: rdb, Hub: hub, Peers: peers, ScanCount: 10,
		Timeout: time.Second, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	_ = r.Deliver(ctx, 1, "", []byte(`{"cmd":"msg.push"}`))
	if len(hub.delivered) != 1 || hub.delivered[0] != "d1:c1" {
		t.Fatalf("local delivered: %v", hub.delivered)
	}
	if len(peers.pushes) != 1 || peers.pushes[0].DeviceID != "d2" || peers.pushes[0].ConnID != "c2" {
		t.Fatalf("remote pushes: %+v", peers.pushes)
	}
	// Device-scoped delivery hits only that device.
	_ = r.Deliver(ctx, 1, "d1", []byte(`{}`))
	if len(hub.delivered) != 2 || len(peers.pushes) != 1 {
		t.Fatalf("scoped deliver: local=%d remote=%d", len(hub.delivered), len(peers.pushes))
	}
	// Missing connections are silently skipped.
	_ = r.Deliver(ctx, 999, "", []byte(`{}`))
	// Slow local consumer and failing peer routers never panic or retry.
	hub.err = errors.New("slow consumer")
	_ = r.Deliver(ctx, 1, "d1", []byte(`{}`))
	peers.pushErr = errors.New("peer down")
	_ = r.Deliver(ctx, 1, "d2", []byte(`{}`))

	_ = r.Kick(ctx, 1, "", "banned")
	if len(hub.kicks) != 1 || hub.kicks[0] != "d1:banned" {
		t.Fatalf("local kicks: %v", hub.kicks)
	}
	if len(peers.kicks) != 1 || peers.kicks[0].DeviceID != "d2" || peers.kicks[0].Reason != "banned" {
		t.Fatalf("remote kicks: %+v", peers.kicks)
	}
	peers.kickErr = errors.New("peer down")
	_ = r.Kick(ctx, 1, "d2", "banned")
	// Nil peer set simply skips remote records.
	r2 := &push.Router{SelfID: "gw-a", Redis: rdb, Hub: hub, Timeout: time.Second}
	_ = r2.Deliver(ctx, 1, "d2", []byte(`{}`))
}

func newPresenceForTest(t *testing.T, debounce time.Duration) (*push.Presence, *fakePushProducer, *redis.Client) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	prod := &fakePushProducer{ch: make(chan push.Message, 8)}
	p, err := push.NewPresence(push.PresenceOptions{
		Redis: rdb, Producer: prod, SelfID: "gw-a", Debounce: debounce,
		TTL: time.Minute, ScanCount: 10, Timeout: time.Second,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatalf("new presence: %v", err)
	}
	t.Cleanup(p.Stop)
	return p, prod, rdb
}

func TestPresenceDebouncePublish(t *testing.T) {
	p, prod, rdb := newPresenceForTest(t, 20*time.Millisecond)
	ctx := context.Background()
	mustNoErr(t, rdb.HSet(ctx, redisx.ConnKey(42, "d1"), "gatewayId", "gw-a", "connId", "c1").Err(), "hset conn")
	p.OnOpen(42, "d1")
	waitPublish(t, prod.ch)
	env := prod.last(t)
	mustTrue(t, env.EventType == "presence.online", "want online event, got %s", env.EventType)
	var payload push.PresenceEventPayload
	mustNoErr(t, json.Unmarshal(env.Payload, &payload), "decode payload")
	mustTrue(t, payload.UserID == 42, "userId=%d", payload.UserID)
	mustTrue(t, payload.Online, "online=%v", payload.Online)
	mustTrue(t, len(payload.Devices) == 1, "devices=%v", payload.Devices)
	mustTrue(t, payload.TS != 0, "ts missing")
	// Second device opening within the same online state publishes nothing.
	p.OnOpen(42, "d2")
	time.Sleep(70 * time.Millisecond)
	mustTrue(t, prod.count() == 1, "expected no duplicate online event, count=%d", prod.count())
	// Removing all connections and closing publishes offline once.
	mustNoErr(t, rdb.Del(ctx, redisx.ConnKey(42, "d1")).Err(), "del conn")
	p.OnClose(42, "d1")
	waitPublish(t, prod.ch)
	mustTrue(t, prod.last(t).EventType == "presence.offline", "want offline event")
	mustTrue(t, prod.count() == 2, "expected 2 published events, got %d", prod.count())
}

func TestPresenceQuery(t *testing.T) {
	p, _, rdb := newPresenceForTest(t, 20*time.Millisecond)
	ctx := context.Background()
	now := time.Now()
	mustNoErr(t, redisx.SetPresence(ctx, rdb, 7, now, time.Minute), "set presence")
	st, err := p.Query(ctx, 7, 7, fakeFriendResolver{})
	mustTrue(t, err == nil, "query err=%v", err)
	mustTrue(t, !st.Online, "presence key without conn must be offline: %+v", st)
	mustNoErr(t, rdb.HSet(ctx, redisx.ConnKey(7, "d1"), "gatewayId", "gw-a", "connId", "c1").Err(), "hset conn")
	friends := fakeFriendResolver{ids: map[int64][]int64{8: {7}}}
	st, err = p.Query(ctx, 8, 7, friends)
	mustTrue(t, err == nil, "friend query err=%v", err)
	mustTrue(t, st.Online, "friend should see online: %+v", st)
	mustTrue(t, st.LastActiveAt == now.UnixMilli(), "lastActiveAt=%d want %d", st.LastActiveAt, now.UnixMilli())
	st, err = p.Query(ctx, 9, 7, friends)
	mustTrue(t, err == nil, "non-friend query err=%v", err)
	mustTrue(t, !st.Online, "non-friend should be redacted: %+v", st)
	st, err = p.Query(ctx, 7, 7, nil)
	mustTrue(t, err == nil, "self query err=%v", err)
	mustTrue(t, st.Online, "self should see online: %+v", st)
}

func waitPublish(t *testing.T, ch <-chan push.Message) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for presence publish")
	}
}

func TestPresenceDebounceAbsorbsJitter(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer func() { _ = rdb.Close() }()
	ctx := context.Background()
	prod := &fakePushProducer{ch: make(chan push.Message, 4)}
	p, err := push.NewPresence(push.PresenceOptions{
		Redis: rdb, Producer: prod, SelfID: "gw-a", Debounce: 30 * time.Millisecond,
		TTL: time.Minute, ScanCount: 10, Timeout: time.Second,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Stop()
	// Conn appears then disappears within the debounce window: net state is
	// still offline, so no event may be emitted.
	_ = rdb.HSet(ctx, redisx.ConnKey(5, "d1"), "gatewayId", "gw-a", "connId", "c1").Err()
	p.OnOpen(5, "d1")
	_ = rdb.Del(ctx, redisx.ConnKey(5, "d1")).Err()
	p.OnClose(5, "d1")
	time.Sleep(90 * time.Millisecond)
	if prod.count() != 0 {
		t.Fatalf("jitter should not publish, got %d", prod.count())
	}
	// Publish failure keeps cached state untouched so a later event retries.
	_ = rdb.HSet(ctx, redisx.ConnKey(5, "d1"), "gatewayId", "gw-a", "connId", "c1").Err()
	prod.setErr(errors.New("kafka down"))
	p.OnOpen(5, "d1")
	time.Sleep(70 * time.Millisecond)
	if prod.count() != 0 {
		t.Fatal("unexpected publish on producer error")
	}
	prod.setErr(nil)
	p.OnClose(5, "d1")
	waitPublish(t, prod.ch)
	if env := prod.last(t); env.EventType != "presence.online" {
		t.Fatalf("want retried online event, got %s", env.EventType)
	}
}

type fakePushBroker struct {
	msgs    []push.Message
	idx     int
	commits int
	closed  bool
}

func (b *fakePushBroker) Fetch(ctx context.Context) (push.Message, error) {
	if b.idx < len(b.msgs) {
		m := b.msgs[b.idx]
		b.idx++
		return m, nil
	}
	return push.Message{}, context.Canceled
}

func (b *fakePushBroker) Commit(_ context.Context, _ push.Message) error {
	b.commits++
	return nil
}

func (b *fakePushBroker) Close() error {
	b.closed = true
	return nil
}

type consumerFixture struct {
	rdb  *redis.Client
	hub  *fakeLocalHub
	prod *fakePushProducer
	loop *push.ConsumerLoop
}

func newConsumerFixture(t *testing.T, retry int, broker push.Consumer) *consumerFixture {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	ctx := context.Background()
	hub := &fakeLocalHub{}
	router := &push.Router{
		SelfID: "gw-a", Redis: rdb, Hub: hub, ScanCount: 10, Timeout: time.Second,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	_ = rdb.HSet(ctx, redisx.ConnKey(1, "d1"), "gatewayId", "gw-a", "connId", "c1").Err()
	prod := &fakePushProducer{}
	loop, err := push.NewConsumerLoop(push.ConsumerOptions{
		Broker: broker, Producer: prod, Translator: &push.Translator{}, Router: router,
		Redis: rdb, Retry: retry, RetryBackoff: time.Millisecond, Timeout: time.Second,
		DedupTTL: time.Minute, DLQTopic: push.TopicDLQ,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatalf("new loop: %v", err)
	}
	return &consumerFixture{rdb: rdb, hub: hub, prod: prod, loop: loop}
}

func TestConsumerHandleDedup(t *testing.T) {
	f := newConsumerFixture(t, 2, &fakePushBroker{})
	ctx := context.Background()
	ev := mustEnvelope(t, "evt-1", "presence.online", push.PresenceEventPayload{UserID: 1, Online: true})
	raw, _ := json.Marshal(ev)
	msg := push.Message{Topic: push.TopicPresence, Key: "1", Value: raw}
	mustNoErr(t, f.loop.Handle(ctx, msg), "handle")
	mustTrue(t, f.prod.count() == 0, "unexpected DLQ message: %d", f.prod.count())
	claimed, err := f.rdb.Exists(ctx, redisx.ConsumedKey("evt-1")).Result()
	mustNoErr(t, err, "exists consumed")
	mustTrue(t, claimed == 1, "consumed key not set: %d", claimed)
	// Duplicate delivery is skipped even though it would otherwise route.
	dupEnv := mustEnvelope(t, "evt-1", "user.banned", push.AuthPayload{UserID: 1})
	dupRaw, _ := json.Marshal(dupEnv)
	dup := push.Message{Topic: push.TopicAuth, Key: "1", Value: dupRaw}
	mustNoErr(t, f.loop.Handle(ctx, dup), "duplicate handle")
	mustTrue(t, len(f.hub.kicks) == 0, "duplicate event must not be delivered, kicks=%v", f.hub.kicks)
}

func TestConsumerRetryDLQ(t *testing.T) {
	f := newConsumerFixture(t, 2, &fakePushBroker{})
	ctx := context.Background()
	bad := push.Message{Topic: push.TopicMessage, Key: "x", Value: []byte(`{`)}
	mustNoErr(t, f.loop.Handle(ctx, bad), "poison handle")
	mustTrue(t, f.prod.count() == 1, "want one DLQ publish, got %+v", f.prod.msgs)
	mustTrue(t, f.prod.msgs[0].Topic == push.TopicDLQ, "want DLQ topic, got %s", f.prod.msgs[0].Topic)
	mustNoErr(t, f.loop.Handle(ctx, push.Message{Topic: push.TopicAuth, Value: []byte(`{"eventType":"user.banned"}`)}), "missing eventId")
	mustTrue(t, f.prod.count() == 2, "want second DLQ publish, got %d", f.prod.count())
	// DLQ publish failure surfaces an error so the offset stays uncommitted.
	f.prod.setErr(errors.New("dlq down"))
	mustTrue(t, f.loop.Handle(ctx, bad) != nil, "want error when DLQ publish fails")
}

func TestConsumerRunLoop(t *testing.T) {
	runBroker := &fakePushBroker{}
	f := newConsumerFixture(t, 1, runBroker)
	ctx := context.Background()
	ev := mustEnvelope(t, "evt-1", "presence.online", push.PresenceEventPayload{UserID: 1, Online: true})
	raw, _ := json.Marshal(ev)
	msg := push.Message{Topic: push.TopicPresence, Key: "1", Value: raw}
	runBroker.msgs = []push.Message{msg, msg}
	f.loop.Run(ctx)
	mustTrue(t, runBroker.commits == 2, "want 2 commits, got %d", runBroker.commits)
	mustTrue(t, f.prod.count() == 0, "deduped run should not publish, got %d", f.prod.count())
}
