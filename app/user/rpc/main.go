// Command fim-user exposes the FIM user profile gRPC service (go-zero zRPC).
package main

import (
	"flag"
	"log/slog"
	"os"

	"github.com/zeromicro/go-zero/core/discov"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/gorm"
	glog "gorm.io/gorm/logger"

	usercfg "fim/app/user/rpc/config"
	"fim/app/user/rpc/logic"
	"fim/app/user/rpc/model"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/logging"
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

	svc, cleanup, err := buildService(cfg, logger)
	if err != nil {
		logger.Error("user init failed", slog.Any("error", err))
		os.Exit(1)
	}
	defer cleanup()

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
	logger.Info("user listening", slog.String("listenOn", cfg.ListenOn), slog.String("name", cfg.Name))
	srv.Start()
}

func buildService(cfg usercfg.Config, logger *slog.Logger) (*logic.Service, func(), error) {
	db, err := gorm.Open(gormmysql.Open(cfg.MySQL.DataSource), &gorm.Config{Logger: glog.Default.LogMode(glog.Silent)})
	if err != nil {
		return nil, nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, nil, err
	}
	svc, err := logic.New(logic.Options{
		Store:        model.NewGormStore(db),
		NicknameMin:  cfg.User.NicknameMin,
		NicknameMax:  cfg.User.NicknameMax,
		SignatureMax: cfg.User.SignatureMax,
		AvatarMax:    cfg.User.AvatarFileIDMax,
		Logger:       logger,
	})
	if err != nil {
		_ = sqlDB.Close()
		return nil, nil, err
	}
	return svc, func() { _ = sqlDB.Close() }, nil
}
