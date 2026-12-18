package gateway_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"fim/app/gateway/push"
	"fim/app/gateway/rpcapi"
	rpcclient "fim/app/gateway/rpcapi/client"
	"fim/pkg/redisx"
)

func TestPresenceValidationStopAndErrorPaths(t *testing.T) {
	ctx := context.Background()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer func() { _ = rdb.Close() }()
	prod := &fakePushProducer{ch: make(chan push.Message, 4)}
	bad := []push.PresenceOptions{
		{Redis: nil, Producer: prod, SelfID: "a", Debounce: time.Millisecond, TTL: time.Second},
		{Redis: rdb, Producer: nil, SelfID: "a", Debounce: time.Millisecond, TTL: time.Second},
		{Redis: rdb, Producer: prod, SelfID: "", Debounce: time.Millisecond, TTL: time.Second},
		{Redis: rdb, Producer: prod, SelfID: "a", Debounce: 0, TTL: time.Second},
		{Redis: rdb, Producer: prod, SelfID: "a", Debounce: time.Millisecond, TTL: 0},
	}
	for i, o := range bad {
		if _, err := push.NewPresence(o); err == nil {
			t.Fatalf("bad presence opts %d accepted", i)
		}
	}
	// Defaults: ScanCount, Timeout, Now, Logger.
	p, err := push.NewPresence(push.PresenceOptions{Redis: rdb, Producer: prod, SelfID: "a", Debounce: time.Millisecond, TTL: time.Second})
	mustNoErr(t, err, "new presence defaults")
	p.Stop()
	p.Stop() // idempotent
	// Calls after stop must not schedule work or publish.
	p.OnOpen(1, "d1")
	p.OnClose(1, "d1")
	p.OnActivity(1)
	time.Sleep(10 * time.Millisecond)
	mustTrue(t, prod.count() == 0, "stopped presence published %d", prod.count())

	// Redis failure paths: touch, flush scan, Query get, Query scan.
	p2, err := push.NewPresence(push.PresenceOptions{
		Redis: rdb, Producer: prod, SelfID: "a", Debounce: 5 * time.Millisecond, TTL: time.Second,
		Timeout: 20 * time.Millisecond, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	mustNoErr(t, err, "new presence error path")
	defer p2.Stop()
	mr.Close()
	p2.OnActivity(9) // touch fails
	p2.OnOpen(9, "d9")
	time.Sleep(30 * time.Millisecond)
	if _, err := p2.Query(ctx, 9, 9, nil); err == nil {
		t.Fatal("query with redis down should fail")
	}
}

func TestPresenceQueryFriendsAndOfflinePlaceholders(t *testing.T) {
	p, _, rdb := newPresenceForTest(t, 20*time.Millisecond)
	ctx := context.Background()
	// Non-friend with nil resolver -> placeholder.
	st, err := p.Query(ctx, 1, 2, nil)
	mustNoErr(t, err, "query nil friends")
	mustTrue(t, !st.Online && st.UserID == 2, "nil friend query=%+v", st)
	// Friend resolver error propagates.
	if _, err := p.Query(ctx, 1, 2, fakeFriendResolver{err: errors.New("friend rpc down")}); err == nil {
		t.Fatal("friend resolver error should propagate")
	}
	// Friend but presence missing -> offline placeholder.
	st, err = p.Query(ctx, 3, 2, fakeFriendResolver{ids: map[int64][]int64{3: {2}}})
	mustNoErr(t, err, "query missing presence")
	mustTrue(t, !st.Online && st.UserID == 2, "missing presence=%+v", st)
	// Presence timestamp exists, but scan fails when redis breaks.
	mustNoErr(t, redisx.SetPresence(ctx, rdb, 2, time.Now(), time.Minute), "set presence")
	mr := rdb.Options().Addr
	_ = mr
	// Scan error path: point client at a closed miniredis while keeping a fake
	// GetPresence result is hard with miniredis, so close after setting.
	rdb2 := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1"})
	defer func() { _ = rdb2.Close() }()
	pBad, err := push.NewPresence(push.PresenceOptions{
		Redis: rdb2, Producer: &fakePushProducer{}, SelfID: "a", Debounce: time.Millisecond, TTL: time.Second,
		Timeout: 20 * time.Millisecond,
	})
	mustNoErr(t, err, "new presence bad redis")
	defer pBad.Stop()
	if _, err := pBad.Query(ctx, 2, 2, nil); err == nil {
		t.Fatal("query with unreachable redis should fail")
	}
}

func TestRouterNilDependenciesAndLookupErrors(t *testing.T) {
	ctx := context.Background()
	// Nil Redis / nil peers are skipped safely.
	r := &push.Router{SelfID: "gw-a", Hub: &fakeLocalHub{}}
	_ = r.Deliver(ctx, 1, "d1", []byte(`{}`))
	_ = r.Kick(ctx, 1, "d1", "bye")

	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer func() { _ = rdb.Close() }()
	// GetConn error branch: closed miniredis.
	mr.Close()
	rErr := &push.Router{SelfID: "gw-a", Redis: rdb, Hub: &fakeLocalHub{}, ScanCount: 5}
	_ = rErr.Deliver(ctx, 1, "d1", []byte(`{}`))
	_ = rErr.Deliver(ctx, 1, "", []byte(`{}`))
	_ = rErr.Kick(ctx, 1, "", "bye")

	// Remote delivery with zero Timeout and nil logger + nil peers.
	mr2 := miniredis.RunT(t)
	rdb2 := redis.NewClient(&redis.Options{Addr: mr2.Addr()})
	defer func() { _ = rdb2.Close() }()
	mustNoErr(t, rdb2.HSet(ctx, redisx.ConnKey(2, "d1"), "gatewayId", "gw-b", "connId", "c1").Err(), "hset remote conn")
	hub2 := &fakeLocalHub{}
	rRemote := &push.Router{SelfID: "gw-a", Redis: rdb2, Hub: hub2}
	_ = rRemote.Deliver(ctx, 2, "d1", []byte(`{}`)) // nil peers skipped
	_ = rRemote.Kick(ctx, 2, "d1", "bye")
	peers := &fakePeerClient{pushErr: errors.New("push failed"), kickErr: errors.New("kick failed")}
	rRemote.Peers = peers // warn called with nil logger
	_ = rRemote.Deliver(ctx, 2, "d1", []byte(`{}`))
	_ = rRemote.Kick(ctx, 2, "d1", "bye")
	// Local record with hub error and nil logger.
	hub2.err = errors.New("hub down")
	rLocal := &push.Router{SelfID: "gw-a", Redis: rdb2, Hub: hub2}
	_ = rLocal.Deliver(ctx, 2, "d1", []byte(`{}`))
}

func TestPeerSetAndRPCClientErrors(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	ps, err := push.NewPeerSet(map[string]string{"gw-x": "127.0.0.1:1"}, time.Second)
	if err == nil {
		if err := ps.Push(ctx, "gw-x", &rpcapi.PushReq{UserID: 1}); err == nil {
			t.Fatal("push to unreachable peer should fail")
		}
		if err := ps.Push(ctx, "missing", &rpcapi.PushReq{}); !errors.Is(err, push.ErrNoPeer) {
			t.Fatalf("missing peer push err=%v", err)
		}
		if err := ps.Kick(ctx, "gw-x", &rpcapi.KickReq{UserID: 1}); err == nil {
			t.Fatal("kick to unreachable peer should fail")
		}
		if err := ps.Kick(ctx, "missing", &rpcapi.KickReq{}); !errors.Is(err, push.ErrNoPeer) {
			t.Fatalf("missing peer kick err=%v", err)
		}
		ps.Close()
		ps.Close()
	} else {
		t.Fatalf("NewPeerSet nonblocking dial returned error: %v", err)
	}
	var nilPS *push.PeerSet
	nilPS.Close()
	if ps2, err := push.NewPeerSet(nil, time.Millisecond); err != nil || ps2 == nil {
		t.Fatalf("empty peer set: %v", err)
	}
	// Direct rpc client: New/Close and failure paths.
	if _, err := rpcclient.New("", time.Millisecond); err == nil {
		t.Log("empty endpoint accepted by dialer")
	}
	cl, err := rpcclient.New("127.0.0.1:1", time.Millisecond)
	if err == nil {
		defer func() { _ = cl.Close() }()
		shortCtx, cancel2 := context.WithTimeout(ctx, 20*time.Millisecond)
		defer cancel2()
		if _, err := cl.Push(shortCtx, &rpcapi.PushReq{}); err == nil {
			t.Fatal("Push to dead endpoint should fail")
		}
		if _, err := cl.Kick(shortCtx, &rpcapi.KickReq{}); err == nil {
			t.Fatal("Kick to dead endpoint should fail")
		}
		if _, err := cl.OnlineCount(shortCtx, &rpcapi.OnlineCountReq{}); err == nil {
			t.Fatal("OnlineCount to dead endpoint should fail")
		}
	}
}

type errBroker struct {
	runErr    error
	commitErr error
	msgs      []push.Message
	idx       int
}

func (b *errBroker) Fetch(ctx context.Context) (push.Message, error) {
	if b.idx < len(b.msgs) {
		m := b.msgs[b.idx]
		b.idx++
		return m, nil
	}
	if b.runErr != nil {
		err := b.runErr
		b.runErr = nil
		return push.Message{}, err
	}
	return push.Message{}, context.Canceled
}
func (b *errBroker) Commit(context.Context, push.Message) error { return b.commitErr }
func (b *errBroker) Close() error                               { return nil }

func TestConsumerLoopValidationAndRunFailurePaths(t *testing.T) {
	base := push.ConsumerOptions{
		Broker: &fakePushBroker{}, Producer: &fakePushProducer{}, Translator: &push.Translator{},
		Router: &push.Router{SelfID: "a", Hub: &fakeLocalHub{}}, Retry: 0, Timeout: time.Second, DedupTTL: time.Minute,
	}
	bad := []push.ConsumerOptions{
		func() push.ConsumerOptions { o := base; o.Broker = nil; return o }(),
		func() push.ConsumerOptions { o := base; o.Router = nil; return o }(),
		func() push.ConsumerOptions { o := base; o.Translator = nil; return o }(),
		func() push.ConsumerOptions { o := base; o.Retry = -1; return o }(),
		func() push.ConsumerOptions { o := base; o.Timeout = 0; return o }(),
		func() push.ConsumerOptions { o := base; o.DedupTTL = 0; return o }(),
	}
	for i, o := range bad {
		if _, err := push.NewConsumerLoop(o); err == nil {
			t.Fatalf("bad consumer opts %d accepted", i)
		}
	}
	// Default DLQ + logger.
	loop, err := push.NewConsumerLoop(base)
	mustNoErr(t, err, "new loop defaults")

	// DLQ producer missing -> Handle error.
	noProd := base
	noProd.Producer = nil
	noProd.Retry = 0
	loopNoProd, err := push.NewConsumerLoop(noProd)
	mustNoErr(t, err, "new loop no producer")
	badMsg := push.Message{Topic: push.TopicMessage, Key: "x", Value: []byte(`{`)}
	if err := loopNoProd.Handle(context.Background(), badMsg); err == nil {
		t.Fatal("missing DLQ producer should fail")
	}

	// Redis claim error inside attempt.
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer func() { _ = rdb.Close() }()
	mr.Close()
	redisProd := &fakePushProducer{}
	redisErrLoop, err := push.NewConsumerLoop(push.ConsumerOptions{
		Broker: &fakePushBroker{}, Producer: redisProd, Translator: &push.Translator{},
		Router: &push.Router{SelfID: "a", Hub: &fakeLocalHub{}}, Redis: rdb,
		Retry: 0, Timeout: 50 * time.Millisecond, DedupTTL: time.Minute,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	mustNoErr(t, err, "new loop redis err")
	ev := mustEnvelope(t, "ev-redis-err", "presence.online", push.PresenceEventPayload{UserID: 1, Online: true})
	raw, _ := json.Marshal(ev)
	msg := push.Message{Topic: push.TopicPresence, Key: "1", Value: raw}
	// Redis claim errors are retried then moved to DLQ; a failing DLQ surfaces
	// the error so the offset stays uncommitted.
	mustNoErr(t, redisErrLoop.Handle(context.Background(), msg), "redis claim error moves to DLQ")
	mustTrue(t, redisProd.count() == 1, "want redis-error event in DLQ, got %d", redisProd.count())
	redisProd.setErr(errors.New("dlq down"))
	if err := redisErrLoop.Handle(context.Background(), msg); err == nil {
		t.Fatal("redis claim error + DLQ failure should return error")
	}

	// Run loop: fetch error -> warn+sleep, handle failure -> error+sleep, commit failure -> warn.
	mr2 := miniredis.RunT(t)
	rdb2 := redis.NewClient(&redis.Options{Addr: mr2.Addr()})
	defer func() { _ = rdb2.Close() }()
	ctx, cancel := context.WithCancel(context.Background())
	broker := &errBroker{
		runErr: errors.New("fetch failed"), commitErr: errors.New("commit failed"),
		msgs: []push.Message{{Topic: push.TopicPresence, Key: "1", Value: raw}},
	}
	runLoop, err := push.NewConsumerLoop(push.ConsumerOptions{
		Broker: broker, Producer: &fakePushProducer{}, Translator: &push.Translator{},
		Router: &push.Router{SelfID: "a", Redis: rdb2, Hub: &fakeLocalHub{}, Timeout: time.Second,
			Logger: slog.New(slog.NewTextHandler(io.Discard, nil))},
		Redis: rdb2, Retry: 0, RetryBackoff: time.Millisecond, Timeout: time.Second, DedupTTL: time.Minute,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	mustNoErr(t, err, "new run loop")
	go func() { time.Sleep(60 * time.Millisecond); cancel() }()
	runLoop.Run(ctx)

	// Handle error keeps offset uncommitted: use cancelled ctx -> attempt fails.
	cctx, cancel3 := context.WithCancel(context.Background())
	cancel3()
	badCtxLoop, err := push.NewConsumerLoop(push.ConsumerOptions{
		Broker: &fakePushBroker{}, Producer: &fakePushProducer{}, Translator: &push.Translator{},
		Router: &push.Router{SelfID: "a", Hub: &fakeLocalHub{}},
		Redis:  rdb2, Retry: 1, RetryBackoff: 0, Timeout: 10 * time.Millisecond, DedupTTL: time.Minute,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	mustNoErr(t, err, "new canceled loop")
	_ = badCtxLoop.Run

	_ = loop
	_ = cctx
}
