// Package rpcboot holds the shared zRPC/MySQL bootstrap used by FIM services.
package rpcboot

import (
	"database/sql"
	"errors"

	"github.com/zeromicro/go-zero/core/discov"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/gorm"
	glog "gorm.io/gorm/logger"

	"fim/pkg/observability"
	"fim/pkg/rpccodec"
)

// ServerConfig describes a zRPC server built from service config fields.
type ServerConfig struct {
	Name      string
	ListenOn  string
	Timeout   int64
	EtcdHosts []string
	EtcdKey   string
}

// NewServer builds a zRPC server with FIM's JSON codec and minimal middleware.
func NewServer(cfg ServerConfig, register func(*grpc.Server)) (*zrpc.RpcServer, error) {
	if cfg.ListenOn == "" || cfg.Name == "" {
		return nil, errors.New("rpcboot: name and listenOn are required")
	}
	if register == nil {
		return nil, errors.New("rpcboot: register func is required")
	}
	srv, err := zrpc.NewServer(zrpc.RpcServerConf{
		ServiceConf: service.ServiceConf{
			Name: cfg.Name,
			Log:  logx.LogConf{Mode: "console", Level: "error"},
		},
		ListenOn: cfg.ListenOn,
		Timeout:  cfg.Timeout,
		Etcd:     discov.EtcdConf{Hosts: cfg.EtcdHosts, Key: cfg.EtcdKey},
		Middlewares: zrpc.ServerMiddlewaresConf{
			Trace: false, Recover: true, Stat: false, Prometheus: false, Breaker: false,
		},
	}, register)
	if err != nil {
		return nil, err
	}
	srv.AddOptions(rpccodec.ServerOptions()...)
	srv.AddUnaryInterceptors(observability.UnaryServerInterceptor(cfg.Name))
	observability.StartFromEnv(nil)
	return srv, nil
}

// OpenMySQL opens a GORM MySQL handle with silent logging and returns the
// underlying *sql.DB for graceful shutdown.
func OpenMySQL(dsn string) (*gorm.DB, *sql.DB, error) {
	if dsn == "" {
		return nil, nil, errors.New("rpcboot: mysql dsn is required")
	}
	db, err := gorm.Open(gormmysql.Open(dsn), &gorm.Config{Logger: glog.Default.LogMode(glog.Silent)})
	if err != nil {
		return nil, nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, nil, err
	}
	return db, sqlDB, nil
}
