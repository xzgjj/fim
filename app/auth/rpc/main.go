// Command fim-auth exposes the FIM account & auth gRPC service (go-zero zRPC).
package main

import (
	"context"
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
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/gorm"
	glog "gorm.io/gorm/logger"

	authcfg "fim/app/auth/rpc/config"
	"fim/app/auth/rpc/logic"
	"fim/app/auth/rpc/model"
	authpb "fim/app/auth/rpc/pb"
	userclient "fim/app/user/rpc/client"
	"fim/pkg/idgen"
	"fim/pkg/jwtx"
	"fim/pkg/logging"
	"fim/pkg/rpccodec"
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
	logger := logging.New(cfg.Log.Level, cfg.Log.Format)
	logx.Disable()

	svc, cleanup, err := buildService(cfg, logger)
	if err != nil {
		logger.Error("auth init failed", slog.Any("error", err))
		os.Exit(1)
	}
	defer cleanup()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go cleanupLoop(ctx, svc, cfg.Auth.CleanupInterval, logger)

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
		authpb.RegisterAuthServer(gs, svc)
	})
	if err != nil {
		logger.Error("auth server init failed", slog.Any("error", err))
		os.Exit(1)
	}
	srv.AddOptions(rpccodec.ServerOptions()...)
	logger.Info("auth listening", slog.String("listenOn", cfg.ListenOn), slog.String("name", cfg.Name))
	srv.Start()
}

func buildService(cfg authcfg.Config, logger *slog.Logger) (*logic.Service, func(), error) {
	if err := idgen.InitDefault(cfg.NodeID); err != nil {
		return nil, nil, err
	}
	privateKey, err := jwtx.LoadPrivateKeyPEM(cfg.JWT.PrivateKeyPath)
	if err != nil {
		return nil, nil, err
	}
	db, err := gorm.Open(gormmysql.Open(cfg.MySQL.DataSource), &gorm.Config{Logger: glog.Default.LogMode(glog.Silent)})
	if err != nil {
		return nil, nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, nil, err
	}
	rdb := redis.NewClient(&redis.Options{Addr: cfg.Redis.Addr, Password: cfg.Redis.Password, DB: cfg.Redis.DB})
	users, err := userclient.New(cfg.UserRPC.Endpoints, cfg.UserRPC.Timeout)
	if err != nil {
		_ = sqlDB.Close()
		_ = rdb.Close()
		return nil, nil, err
	}
	validator, err := validate.New(cfg.Rules())
	if err != nil {
		_ = sqlDB.Close()
		_ = rdb.Close()
		return nil, nil, err
	}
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
		_ = sqlDB.Close()
		_ = rdb.Close()
		return nil, nil, err
	}
	cleanup := func() {
		_ = users.Close()
		_ = rdb.Close()
		_ = sqlDB.Close()
	}
	return svc, cleanup, nil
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
		}
	}
}
