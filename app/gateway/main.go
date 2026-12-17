// Command fim-gateway is the FIM HTTP/WebSocket entry point.
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"

	"github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/proc"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/rest"

	authclient "fim/app/auth/rpc/client"
	gatewaycfg "fim/app/gateway/config"
	"fim/app/gateway/hub"
	"fim/app/gateway/server"
	userclient "fim/app/user/rpc/client"
	"fim/pkg/jwtx"
	"fim/pkg/logging"
	"fim/pkg/ratelimit"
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

func buildApp(cfg gatewaycfg.Config, logger *slog.Logger) (*server.App, *hub.Hub, func(), error) {
	pub, err := jwtx.LoadPublicKeyPEM(cfg.JWT.PublicKeyPath)
	if err != nil {
		return nil, nil, nil, err
	}
	rdb := redis.NewClient(&redis.Options{Addr: cfg.Redis.Addr, Password: cfg.Redis.Password, DB: cfg.Redis.DB})
	authCli, err := authclient.New(cfg.AuthRPC.Endpoints, cfg.AuthRPC.Timeout)
	if err != nil {
		_ = rdb.Close()
		return nil, nil, nil, err
	}
	userCli, err := userclient.New(cfg.UserRPC.Endpoints, cfg.UserRPC.Timeout)
	if err != nil {
		_ = authCli.Close()
		_ = rdb.Close()
		return nil, nil, nil, err
	}
	limiter := ratelimit.New(rdb, cfg.Rules(), logger, nil)
	wsHub, err := hub.New(hub.Options{
		Config: cfg.WS, Redis: rdb, Limiter: limiter, Logger: logger,
		AllowedOrigins: cfg.HTTP.AllowOrigins,
	})
	if err != nil {
		_ = userCli.Close()
		_ = authCli.Close()
		_ = rdb.Close()
		return nil, nil, nil, err
	}
	app, err := server.New(server.Options{
		Config: cfg, Redis: rdb, Auth: authCli, Users: userCli,
		PublicKey: pub, Logger: logger, Limiter: limiter, WSHandler: wsHub,
	})
	if err != nil {
		_ = userCli.Close()
		_ = authCli.Close()
		_ = rdb.Close()
		return nil, nil, nil, err
	}
	cleanup := func() {
		_ = userCli.Close()
		_ = authCli.Close()
		_ = rdb.Close()
	}
	return app, wsHub, cleanup, nil
}
