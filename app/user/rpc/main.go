// Command fim-user exposes the FIM user profile and social graph gRPC service (go-zero zRPC).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"log/slog"
	"os"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/discov"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"

	systemclient "fim/app/system/rpc/client"
	usercfg "fim/app/user/rpc/config"
	"fim/app/user/rpc/logic"
	"fim/app/user/rpc/model"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/hotconfig"
	"fim/pkg/idgen"
	"fim/pkg/kafka"
	"fim/pkg/lifecycle"
	"fim/pkg/logging"
	"fim/pkg/observability"
	"fim/pkg/outbox"
	"fim/pkg/rpcboot"
	"fim/pkg/rpccodec"
)

func main() {
	configPath := flag.String("f", os.Getenv("FIM_CONFIG"), "user config yaml path")
	flag.Parse()
	if *configPath == "" {
		*configPath = "configs/user.yaml"
	}
	cfg, err := usercfg.Load(*configPath)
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

	svc, relayer, cleanup, err := buildService(cfg, logger)
	if err != nil {
		logger.Error("user init failed", slog.Any("error", err))
		os.Exit(1)
	}
	defer cleanup()

	bg := lifecycle.New(context.Background(), logger)
	defer bg.Stop(5 * time.Second)
	bg.Go("outbox relay", func(ctx context.Context) { outbox.RunRelay(ctx, relayer, cfg.Outbox.RelayInterval, logger) })
	bg.Go("outbox retention", func(ctx context.Context) { outbox.RunRelayerRetention(ctx, relayer, cfg.Outbox.Retention, logger) })
	bg.Go("friend request sweep", func(ctx context.Context) { expireLoop(ctx, svc, cfg.Friend.SweepInterval, logger) })
	bg.Go("auth event consumer", func(ctx context.Context) { consumeAuthLoop(ctx, cfg, svc, logger) })
	bg.Go("config refresh", func(ctx context.Context) { runConfigRefresh(ctx, cfg, svc, logger) })

	srv, err := zrpc.NewServer(zrpc.RpcServerConf{
		ServiceConf: service.ServiceConf{
			Name: cfg.Name,
			Log:  logx.LogConf{Mode: "console", Level: "error"},
		},
		ListenOn: cfg.ListenOn,
		Timeout:  cfg.Timeout,
		Etcd:     discov.EtcdConf{Hosts: cfg.Etcd.Hosts, Key: cfg.Etcd.Key},
		Middlewares: zrpc.ServerMiddlewaresConf{
			Trace: false, Recover: true, Stat: false, Prometheus: false, Breaker: false,
		},
	}, func(gs *grpc.Server) {
		userpb.RegisterUserServer(gs, svc)
	})
	if err != nil {
		logger.Error("user server init failed", slog.Any("error", err))
		os.Exit(1)
	}
	srv.AddOptions(rpccodec.ServerOptions()...)
	srv.AddUnaryInterceptors(observability.UnaryServerInterceptor(cfg.Name))
	stopMetrics := observability.StartFromEnv(logger)
	defer stopMetrics()
	logger.Info("user listening", slog.String("listenOn", cfg.ListenOn), slog.String("name", cfg.Name))
	srv.Start()
}

func runConfigRefresh(ctx context.Context, cfg usercfg.Config, svc *logic.Service, logger *slog.Logger) {
	if len(cfg.SystemRPC.Endpoints) == 0 {
		return
	}
	client, err := systemclient.New(cfg.SystemRPC.Endpoints, cfg.SystemRPC.Timeout)
	if err != nil {
		logger.Warn("config refresh client init failed", slog.Any("error", err))
		return
	}
	defer func() { _ = client.Close() }()
	fallback := cfg.Search.MaxResults
	watcher := hotconfig.Watcher{
		Fetcher:  systemclient.ConfigFetcher{Client: client, Token: cfg.Admin.Token},
		Keys:     []string{"search.max_results"},
		Interval: cfg.Config.RefreshInterval,
		Logger:   logger,
		Apply: func(values map[string]json.RawMessage) {
			limit := fallback
			if raw, ok := values["search.max_results"]; ok {
				if n, ok := hotconfig.PositiveInt(raw); ok && n <= 100 {
					limit = n
				}
			}
			svc.SetSearchMax(limit)
		},
	}
	watcher.Run(ctx)
}

func buildService(cfg usercfg.Config, logger *slog.Logger) (*logic.Service, *outbox.Relayer, func(), error) {
	if err := idgen.InitDefault(cfg.NodeID); err != nil {
		return nil, nil, nil, err
	}
	db, sqlDB, err := rpcboot.OpenMySQL(cfg.MySQL.DataSource)
	if err != nil {
		return nil, nil, nil, err
	}
	rdb := redis.NewClient(&redis.Options{Addr: cfg.Redis.Addr, Password: cfg.Redis.Password, DB: cfg.Redis.DB})
	store := model.NewGormStore(db)
	svc, err := logic.New(logic.Options{
		Store:            store,
		Social:           model.NewGormSocialStore(db),
		Redis:            rdb,
		NicknameMin:      cfg.User.NicknameMin,
		NicknameMax:      cfg.User.NicknameMax,
		SignatureMax:     cfg.User.SignatureMax,
		AvatarMax:        cfg.User.AvatarFileIDMax,
		SearchMax:        cfg.Search.MaxResults,
		PageMax:          cfg.Page.MaxSize,
		FriendMessageMax: cfg.Friend.MessageMax,
		FriendRequestTTL: cfg.Friend.RequestTTL,
		ConsumedDedupTTL: cfg.Kafka.DedupTTL,
		Producer:         "user",
		AdminToken:       cfg.Admin.Token,
		IDs:              idgen.NextID,
		Logger:           logger,
	})
	if err != nil {
		_ = rdb.Close()
		_ = sqlDB.Close()
		return nil, nil, nil, err
	}
	producer := kafka.NewProducer(cfg.Kafka.Brokers)
	relayer := &outbox.Relayer{
		DB: db, Sender: producer, BatchSize: cfg.Outbox.RelayBatch,
		MaxRetry: cfg.Outbox.MaxRetry, DLQTopic: cfg.Kafka.DLQTopic,
		Logger: logger, Now: time.Now,
	}
	cleanup := func() {
		_ = producer.Close()
		_ = rdb.Close()
		_ = sqlDB.Close()
	}
	return svc, relayer, cleanup, nil
}

func expireLoop(ctx context.Context, svc *logic.Service, interval time.Duration, logger *slog.Logger) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			n, err := svc.ExpireFriendRequests(ctx)
			if err != nil {
				logger.Warn("expire friend requests failed", slog.Any("error", err))
			} else if n > 0 {
				logger.Info("friend requests expired", slog.Int64("count", n))
			}
		}
	}
}

func consumeAuthLoop(ctx context.Context, cfg usercfg.Config, svc *logic.Service, logger *slog.Logger) {
	if len(cfg.Kafka.Brokers) == 0 {
		return
	}
	consumer := kafka.NewConsumer(cfg.Kafka.Brokers, cfg.Kafka.Group, []string{cfg.Kafka.AuthTopic})
	defer func() { _ = consumer.Close() }()
	dlq := kafka.NewProducer(cfg.Kafka.Brokers)
	defer func() { _ = dlq.Close() }()
	opts := kafka.LoopOptions{Wait: cfg.Kafka.ConsumeWait, DLQ: dlq, DLQTopic: cfg.Kafka.DLQTopic}
	kafka.ConsumeLoop(ctx, consumer, opts, logger, "user auth event", svc.ConsumeAuthEvent)
}
