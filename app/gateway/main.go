// Command fim-gateway is the FIM HTTP/WebSocket entry point.
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/proc"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/rest"
	"google.golang.org/grpc"

	authclient "fim/app/auth/rpc/client"
	convclient "fim/app/conversation/rpc/client"
	convpb "fim/app/conversation/rpc/pb"
	"fim/app/gateway/config"
	gatewaycfg "fim/app/gateway/config"
	"fim/app/gateway/hub"
	"fim/app/gateway/push"
	"fim/app/gateway/rpcapi"
	"fim/app/gateway/server"
	groupclient "fim/app/group/rpc/client"
	userclient "fim/app/user/rpc/client"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/jwtx"
	pkgkafka "fim/pkg/kafka"
	"fim/pkg/lifecycle"
	"fim/pkg/logging"
	"fim/pkg/ratelimit"
	"fim/pkg/rpcboot"
)

func main() {
	configPath := flag.String("f", os.Getenv("FIM_CONFIG"), "gateway config yaml path")
	flag.Parse()
	if *configPath == "" {
		*configPath = "configs/gateway.yaml"
	}
	cfg, err := gatewaycfg.Load(*configPath)
	if err != nil {
		panic(err)
	}
	cfg.ApplyEnv(os.Getenv)
	if err := cfg.Check(); err != nil {
		panic(err)
	}
	logger, logCloser := logging.NewService(cfg.Name, cfg.Log.Level, cfg.Log.Format)
	defer func() { _ = logCloser.Close() }()
	logx.Disable()

	app, wsHub, cleanup, err := buildApp(cfg, logger)
	if err != nil {
		logger.Error("gateway init failed", slog.Any("error", err))
		os.Exit(1)
	}
	defer cleanup()

	goZeroConf := rest.RestConf{
		ServiceConf: service.ServiceConf{
			Name: cfg.Name,
			Log:  logx.LogConf{Mode: "console", Level: "error"},
		},
		Host:    cfg.Host,
		Port:    cfg.Port,
		Timeout: cfg.Timeout,
		Middlewares: rest.MiddlewaresConf{
			Trace: false, Log: false, Prometheus: false, MaxConns: false,
			Breaker: false, Shedding: false, Timeout: false, Recover: false,
			Metrics: false, MaxBytes: false, Gunzip: false,
		},
	}
	httpSrv := rest.MustNewServer(goZeroConf)
	defer httpSrv.Stop()
	httpSrv.AddRoutes(app.GoZeroRoutes())
	proc.AddWrapUpListener(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*cfg.WS.ShutdownGrace)
		defer cancel()
		wsHub.Shutdown(ctx)
	})
	logger.Info("gateway listening", slog.String("addr", cfg.Host), slog.Int("port", cfg.Port))
	httpSrv.Start()
}

type friendAdapter struct{ users *userclient.Client }

func (a friendAdapter) ListFriendIDs(ctx context.Context, userID int64) ([]int64, error) {
	resp, err := a.users.ListFriendIDs(ctx, &userpb.ListFriendIDsReq{UserID: userID})
	if err != nil {
		return nil, err
	}
	return resp.UserIDs, nil
}

// groupMembersAdapter pages conversation member ids for large-group events.
type groupMembersAdapter struct{ conv *convclient.Client }

func (a groupMembersAdapter) list(ctx context.Context, _, conversationID int64) ([]int64, error) {
	const pageSize = 500
	out := make([]int64, 0)
	var cursor int64
	for {
		resp, err := a.conv.ListMemberIDs(ctx, &convpb.ListMemberIDsReq{
			ConversationID: conversationID, Cursor: cursor, Limit: pageSize,
		})
		if err != nil {
			return nil, err
		}
		out = append(out, resp.UserIDs...)
		if resp.NextCursor <= cursor || len(resp.UserIDs) == 0 {
			return out, nil
		}
		cursor = resp.NextCursor
	}
}

type presenceAdapter struct {
	presence *push.Presence
	friends  push.FriendResolver
}

func (a presenceAdapter) QueryPresence(ctx context.Context, callerID, targetID int64) (server.PresenceState, error) {
	st, err := a.presence.Query(ctx, callerID, targetID, a.friends)
	if err != nil {
		return server.PresenceState{}, err
	}
	return server.PresenceState{UserID: st.UserID, Online: st.Online, LastActiveAt: st.LastActiveAt}, nil
}

type pushProducerAdapter struct{ p *pkgkafka.Producer }

func (a pushProducerAdapter) Publish(ctx context.Context, topic, key string, value []byte) error {
	return a.p.Send(ctx, topic, key, value)
}
func (a pushProducerAdapter) Close() error { return a.p.Close() }

type pushConsumerAdapter struct{ c *pkgkafka.Consumer }

func (a pushConsumerAdapter) Fetch(ctx context.Context) (push.Message, error) {
	m, err := a.c.Fetch(ctx)
	if err != nil {
		return push.Message{}, err
	}
	return push.Message{Topic: m.Topic, Key: m.Key, Value: m.Value, Partition: m.Partition, Offset: m.Offset}, nil
}
func (a pushConsumerAdapter) Commit(ctx context.Context, m push.Message) error {
	return a.c.CommitOffset(ctx, m.Topic, m.Partition, m.Offset)
}
func (a pushConsumerAdapter) Close() error { return a.c.Close() }

