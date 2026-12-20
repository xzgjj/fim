package rpcboot

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"time"

	"github.com/zeromicro/go-zero/core/discov"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"

	"fim/pkg/lifecycle"
	"fim/pkg/logging"
	"fim/pkg/observability"
	"fim/pkg/rpccodec"
)

// Runtime is the server definition returned by a Runner's Start callback.
type Runtime struct {
	Name       string
	ListenOn   string
	Timeout    int64
	EtcdHosts  []string
	EtcdKey    string
	Register   func(*grpc.Server)
	Background func(ctx context.Context)
	Cleanup    func()
}

// Runner wires config loading, logging, background jobs and the zRPC server
// for management-plane services (fim-log, fim-system).
type Runner[T any] struct {
	DefaultConfig string
	Load          func(path string) (T, error)
	ApplyEnv      func(cfg *T, lookup func(string) string)
	Check         func(cfg *T) error
	Describe      func(cfg T) (name, logLevel, logFormat string)
	Start         func(ctx context.Context, logger *slog.Logger, cfg T) (*Runtime, error)
}

// Run loads the config, starts background work and blocks serving RPCs.
func Run[T any](r Runner[T]) {
	configPath := flag.String("f", os.Getenv("FIM_CONFIG"), "config yaml path")
	flag.Parse()
	path := *configPath
	if path == "" {
		path = r.DefaultConfig
	}
	cfg, err := r.Load(path)
	if err != nil {
		panic(err)
	}
	r.ApplyEnv(&cfg, os.Getenv)
	if err := r.Check(&cfg); err != nil {
		panic(err)
	}
	name, level, format := r.Describe(cfg)
	logger, logCloser := logging.NewService(name, level, format)
	defer func() { _ = logCloser.Close() }()
	stopMetrics := observability.StartFromEnv(logger)
	defer stopMetrics()
	logx.Disable()

	rt, err := r.Start(context.Background(), logger, cfg)
	if err != nil {
		logger.Error("service init failed", slog.Any("error", err))
		os.Exit(1)
	}
	if rt.Cleanup != nil {
		defer rt.Cleanup()
	}
	bg := lifecycle.New(context.Background(), logger)
	if rt.Background != nil {
		bg.Go("background", rt.Background)
	}
	defer bg.Stop(5 * time.Second)

	srv, err := zrpc.NewServer(zrpc.RpcServerConf{
		ServiceConf: service.ServiceConf{Name: rt.Name, Log: logx.LogConf{Mode: "console", Level: "error"}},
		ListenOn:    rt.ListenOn,
		Timeout:     rt.Timeout,
		Etcd:        discov.EtcdConf{Hosts: rt.EtcdHosts, Key: rt.EtcdKey},
		Middlewares: zrpc.ServerMiddlewaresConf{Trace: false, Recover: true, Stat: false, Prometheus: false, Breaker: false},
	}, rt.Register)
	if err != nil {
		logger.Error("rpc server init failed", slog.Any("error", err))
		os.Exit(1)
	}
	srv.AddOptions(rpccodec.ServerOptions()...)
	srv.AddUnaryInterceptors(observability.UnaryServerInterceptor(rt.Name))
	logger.Info("rpc listening", slog.String("service", rt.Name), slog.String("listenOn", rt.ListenOn))
	srv.Start()
}
