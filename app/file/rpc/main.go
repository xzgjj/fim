// Command fim-file exposes the FIM private file service (spec4-1).
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"time"

	"google.golang.org/grpc"

	convclient "fim/app/conversation/rpc/client"
	convpb "fim/app/conversation/rpc/pb"
	filecfg "fim/app/file/rpc/config"
	"fim/app/file/rpc/logic"
	"fim/app/file/rpc/model"
	filepb "fim/app/file/rpc/pb"
	"fim/pkg/idgen"
	"fim/pkg/kafka"
	"fim/pkg/lifecycle"
	"fim/pkg/logging"
	"fim/pkg/oss"
	"fim/pkg/outbox"
	"fim/pkg/rpcboot"
)

func main() {
	configPath := flag.String("f", os.Getenv("FIM_CONFIG"), "file config yaml path")
	flag.Parse()
	if *configPath == "" {
		*configPath = "configs/file.yaml"
	}
	cfg, err := filecfg.Load(*configPath)
	if err != nil {
		panic(err)
	}
	cfg.ApplyEnv(os.Getenv)
	if err := cfg.Check(); err != nil {
		panic(err)
	}
	logger, logCloser := logging.NewService(cfg.Name, cfg.Log.Level, cfg.Log.Format)
	defer func() { _ = logCloser.Close() }()

	svc, relayer, cleanup, err := buildService(cfg, logger)
	if err != nil {
		logger.Error("file init failed", slog.Any("error", err))
		os.Exit(1)
	}
	defer cleanup()

	bg := lifecycle.New(context.Background(), logger)
	defer bg.Stop(5 * time.Second)
	bg.Go("outbox relay", func(ctx context.Context) { outbox.RunRelay(ctx, relayer, cfg.Outbox.RelayInterval, logger) })
	bg.Go("outbox retention", func(ctx context.Context) { outbox.RunRelayerRetention(ctx, relayer, cfg.Outbox.Retention, logger) })
	bg.Go("file cleanup", func(ctx context.Context) { svc.RunCleanup(ctx, cfg.File.CleanupInterval) })

	srv, err := rpcboot.NewServer(rpcboot.ServerConfig{
		Name: cfg.Name, ListenOn: cfg.ListenOn, Timeout: cfg.Timeout,
		EtcdHosts: cfg.Etcd.Hosts, EtcdKey: cfg.Etcd.Key,
	}, func(gs *grpc.Server) {
		filepb.RegisterFileServer(gs, svc)
	})
	if err != nil {
		logger.Error("file server init failed", slog.Any("error", err))
		os.Exit(1)
	}
	logger.Info("file listening", slog.String("listenOn", cfg.ListenOn), slog.String("name", cfg.Name))
	srv.Start()
}

type convAdapter struct{ c *convclient.Client }

func (a convAdapter) CanAccessFile(ctx context.Context, req *convpb.CanAccessFileReq) (*convpb.CanAccessFileResp, error) {
	return a.c.CanAccessFile(ctx, req)
}

func (a convAdapter) IsFileReferenced(ctx context.Context, req *convpb.IsFileReferencedReq) (*convpb.IsFileReferencedResp, error) {
	return a.c.IsFileReferenced(ctx, req)
}

func buildService(cfg filecfg.Config, logger *slog.Logger) (*logic.Service, *outbox.Relayer, func(), error) {
	if err := idgen.InitDefault(cfg.NodeID); err != nil {
		return nil, nil, nil, err
	}
	db, sqlDB, err := rpcboot.OpenMySQL(cfg.MySQL.DataSource)
	if err != nil {
		return nil, nil, nil, err
	}
	convCli, err := convclient.New(cfg.ConversationRPC.Endpoints, cfg.ConversationRPC.Timeout)
	if err != nil {
		_ = sqlDB.Close()
		return nil, nil, nil, err
	}
	endpoint := cfg.OSS.Endpoint
	if cfg.OSS.UseSSL && !isHTTPURL(endpoint) {
		endpoint = "https://" + endpoint
	} else if !isHTTPURL(endpoint) {
		endpoint = "http://" + endpoint
	}
	maxPutBytes := cfg.File.MaxSize
	if cfg.File.VideoMaxSize > maxPutBytes {
		maxPutBytes = cfg.File.VideoMaxSize
	}
	store, err := oss.NewS3(oss.S3Config{
		Endpoint: endpoint, AccessKey: cfg.OSS.AccessKey, SecretKey: cfg.OSS.SecretKey, Region: cfg.OSS.Region,
		MaxPutBytes: maxPutBytes,
	})
	if err != nil {
		_ = convCli.Close()
		_ = sqlDB.Close()
		return nil, nil, nil, err
	}
	ensureCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	err = store.EnsureBucket(ensureCtx, cfg.File.Bucket)
	cancel()
	if err != nil {
		_ = convCli.Close()
		_ = sqlDB.Close()
		return nil, nil, nil, err
	}
	producer := kafka.NewProducer(cfg.Kafka.Brokers)
	svc, err := logic.New(logic.Options{
		Store: model.NewGormStore(db), OSS: store, Conv: convAdapter{c: convCli},
		IDs: idgen.NextID, Now: time.Now, Config: cfg.File, Logger: logger,
	})
	if err != nil {
		_ = producer.Close()
		_ = convCli.Close()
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
		_ = convCli.Close()
		_ = sqlDB.Close()
	}
	return svc, relayer, cleanup, nil
}

func isHTTPURL(s string) bool {
	return len(s) >= 7 && (s[:7] == "http://" || (len(s) >= 8 && s[:8] == "https://"))
}