func buildApp(cfg config.Config, logger *slog.Logger) (*server.App, *hub.Hub, func(), error) {
	var closers []func()
	addClose := func(fn func()) { closers = append(closers, fn) }
	cleanup := func() {
		for i := len(closers) - 1; i >= 0; i-- {
			closers[i]()
		}
	}
	fail := func(err error) (*server.App, *hub.Hub, func(), error) {
		cleanup()
		return nil, nil, nil, err
	}

	pub, err := jwtx.LoadPublicKeyPEM(cfg.JWT.PublicKeyPath)
	if err != nil {
		return fail(err)
	}
	rdb := redis.NewClient(&redis.Options{Addr: cfg.Redis.Addr, Password: cfg.Redis.Password, DB: cfg.Redis.DB})
	addClose(func() { _ = rdb.Close() })
	authCli, err := authclient.New(cfg.AuthRPC.Endpoints, cfg.AuthRPC.Timeout)
	if err != nil {
		return fail(err)
	}
	addClose(func() { _ = authCli.Close() })
	userCli, err := userclient.New(cfg.UserRPC.Endpoints, cfg.UserRPC.Timeout)
	if err != nil {
		return fail(err)
	}
	addClose(func() { _ = userCli.Close() })
	convCli, err := convclient.New(cfg.ConversationRPC.Endpoints, cfg.ConversationRPC.Timeout)
	if err != nil {
		return fail(err)
	}
	addClose(func() { _ = convCli.Close() })
	groupCli, err := groupclient.New(cfg.GroupRPC.Endpoints, cfg.GroupRPC.Timeout)
	if err != nil {
		return fail(err)
	}
	addClose(func() { _ = groupCli.Close() })
	kProducer := pkgkafka.NewProducer(cfg.Kafka.Brokers)
	addClose(func() { _ = kProducer.Close() })

	producer := pushProducerAdapter{p: kProducer}
	friends := friendAdapter{users: userCli}
	presence, err := push.NewPresence(push.PresenceOptions{
		Redis: rdb, Producer: producer, SelfID: cfg.WS.InstanceID,
		Debounce: cfg.Presence.Debounce, TTL: cfg.Presence.TTL,
		ScanCount: cfg.Push.ScanCount, Timeout: cfg.Kafka.Consumer.Timeout,
		Logger: logger,
	})
	if err != nil {
		return fail(err)
	}
	addClose(presence.Stop)
	limiter := ratelimit.New(rdb, cfg.Rules(), logger, nil)
	wsHub, err := hub.New(hub.Options{
		Config: cfg.WS, Redis: rdb, Limiter: limiter, Logger: logger,
		AllowedOrigins: cfg.HTTP.AllowOrigins,
		OnOpen:         presence.OnOpen, OnActivity: presence.OnActivity, OnClose: presence.OnClose,
	})
	if err != nil {
		return fail(err)
	}
	peers, err := push.NewPeerSet(cfg.GatewayRPC.Peers, cfg.GatewayRPC.Timeout)
	if err != nil {
		return fail(err)
	}
	addClose(peers.Close)
	kConsumer := pkgkafka.NewConsumer(cfg.Kafka.Brokers, cfg.Kafka.Consumer.Group, cfg.Kafka.Topics)
	addClose(func() { _ = kConsumer.Close() })
	router := &push.Router{
		SelfID: cfg.WS.InstanceID, Redis: rdb, Hub: wsHub, Peers: peers,
		ScanCount: cfg.Push.ScanCount, Timeout: cfg.Kafka.Consumer.Timeout, Logger: logger,
	}
	loop, err := push.NewConsumerLoop(push.ConsumerOptions{
		Broker: pushConsumerAdapter{c: kConsumer}, Producer: producer,
		Translator: &push.Translator{
			Friends:      friends,
			GroupMembers: groupMembersAdapter{conv: convCli}.list,
		},
		Router: router,
		Redis:  rdb, Retry: cfg.Kafka.Consumer.Retry, RetryBackoff: cfg.Kafka.Consumer.RetryBackoff,
		Timeout: cfg.Kafka.Consumer.Timeout, DedupTTL: cfg.Push.DedupTTL,
		DLQTopic: cfg.Kafka.DLQTopic, Logger: logger,
	})
	if err != nil {
		return fail(err)
	}
	app, err := server.New(server.Options{
		Config: cfg, Redis: rdb, Auth: authCli, Users: userCli,
		Conv: convCli, Group: groupCli, Presence: presenceAdapter{presence: presence, friends: friends},
		PublicKey: pub, Logger: logger, Limiter: limiter, WSHandler: wsHub,
	})
	if err != nil {
		return fail(err)
	}
	wsHub.SetFrameHandler(app)
	bg := lifecycle.New(context.Background(), logger)
	addClose(func() { bg.Stop(5 * time.Second) })
	bg.Go("push consumer loop", func(ctx context.Context) { loop.Run(ctx) })
	pushSrv, rpcErr := rpcboot.NewServer(rpcboot.ServerConfig{
		Name: cfg.Name + "-push", ListenOn: cfg.GatewayRPC.ListenOn,
		Timeout: cfg.GatewayRPC.Timeout.Milliseconds(),
	}, func(gs *grpc.Server) {
		rpcapi.RegisterPushRPCServer(gs, &push.RemoteServer{Hub: wsHub})
	})
	if rpcErr != nil {
		logger.Warn("gateway push rpc disabled", slog.Any("error", rpcErr))
	} else {
		go func() {
			defer func() {
				if r := recover(); r != nil {
					logger.Error("push rpc panic", slog.Any("panic", r))
				}
			}()
			pushSrv.Start()
		}()
		addClose(pushSrv.Stop)
	}
	return app, wsHub, cleanup, nil
}
