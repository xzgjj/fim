// Command fim-auth exposes the FIM account & auth gRPC service (go-zero zRPC).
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

	authcfg "fim/app/auth/rpc/config"
	"fim/app/auth/rpc/logic"
	"fim/app/auth/rpc/model"
	authpb "fim/app/auth/rpc/pb"
	userclient "fim/app/user/rpc/client"
	"fim/pkg/idgen"
	"fim/pkg/jwtx"
	"fim/pkg/kafka"
	"fim/pkg/lifecycle"
	"fim/pkg/logging"
	"fim/pkg/outbox"
	"fim/pkg/rpcboot"
	"fim/pkg/validate"
)

func main() {
	configPath := flag.String("f", os.Getenv("FIM_CONFIG"), "auth config yaml path")
	flag.Parse()
	if *configPath == "" {
		*configPath = "configs/auth.yaml"
	}
	cfg, err := authcfg.Load(*configPath)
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
		logger.Error("auth init failed", slog.Any("error", err))
		os.Exit(1)
	}
	defer cleanup()

	bg := lifecycle.New(context.Background(), logger)
	defer bg.Stop(5 * time.Second)
	bg.Go("auth cleanup", func(ctx context.Context) { cleanupLoop(ctx, svc, cfg.Auth.CleanupInterval, logger) })
	bg.Go("auth outbox relay", func(ctx context.Context) {
		outbox.RunRelay(ctx, relayer, cfg.Outbox.RelayInterval, logger)
	})
	bg.Go("auth outbox retention", func(ctx context.Context) { outbox.RunRelayerRetention(ctx, relayer, cfg.Outbox.Retention, logger) })
	bg.Go("auth outbox monitor", func(ctx context.Context) {
		outbox.RunMonitor(ctx, relayer.DB, cfg.Auth.CleanupInterval, outbox.Thresholds{
			MaxPending: cfg.Outbox.AlertPending, MaxOldestAge: cfg.Outbox.AlertOldest,
		}, logger)
	})

	srv, err := rpcboot.NewServer(rpcboot.ServerConfig{
		Name: cfg.Name, ListenOn: cfg.ListenOn, Timeout: cfg.Timeout,
		EtcdHosts: cfg.Etcd.Hosts, EtcdKey: cfg.Etcd.Key,
	}, func(gs *grpc.Server) {
		authpb.RegisterAuthServer(gs, svc)
	})
	if err != nil {
		logger.Error("auth server init failed", slog.Any("error", err))
		os.Exit(1)
	}
	logger.Info("auth listening", slog.String("listenOn", cfg.ListenOn), slog.String("name", cfg.Name))
	srv.Start()
}

func buildService(cfg authcfg.Config, logger *slog.Logger) (*logic.Service, *outbox.Relayer, func(), error) {
	if err := idgen.InitDefault(cfg.NodeID); err != nil {
		return nil, nil, nil, err
	}
	privateKey, err := jwtx.LoadPrivateKeyPEM(cfg.JWT.PrivateKeyPath)
	if err != nil {
		return nil, nil, nil, err
	}
	db, sqlDB, err := rpcboot.OpenMySQL(cfg.MySQL.DataSource)
	if err != nil {
		return nil, nil, nil, err
	}
	rdb := redis.NewClient(&redis.Options{Addr: cfg.Redis.Addr, Password: cfg.Redis.Password, DB: cfg.Redis.DB})
	users, err := userclient.New(cfg.UserRPC.Endpoints, cfg.UserRPC.Timeout)
	if err != nil {
		_ = rdb.Close()
		_ = sqlDB.Close()
		return nil, nil, nil, err
	}
	validator, err := validate.New(cfg.Rules())
	if err != nil {
		_ = users.Close()
		_ = rdb.Close()
		_ = sqlDB.Close()
		return nil, nil, nil, err
	}
	producer := kafka.NewProducer(cfg.Kafka.Brokers)
	svc, err := logic.New(logic.Options{
		Store:           model.NewGormStore(db),
		Cache:           &logic.RedisCache{RDB: rdb},
		Users:           users,
		PrivateKey:      privateKey,
		AccessTokenTTL:  cfg.JWT.AccessTokenTTL,
		RefreshTokenTTL: cfg.JWT.RefreshTokenTTL,
		WSTicketTTL:     cfg.Auth.WSTicketTTL,
		PendingTTL:      cfg.Auth.PendingTTL,
		BcryptCost:      cfg.Auth.BcryptCost,
		Producer:        cfg.Auth.Producer,
		SessionCacheTTL: cfg.Auth.SessionCacheTTL,
		Validator:       validator,
		IDs:             idgen.NextID,
		Now:             time.Now,
		Logger:          logger,
	})
	if err != nil {
		_ = producer.Close()
		_ = users.Close()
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
		_ = users.Close()
		_ = rdb.Close()
		_ = sqlDB.Close()
	}
	return svc, relayer, cleanup, nil
}

func cleanupLoop(ctx context.Context, svc *logic.Service, interval time.Duration, logger *slog.Logger) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			removed, err := svc.CleanupPending(ctx)
			if err != nil {
				logger.Warn("pending account cleanup failed", slog.Any("error", err))
			} else if removed > 0 {
				logger.Info("pending accounts cleaned", slog.Int("count", removed))
			}
			sessions, err := svc.CleanupSessions(ctx)
			if err != nil {
				logger.Warn("session cleanup failed", slog.Any("error", err))
			} else if sessions > 0 {
				logger.Info("sessions cleaned", slog.Int("count", sessions))
			}
		}
	}
}
