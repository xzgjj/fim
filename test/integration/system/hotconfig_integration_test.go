//go:build integration

package system_integration_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"

	authpb "fim/app/auth/rpc/pb"
	grouppb "fim/app/group/rpc/pb"
	"fim/app/system/rpc/client"
	"fim/app/system/rpc/logic"
	"fim/app/system/rpc/model"
	syspb "fim/app/system/rpc/pb"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/adminauth"
	"fim/pkg/hotconfig"
	"fim/pkg/rpcboot"
)

// hotConfigStubClients satisfies system logic's downstream dependencies for
// config-only tests; none of these RPCs are invoked.
type hotConfigStubClients struct{}

func (hotConfigStubClients) BanAccount(context.Context, *authpb.BanAccountReq) (*authpb.BanAccountResp, error) {
	return nil, nil
}
func (hotConfigStubClients) AdminListUsers(context.Context, *userpb.AdminListUsersReq) (*userpb.AdminListUsersResp, error) {
	return nil, nil
}
func (hotConfigStubClients) AdminSetUserStatus(context.Context, *userpb.AdminSetUserStatusReq) (*userpb.AdminSetUserStatusResp, error) {
	return nil, nil
}
func (hotConfigStubClients) CountUsers(context.Context, *userpb.CountUsersReq) (*userpb.CountUsersResp, error) {
	return nil, nil
}
func (hotConfigStubClients) AdminListGroups(context.Context, *grouppb.AdminListGroupsReq) (*grouppb.AdminListGroupsResp, error) {
	return nil, nil
}
func (hotConfigStubClients) AdminSetGroupStatus(context.Context, *grouppb.AdminSetGroupStatusReq) (*grouppb.AdminSetGroupStatusResp, error) {
	return nil, nil
}
func (hotConfigStubClients) CountGroups(context.Context, *grouppb.CountGroupsReq) (*grouppb.CountGroupsResp, error) {
	return nil, nil
}

func TestHotConfigRefreshShortCycle(t *testing.T) {
	db := openSystemDB(t)
	store := model.NewGormStore(db)
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	const token = "hotconfig-admin-token"
	stub := hotConfigStubClients{}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc, err := logic.New(logic.Options{
		Store: store, Auth: stub, Users: stub, Groups: stub, PrivateKey: key,
		AdminToken: token, Logger: logger,
	})
	if err != nil {
		t.Fatalf("system logic: %v", err)
	}

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := lis.Addr().String()
	if err := lis.Close(); err != nil {
		t.Fatalf("close probe listener: %v", err)
	}
	srv, err := rpcboot.NewServer(rpcboot.ServerConfig{
		Name: "system-hotconfig-test", ListenOn: addr, Timeout: 2000,
	}, func(gs *grpc.Server) { syspb.RegisterSystemServer(gs, svc) })
	if err != nil {
		t.Fatalf("build server: %v", err)
	}
	go srv.Start()
	t.Cleanup(srv.Stop)
	waitTCP(t, addr)

	cli, err := client.New([]string{addr}, 2*time.Second)
	if err != nil {
		t.Fatalf("system client: %v", err)
	}
	t.Cleanup(func() { _ = cli.Close() })

	var current atomic.Int64
	current.Store(3600)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	watcher := hotconfig.Watcher{
		Fetcher:  client.ConfigFetcher{Client: cli, Token: token},
		Keys:     []string{"conv.recall_window"},
		Interval: 20 * time.Millisecond,
		Logger:   logger,
		Apply: func(values map[string]json.RawMessage) {
			if raw, ok := values["conv.recall_window"]; ok {
				if n, ok := hotconfig.PositiveInt64(raw); ok {
					current.Store(n)
				}
			}
		},
	}
	go func() {
		defer close(done)
		watcher.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	})

	setCtx := adminauth.WithOutgoing(context.Background(), token, 1, adminauth.RoleAdmin)
	waitInt64(t, &current, 3600)
	if _, err := cli.SetConfig(setCtx, &syspb.SetConfigReq{Key: "conv.recall_window", Value: json.RawMessage(`120`)}); err != nil {
		t.Fatalf("set config 120: %v", err)
	}
	waitInt64(t, &current, 120)
	if _, err := cli.SetConfig(setCtx, &syspb.SetConfigReq{Key: "conv.recall_window", Value: json.RawMessage(`60`)}); err != nil {
		t.Fatalf("set config 60: %v", err)
	}
	waitInt64(t, &current, 60)
}

func waitTCP(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", addr, 50*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not start on %s: %v", addr, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitInt64(t *testing.T, value *atomic.Int64, want int64) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for value.Load() != want {
		if time.Now().After(deadline) {
			t.Fatalf("hot config value=%d, want %d", value.Load(), want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
