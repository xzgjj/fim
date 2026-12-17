//go:build integration

package auth_integration_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	authcfg "fim/app/auth/rpc/config"
	authlogic "fim/app/auth/rpc/logic"
	authpb "fim/app/auth/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/validate"
	"fim/test/helpers/fakes"
)

type authFlowEnv struct {
	svc   *authlogic.Service
	store *fakes.AuthStore
	mr    *miniredis.Miniredis
}

func newAuthFlowEnv(t *testing.T) *authFlowEnv {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve caller path")
	}
	cfg, err := authcfg.Load(filepath.Join(filepath.Dir(file), "..", "..", "..", "configs", "auth.yaml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	validator, err := validate.New(cfg.Rules())
	if err != nil {
		t.Fatalf("validator: %v", err)
	}
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa: %v", err)
	}
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	store := fakes.NewAuthStore()
	var seq atomic.Int64
	seq.Store(100)
	svc, err := authlogic.New(authlogic.Options{
		Store: store, Cache: &authlogic.RedisCache{RDB: rdb},
		Users: fakes.NewUserClient(), PrivateKey: priv,
		AccessTokenTTL: cfg.JWT.AccessTokenTTL, RefreshTokenTTL: cfg.JWT.RefreshTokenTTL,
		WSTicketTTL: cfg.Auth.WSTicketTTL, PendingTTL: cfg.Auth.PendingTTL,
		BcryptCost: 4, Producer: cfg.Auth.Producer,
		SessionCacheTTL: cfg.Auth.SessionCacheTTL, Validator: validator,
		IDs: func() int64 { return seq.Add(1) }, Logger: discardLogger(),
	})
	if err != nil {
		t.Fatalf("auth logic: %v", err)
	}
	return &authFlowEnv{svc: svc, store: store, mr: mr}
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func (e *authFlowEnv) sessionID(userID int64, device string) int64 {
	for id, sess := range e.store.Sessions {
		if int64(sess.UserID) == userID && sess.DeviceID == device {
			return int64(id)
		}
	}
	return 0
}

func TestAuthLogicRegisterLoginRefreshReplayLogout(t *testing.T) {
	env := newAuthFlowEnv(t)
	ctx := context.Background()
	reg, err := env.svc.Register(ctx, &authpb.RegisterReq{
		Account: "flowuser", Password: "Passw0rd1", Nickname: "Flow",
	})
	if err != nil || reg.UserID <= 0 {
		t.Fatalf("Register=%+v err=%v", reg, err)
	}
	login, err := env.svc.Login(ctx, &authpb.LoginReq{
		Account: "flowuser", Password: "Passw0rd1", DeviceID: "dev-flow", DeviceName: "PC",
	})
	if err != nil || login.AccessToken == "" || login.RefreshToken == "" {
		t.Fatalf("Login=%+v err=%v", login, err)
	}
	ref, err := env.svc.Refresh(ctx, &authpb.RefreshReq{
		RefreshToken: login.RefreshToken, DeviceID: "dev-flow",
	})
	if err != nil || ref.RefreshToken == login.RefreshToken || ref.AccessToken == "" {
		t.Fatalf("Refresh=%+v err=%v", ref, err)
	}
	_, err = env.svc.Refresh(ctx, &authpb.RefreshReq{
		RefreshToken: login.RefreshToken, DeviceID: "dev-flow",
	})
	assertErrCode(t, err, errno.SessionRevoked)
	sid := env.sessionID(login.User.UserID, "dev-flow")
	if sid == 0 {
		t.Fatal("session not persisted")
	}
	if _, err := env.svc.Logout(ctx, &authpb.LogoutReq{
		UserID: login.User.UserID, DeviceID: "dev-flow", SessionID: sid,
	}); err != nil {
		t.Fatalf("Logout: %v", err)
	}
}

func TestAuthLogicRegisterDuplicateAndTicketFlow(t *testing.T) {
	env := newAuthFlowEnv(t)
	ctx := context.Background()
	req := &authpb.RegisterReq{Account: "ticketuser", Password: "Passw0rd1", Nickname: "Ticket"}
	if _, err := env.svc.Register(ctx, req); err != nil {
		t.Fatalf("Register: %v", err)
	}
	_, err := env.svc.Register(ctx, req)
	assertErrCode(t, err, errno.AccountExists)
	login, err := env.svc.Login(ctx, &authpb.LoginReq{
		Account: "ticketuser", Password: "Passw0rd1", DeviceID: "dev-t", DeviceName: "PC",
	})
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	sid := env.sessionID(login.User.UserID, "dev-t")
	res, err := env.svc.CreateWsTicket(ctx, &authpb.CreateWsTicketReq{
		UserID: login.User.UserID, DeviceID: "dev-t", SessionID: sid,
	})
	if err != nil || res.Ticket == "" {
		t.Fatalf("CreateWsTicket=%+v err=%v", res, err)
	}
	key := fmt.Sprintf("im:ws:ticket:%s", res.Ticket)
	if !env.mr.Exists(key) {
		t.Fatalf("ticket key %s missing in redis", key)
	}
	if ttl := env.mr.TTL(key); ttl <= 0 {
		t.Fatalf("ticket ttl=%v want > 0", ttl)
	}
}

func assertErrCode(t *testing.T, err error, want errno.Code) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error code %d, got nil", want)
	}
	var e *errno.Error
	if !errors.As(err, &e) || e.Code != want {
		t.Fatalf("err=%v want code %d", err, want)
	}
}
