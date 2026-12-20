// Command fim-system exposes the system management and operations statistics gRPC service (spec5-2).
package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc"

	authclient "fim/app/auth/rpc/client"
	groupclient "fim/app/group/rpc/client"
	syscfg "fim/app/system/rpc/config"
	"fim/app/system/rpc/logic"
	"fim/app/system/rpc/model"
	syspb "fim/app/system/rpc/pb"
	userclient "fim/app/user/rpc/client"
	"fim/pkg/jwtx"
	"fim/pkg/kafka"
	"fim/pkg/outbox"
	"fim/pkg/rpcboot"
)

func main() {
	rpcboot.Run(rpcboot.Runner[syscfg.Config]{
		DefaultConfig: "configs/system.yaml",
		Load:          syscfg.Load,
		ApplyEnv:      func(c *syscfg.Config, l func(string) string) { c.ApplyEnv(l) },
		Check:         func(c *syscfg.Config) error { return c.Check() },
		Describe: func(c syscfg.Config) (string, string, string) {
			return c.Name, c.Log.Level, c.Log.Format
		},
		Start: start,
	})
}

func start(ctx context.Context, logger *slog.Logger, cfg syscfg.Config) (*rpcboot.Runtime, error) {
	svc, relayer, cleanup, err := buildService(cfg, logger)
	if err != nil {
		return nil, err
	}
	return &rpcboot.Runtime{
		Name: cfg.Name, ListenOn: cfg.ListenOn, Timeout: cfg.Timeout,
		EtcdHosts: cfg.Etcd.Hosts, EtcdKey: cfg.Etcd.Key,
		Register: func(gs *grpc.Server) { syspb.RegisterSystemServer(gs, svc) },
		Background: func(ctx context.Context) {
			go outbox.RunRelay(ctx, relayer, cfg.Outbox.RelayInterval, logger)
			go outbox.RunRelayerRetention(ctx, relayer, cfg.Outbox.Retention, logger)
			consumeLoop(ctx, cfg, svc, logger)
		},
		Cleanup: cleanup,
	}, nil
}

func buildService(cfg syscfg.Config, logger *slog.Logger) (*logic.Service, *outbox.Relayer, func(), error) {
	priv, err := jwtx.LoadPrivateKeyPEM(cfg.JWT.PrivateKeyPath)
	if err != nil {
		return nil, nil, nil, err
	}
	db, sqlDB, err := rpcboot.OpenMySQL(cfg.MySQL.DataSource)
	if err != nil {
		return nil, nil, nil, err
	}
	rdb := redis.NewClient(&redis.Options{Addr: cfg.Redis.Addr, Password: cfg.Redis.Password, DB: cfg.Redis.DB})
	authCli, err := authclient.New(cfg.AuthRPC.Endpoints, cfg.AuthRPC.Timeout)
	if err != nil {
		return nil, nil, nil, err
	}
	userCli, err := userclient.New(cfg.UserRPC.Endpoints, cfg.UserRPC.Timeout)
	if err != nil {
		return nil, nil, nil, err
	}
	groupCli, err := groupclient.New(cfg.GroupRPC.Endpoints, cfg.GroupRPC.Timeout)
	if err != nil {
		return nil, nil, nil, err
	}
	loc := time.Local
	if cfg.Stat.Timezone != "" {
		if l, err := time.LoadLocation(cfg.Stat.Timezone); err == nil {
			loc = l
		}
	}
	dedup := logic.NewRedisDedup(rdb)
	svc, err := logic.New(logic.Options{
		Store: model.NewGormStore(db), Auth: authCli, Users: userCli, Groups: groupCli,
		Dedup: dedup, Active: dedup, PrivateKey: priv, AdminToken: cfg.Admin.Token,
		AdminTTL: cfg.JWT.AdminTokenTTL, Location: loc, Logger: logger, MaxRangeDays: cfg.Stat.MaxRangeDays,
	})
	if err != nil {
		_ = authCli.Close()
		_ = userCli.Close()
		_ = groupCli.Close()
		_ = rdb.Close()
		_ = sqlDB.Close()
		return nil, nil, nil, err
	}
	producer := kafka.NewProducer(cfg.Kafka.Brokers)
	relayer := &outbox.Relayer{
		DB: db, Sender: producer, BatchSize: cfg.Outbox.RelayBatch,
		MaxRetry: cfg.Outbox.MaxRetry, DLQTopic: cfg.Kafka.DLQTopic, Logger: logger, Now: time.Now,
	}
	cleanup := func() {
		_ = producer.Close()
		_ = authCli.Close()
		_ = userCli.Close()
		_ = groupCli.Close()
		_ = rdb.Close()
		_ = sqlDB.Close()
	}
	return svc, relayer, cleanup, nil
}

func consumeLoop(ctx context.Context, cfg syscfg.Config, svc *logic.Service, logger *slog.Logger) {
	consumer := kafka.NewConsumer(cfg.Kafka.Brokers, cfg.Kafka.Group, cfg.Kafka.Topics)
	defer func() { _ = consumer.Close() }()
	dlq := kafka.NewProducer(cfg.Kafka.Brokers)
	defer func() { _ = dlq.Close() }()
	opts := kafka.LoopOptions{Wait: cfg.Kafka.ConsumeWait, DLQ: dlq, DLQTopic: cfg.Kafka.DLQTopic}
	kafka.ConsumeLoop(ctx, consumer, opts, logger, "system stat", svc.ConsumeRaw)
}
