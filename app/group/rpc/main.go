// Command fim-group exposes the FIM group social gRPC service (spec3-2).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"log/slog"
	"os"
	"time"

	"google.golang.org/grpc"

	convclient "fim/app/conversation/rpc/client"
	convpb "fim/app/conversation/rpc/pb"
	groupcfg "fim/app/group/rpc/config"
	"fim/app/group/rpc/logic"
	"fim/app/group/rpc/model"
	groupb "fim/app/group/rpc/pb"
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
	configPath := flag.String("f", os.Getenv("FIM_CONFIG"), "group config yaml path")
	flag.Parse()
	if *configPath == "" {
		*configPath = "configs/group.yaml"
	}
	cfg, err := groupcfg.Load(*configPath)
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
		logger.Error("group init failed", slog.Any("error", err))
		os.Exit(1)
	}
	defer cleanup()

	bg := lifecycle.New(context.Background(), logger)
	defer bg.Stop(5 * time.Second)
	bg.Go("outbox relay", func(ctx context.Context) { outbox.RunRelay(ctx, relayer, cfg.Outbox.RelayInterval, logger) })
	bg.Go("outbox retention", func(ctx context.Context) { outbox.RunRelayerRetention(ctx, relayer, cfg.Outbox.Retention, logger) })
	bg.Go("config refresh", func(ctx context.Context) { runConfigRefresh(ctx, cfg, svc, logger) })

	srv, err := rpcboot.NewServer(rpcboot.ServerConfig{
		Name: cfg.Name, ListenOn: cfg.ListenOn, Timeout: cfg.Timeout,
		EtcdHosts: cfg.Etcd.Hosts, EtcdKey: cfg.Etcd.Key,
	}, func(gs *grpc.Server) {
		groupb.RegisterGroupServer(gs, svc)
	})
	if err != nil {
		logger.Error("group server init failed", slog.Any("error", err))
		os.Exit(1)
	}
	logger.Info("group listening", slog.String("listenOn", cfg.ListenOn), slog.String("name", cfg.Name))
	srv.Start()
}

type userAdapter struct{ c *userclient.Client }

func (a userAdapter) GetUsers(ctx context.Context, ids []int64) ([]logic.UserInfo, error) {
	resp, err := a.c.GetUsers(ctx, &userpb.GetUsersReq{UserIDs: ids})
	if err != nil {
		return nil, err
	}
	out := make([]logic.UserInfo, 0, len(resp.Users))
	for _, u := range resp.Users {
		out = append(out, logic.UserInfo{
			UserID: u.UserID, Account: u.Account, Nickname: u.Nickname,
			AvatarFileID: u.AvatarFileID, Status: u.Status,
		})
	}
	return out, nil
}

func (a userAdapter) IsBlockedBatch(ctx context.Context, aID int64, others []int64) (map[int64]bool, error) {
	resp, err := a.c.IsBlockedBatch(ctx, &userpb.IsBlockedBatchReq{UserID: aID, OtherIDs: others})
	if err != nil {
		return nil, err
	}
	out := make(map[int64]bool, len(resp.BlockedIDs))
	for _, id := range resp.BlockedIDs {
		out[id] = true
	}
	return out, nil
}

func (a userAdapter) IsBlocked(ctx context.Context, aID, bID int64) (bool, error) {
	resp, err := a.c.IsBlocked(ctx, &userpb.IsBlockedReq{UserID: aID, OtherID: bID})
	if err != nil {
		return false, err
	}
	return resp.Blocked, nil
}

type convAdapter struct{ c *convclient.Client }

func (a convAdapter) CreateGroupConversation(ctx context.Context, groupID int64, memberIDs []int64) (int64, error) {
	resp, err := a.c.CreateGroupConversation(ctx, &convpb.CreateGroupConversationReq{GroupID: groupID, MemberIDs: memberIDs})
	if err != nil {
		return 0, err
	}
	return resp.ConversationID, nil
}

