// Command fim-conversation exposes the FIM conversation & message gRPC service (go-zero zRPC).
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc"

	convcfg "fim/app/conversation/rpc/config"
	"fim/app/conversation/rpc/logic"
	"fim/app/conversation/rpc/model"
	convpb "fim/app/conversation/rpc/pb"
	userclient "fim/app/user/rpc/client"
	"fim/pkg/idgen"
	"fim/pkg/kafka"
	"fim/pkg/logging"
	"fim/pkg/outbox"
	"fim/pkg/rpcboot"
)

func main() {
	configPath := flag.String("f", os.Getenv("FIM_CONFIG"), "conversation config yaml path")
	flag.Parse()
	if *configPath == "" {
		*configPath = "configs/conversation.yaml"
	}
	cfg, err := convcfg.Load(*configPath)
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
		logger.Error("conversation init failed", slog.Any("error", err))
		os.Exit(1)
	}
	defer cleanup()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go logic.RunRelay(ctx, relayer, cfg.Outbox.RelayInterval, logger)

	srv, err := rpcboot.NewServer(rpcboot.ServerConfig{
		Name: cfg.Name, ListenOn: cfg.ListenOn, Timeout: cfg.Timeout,
		EtcdHosts: cfg.Etcd.Hosts, EtcdKey: cfg.Etcd.Key,
	}, func(gs *grpc.Server) {
		convpb.RegisterConversationServer(gs, svc)
	})
	if err != nil {
		logger.Error("conversation server init failed", slog.Any("error", err))
		os.Exit(1)
	}
	logger.Info("conversation listening", slog.String("listenOn", cfg.ListenOn), slog.String("name", cfg.Name))
	srv.Start()
}

func buildService(cfg convcfg.Config, logger *slog.Logger) (*logic.Service, *outbox.Relayer, func(), error) {
	if err := idgen.InitDefault(cfg.NodeID); err != nil {
		return nil, nil, nil, err
	}
	db, sqlDB, err := rpcboot.OpenMySQL(cfg.MySQL.DataSource)
	if err != nil {
		return nil, nil, nil, err
	}
	rdb := redis.NewClient(&redis.Options{Addr: cfg.Redis.Addr, Password: cfg.Redis.Password, DB: cfg.Redis.DB})
	users, err := dialUsers(cfg)
	if err != nil {
		_ = rdb.Close()
		_ = sqlDB.Close()
		return nil, nil, nil, err
	}
	producer := kafka.NewProducer(cfg.Kafka.Brokers)
	svc, err := logic.New(logic.Options{
		Store: model.NewGormStore(db),
		Cache: &logic.RedisCache{RDB: rdb, TTL: cfg.Conv.CacheTTL},
		Users: users,
		IDs:   idgen.NextID,
		Now:   time.Now,
		Limits: logic.Limits{
			TextMaxLen:      cfg.Conv.TextMaxLen,
			HistoryPageSize: cfg.Conv.HistoryPageSize,
			HistoryPageMax:  cfg.Conv.HistoryPageMax,
			SyncMaxConvs:    cfg.Conv.SyncMaxConvs,
			SyncMaxPerConv:  cfg.Conv.SyncMaxPerConv,
			RecallWindow:    cfg.Conv.RecallWindow,
			PageMaxSize:     cfg.Conv.PageMaxSize,
		},
		Producer: cfg.Conv.Producer,
		Logger:   logger,
	})
	if err != nil {
		_ = producer.Close()
		closeUsers(users)
		_ = rdb.Close()
		_ = sqlDB.Close()
		return nil, nil, nil, err
	}
	relayer := &outbox.Relayer{
		DB: db, Sender: producer, BatchSize: cfg.Outbox.RelayBatch,
		MaxRetry: cfg.Outbox.MaxRetry, DLQTopic: cfg.Kafka.DLQTopic,
		Logger: logger, Now: time.Now,
	}
	cleanup := func() {
		_ = producer.Close()
		closeUsers(users)
		_ = rdb.Close()
		_ = sqlDB.Close()
	}
	return svc, relayer, cleanup, nil
}

func dialUsers(cfg convcfg.Config) (logic.UserClient, error) {
	if len(cfg.UserRPC.Endpoints) == 0 {
		return nil, nil
	}
	timeout := cfg.UserRPC.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	return userclient.New(cfg.UserRPC.Endpoints, timeout)
}

func closeUsers(u logic.UserClient) {
	if closer, ok := u.(interface{ Close() error }); ok {
		_ = closer.Close()
	}
}
