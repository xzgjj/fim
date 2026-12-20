// Command fim-conversation exposes the FIM conversation & message gRPC service (go-zero zRPC).
package main

import (
	"context"
	"encoding/json"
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
	groupclient "fim/app/group/rpc/client"
	grouppb "fim/app/group/rpc/pb"
	systemclient "fim/app/system/rpc/client"
	userclient "fim/app/user/rpc/client"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/hotconfig"
	"fim/pkg/idgen"
	"fim/pkg/kafka"
	"fim/pkg/lifecycle"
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

	bg := lifecycle.New(context.Background(), logger)
	defer bg.Stop(5 * time.Second)
	bg.Go("outbox relay", func(ctx context.Context) { logic.RunRelay(ctx, relayer, cfg.Outbox.RelayInterval, logger) })
	bg.Go("outbox retention", func(ctx context.Context) { outbox.RunRelayerRetention(ctx, relayer, cfg.Outbox.Retention, logger) })
	bg.Go("group event consumer", func(ctx context.Context) { consumeGroupLoop(ctx, cfg, svc, logger) })
	bg.Go("config refresh", func(ctx context.Context) { runConfigRefresh(ctx, cfg, svc, logger) })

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
	var groups logic.GroupClient
	var blocks logic.BlockChecker
	var leaver logic.GroupLeaver
	if len(cfg.GroupRPC.Endpoints) > 0 {
		groupCli, gErr := groupclient.New(cfg.GroupRPC.Endpoints, cfg.GroupRPC.Timeout)
		if gErr != nil {
			_ = producer.Close()
			closeUsers(users)
			_ = rdb.Close()
			_ = sqlDB.Close()
			return nil, nil, nil, gErr
		}
		ga := groupAdapter{c: groupCli}
		groups, leaver = ga, ga
		_ = gErr
	}
	if uc, ok := users.(*userclient.Client); ok {
		blocks = blockAdapter{c: uc}
	}
	svc, err := logic.New(logic.Options{
		Store: model.NewGormStore(db),
		Cache: &logic.RedisCache{RDB: rdb, TTL: cfg.Conv.CacheTTL},
		Redis: rdb, DedupTTL: cfg.Kafka.DedupTTL,
		Users: users, Groups: groups, Leaver: leaver, Blocks: blocks,
		IDs: idgen.NextID, Now: time.Now,
		Limits: logic.Limits{
			TextMaxLen:      cfg.Conv.TextMaxLen,
			HistoryPageSize: cfg.Conv.HistoryPageSize,
			HistoryPageMax:  cfg.Conv.HistoryPageMax,
			SyncMaxConvs:    cfg.Conv.SyncMaxConvs,
			SyncMaxPerConv:  cfg.Conv.SyncMaxPerConv,
			RecallWindow:    cfg.Conv.RecallWindow,
			EditWindow:      cfg.Conv.EditWindow,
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

func runConfigRefresh(ctx context.Context, cfg convcfg.Config, svc *logic.Service, logger *slog.Logger) {
	if len(cfg.SystemRPC.Endpoints) == 0 {
		return
	}
	client, err := systemclient.New(cfg.SystemRPC.Endpoints, cfg.SystemRPC.Timeout)
	if err != nil {
		logger.Warn("config refresh client init failed", slog.Any("error", err))
		return
	}
	defer func() { _ = client.Close() }()
	fallback := cfg.Conv.RecallWindow
	watcher := hotconfig.Watcher{
		Fetcher:  systemclient.ConfigFetcher{Client: client, Token: cfg.Admin.Token},
		Keys:     []string{"conv.recall_window"},
		Interval: cfg.Config.RefreshInterval,
		Logger:   logger,
		Apply: func(values map[string]json.RawMessage) {
			window := fallback
			if raw, ok := values["conv.recall_window"]; ok {
				if sec, ok := hotconfig.PositiveInt64(raw); ok && sec <= 7*24*3600 {
					window = time.Duration(sec) * time.Second
				}
			}
			svc.SetRecallWindow(window)
		},
	}
	watcher.Run(ctx)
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

type groupAdapter struct{ c *groupclient.Client }

func (a groupAdapter) CheckSendPermission(ctx context.Context, groupID, userID int64) error {
	_, err := a.c.CheckSendPermission(ctx, &grouppb.CheckSendPermissionReq{
		GroupID: groupID, UserID: userID, NowMs: time.Now().UnixMilli(),
	})
	return err
}

func (a groupAdapter) LeaveGroup(ctx context.Context, groupID, userID int64) error {
	_, err := a.c.LeaveGroup(ctx, &grouppb.LeaveGroupReq{GroupID: groupID, UserID: userID})
	return err
}

type blockAdapter struct{ c *userclient.Client }

func (a blockAdapter) IsBlocked(ctx context.Context, userID, otherID int64) (bool, error) {
	resp, err := a.c.IsBlocked(ctx, &userpb.IsBlockedReq{UserID: userID, OtherID: otherID})
	if err != nil {
		return false, err
	}
	return resp.Blocked, nil
}

func consumeGroupLoop(ctx context.Context, cfg convcfg.Config, svc *logic.Service, logger *slog.Logger) {
	if len(cfg.Kafka.Brokers) == 0 || cfg.Kafka.GroupTopic == "" {
		return
	}
	group := cfg.Kafka.Group
	if group == "" {
		group = "conversation-service"
	}
	consumer := kafka.NewConsumer(cfg.Kafka.Brokers, group, []string{cfg.Kafka.GroupTopic})
	defer func() { _ = consumer.Close() }()
	dlq := kafka.NewProducer(cfg.Kafka.Brokers)
	defer func() { _ = dlq.Close() }()
	opts := kafka.LoopOptions{Wait: cfg.Kafka.ConsumeWait, DLQ: dlq, DLQTopic: cfg.Kafka.DLQTopic}
	kafka.ConsumeLoop(ctx, consumer, opts, logger, "conversation group event", svc.ConsumeGroupEvent)
}