func (a convAdapter) DisbandGroupConversation(ctx context.Context, groupID int64) error {
	_, err := a.c.DisbandGroupConversation(ctx, &convpb.DisbandGroupConversationReq{GroupID: groupID})
	return err
}

func runConfigRefresh(ctx context.Context, cfg groupcfg.Config, svc *logic.Service, logger *slog.Logger) {
	if len(cfg.SystemRPC.Endpoints) == 0 {
		return
	}
	client, err := systemclient.New(cfg.SystemRPC.Endpoints, cfg.SystemRPC.Timeout)
	if err != nil {
		logger.Warn("config refresh client init failed", slog.Any("error", err))
		return
	}
	defer func() { _ = client.Close() }()
	fallback := cfg.Group.MaxMember
	watcher := hotconfig.Watcher{
		Fetcher:  systemclient.ConfigFetcher{Client: client, Token: cfg.Admin.Token},
		Keys:     []string{"group.max_member"},
		Interval: cfg.Config.RefreshInterval,
		Logger:   logger,
		Apply: func(values map[string]json.RawMessage) {
			limit := fallback
			if raw, ok := values["group.max_member"]; ok {
				if n, ok := hotconfig.PositiveInt(raw); ok && n <= 10000 {
					limit = n
				}
			}
			svc.SetMaxMember(limit)
		},
	}
	watcher.Run(ctx)
}

func buildService(cfg groupcfg.Config, logger *slog.Logger) (*logic.Service, *outbox.Relayer, func(), error) {
	if err := idgen.InitDefault(cfg.NodeID); err != nil {
		return nil, nil, nil, err
	}
	closer := &rpcboot.Closer{}
	ok := false
	defer func() {
		if !ok {
			closer.Close()
		}
	}()
	db, sqlDB, err := rpcboot.OpenMySQL(cfg.MySQL.DataSource)
	if err != nil {
		return nil, nil, nil, err
	}
	closer.Add(func() { _ = sqlDB.Close() })
	userCli, err := userclient.New(cfg.UserRPC.Endpoints, cfg.UserRPC.Timeout)
	if err != nil {
		return nil, nil, nil, err
	}
	closer.Add(func() { _ = userCli.Close() })
	convCli, err := convclient.New(cfg.ConvRPC.Endpoints, cfg.ConvRPC.Timeout)
	if err != nil {
		return nil, nil, nil, err
	}
	closer.Add(func() { _ = convCli.Close() })
	producer := kafka.NewProducer(cfg.Kafka.Brokers)
	closer.Add(func() { _ = producer.Close() })
	svc, err := logic.New(logic.Options{
		Store: model.NewGormStore(db), Users: userAdapter{c: userCli}, Conv: convAdapter{c: convCli},
		IDs: idgen.NextID, Now: time.Now,
		Limits: logic.Limits{
			MaxMember: cfg.Group.MaxMember, MuteMaxMinutes: cfg.Group.MuteMaxMinutes,
			BroadcastThreshold: cfg.Group.BroadcastThreshold, NoticeMaxLen: cfg.Group.NoticeMaxLen,
			NameMaxLen: cfg.Group.NameMaxLen, ApplyMessageMax: cfg.Group.ApplyMessageMax,
			SearchMax: cfg.Group.SearchMax, PageMax: cfg.Group.PageMax,
		},
		Producer: "group", AdminToken: cfg.Admin.Token, Logger: logger,
	})
	if err != nil {
		return nil, nil, nil, err
	}
	relayer := &outbox.Relayer{
		DB: db, Sender: producer, BatchSize: cfg.Outbox.RelayBatch,
		MaxRetry: cfg.Outbox.MaxRetry, DLQTopic: cfg.Kafka.DLQTopic, Logger: logger, Now: time.Now,
	}
	ok = true
	return svc, relayer, closer.Func(), nil
}
