// Command fim-log exposes the unified log gRPC service and Kafka consumers (spec5-1).
package main

import (
	"context"
	"log/slog"

	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc"

	logcfg "fim/app/log/rpc/config"
	"fim/app/log/rpc/logic"
	"fim/app/log/rpc/model"
	logpb "fim/app/log/rpc/pb"
	"fim/pkg/kafka"
	"fim/pkg/rpcboot"
)

func main() {
	rpcboot.Run(rpcboot.Runner[logcfg.Config]{
		DefaultConfig: "configs/log.yaml",
		Load:          logcfg.Load,
		ApplyEnv:      func(c *logcfg.Config, l func(string) string) { c.ApplyEnv(l) },
		Check:         func(c *logcfg.Config) error { return c.Check() },
		Describe: func(c logcfg.Config) (string, string, string) {
			return c.Name, c.Log.Level, c.Log.Format
		},
		Start: start,
	})
}

func start(ctx context.Context, logger *slog.Logger, cfg logcfg.Config) (*rpcboot.Runtime, error) {
	svc, cleanup, err := buildService(cfg, logger)
	if err != nil {
		return nil, err
	}
	return &rpcboot.Runtime{
		Name: cfg.Name, ListenOn: cfg.ListenOn, Timeout: cfg.Timeout,
		EtcdHosts: cfg.Etcd.Hosts, EtcdKey: cfg.Etcd.Key,
		Register: func(gs *grpc.Server) { logpb.RegisterLogServer(gs, svc) },
		Background: func(ctx context.Context) {
			go svc.RunFlusher(ctx, cfg.LogSvc.FlushInterval)
			go svc.RunCleanup(ctx, cfg.LogSvc.RetentionDays, cfg.LogSvc.CleanupInterval)
			consumeLoop(ctx, cfg, svc, logger)
		},
		Cleanup: cleanup,
	}, nil
}

func buildService(cfg logcfg.Config, logger *slog.Logger) (*logic.Service, func(), error) {
	closer := &rpcboot.Closer{}
	ok := false
	defer func() {
		if !ok {
			closer.Close()
		}
	}()
	db, sqlDB, err := rpcboot.OpenMySQL(cfg.MySQL.DataSource)
	if err != nil {
		return nil, nil, err
	}
	closer.Add(func() { _ = sqlDB.Close() })
	rdb := redis.NewClient(&redis.Options{Addr: cfg.Redis.Addr, Password: cfg.Redis.Password, DB: cfg.Redis.DB})
	closer.Add(func() { _ = rdb.Close() })
	svc, err := logic.New(logic.Options{
		Store: model.NewGormStore(db), Dedup: logic.NewRedisDedup(rdb), AdminToken: cfg.Admin.Token,
		BatchSize: cfg.LogSvc.BatchSize, DetailMaxBytes: cfg.LogSvc.DetailMaxBytes,
		DedupTTL: cfg.Kafka.DedupTTL, MaxRangeDays: cfg.LogSvc.QueryMaxRangeDays,
		QueryMaxLimit: cfg.LogSvc.QueryMaxLimit, MaxBufferRows: cfg.LogSvc.MaxBufferRows,
		MaxBufferBytes: cfg.LogSvc.MaxBufferBytes, Logger: logger,
	})
	if err != nil {
		return nil, nil, err
	}
	ok = true
	return svc, closer.Func(), nil
}
func consumeLoop(ctx context.Context, cfg logcfg.Config, svc *logic.Service, logger *slog.Logger) {
	consumer := kafka.NewConsumer(cfg.Kafka.Brokers, cfg.Kafka.Group, cfg.Kafka.Topics)
	defer func() { _ = consumer.Close() }()
	dlq := kafka.NewProducer(cfg.Kafka.Brokers)
	defer func() { _ = dlq.Close() }()
	opts := kafka.LoopOptions{Wait: cfg.Kafka.ConsumeWait, DLQ: dlq, DLQTopic: cfg.Kafka.DLQTopic}
	kafka.ConsumeLoop(ctx, consumer, opts, logger, "log event", svc.ConsumeRaw)
}
