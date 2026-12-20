// Package logic implements the system management and operations statistics service (spec5-2).
package logic

import (
	"context"
	"crypto/rsa"
	"errors"
	"log/slog"
	"time"

	authpb "fim/app/auth/rpc/pb"
	grouppb "fim/app/group/rpc/pb"
	"fim/app/system/rpc/model"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/adminauth"
)

// AuthClient is the auth RPC subset consumed by system orchestration.
type AuthClient interface {
	BanAccount(ctx context.Context, req *authpb.BanAccountReq) (*authpb.BanAccountResp, error)
}

// UserClient is the user RPC subset consumed by system orchestration.
type UserClient interface {
	AdminListUsers(ctx context.Context, req *userpb.AdminListUsersReq) (*userpb.AdminListUsersResp, error)
	AdminSetUserStatus(ctx context.Context, req *userpb.AdminSetUserStatusReq) (*userpb.AdminSetUserStatusResp, error)
	CountUsers(ctx context.Context, req *userpb.CountUsersReq) (*userpb.CountUsersResp, error)
}

// GroupClient is the group RPC subset consumed by system orchestration.
type GroupClient interface {
	AdminListGroups(ctx context.Context, req *grouppb.AdminListGroupsReq) (*grouppb.AdminListGroupsResp, error)
	AdminSetGroupStatus(ctx context.Context, req *grouppb.AdminSetGroupStatusReq) (*grouppb.AdminSetGroupStatusResp, error)
	CountGroups(ctx context.Context, req *grouppb.CountGroupsReq) (*grouppb.CountGroupsResp, error)
}

// Dedup marks consumed stat event ids.
type Dedup interface {
	Mark(ctx context.Context, key string, ttl time.Duration) (bool, error)
}

// ActiveSet tracks daily active users (Redis SET).
type ActiveSet interface {
	Add(ctx context.Context, key, member string) (bool, error)
	Count(ctx context.Context, key string) (int64, error)
}

// Options configures a Service.
type Options struct {
	Store      model.Store
	Auth       AuthClient
	Users      UserClient
	Groups     GroupClient
	Dedup      Dedup
	Active     ActiveSet
	PrivateKey *rsa.PrivateKey
	AdminToken string
	AdminTTL   time.Duration
	Location   *time.Location
	Now        func() time.Time
	Logger     *slog.Logger
	BcryptCost int
	// MaxRangeDays bounds StatsDaily query spans (config stat.maxRangeDays).
	MaxRangeDays int
}

// Service implements systempb.SystemServer and stat event consumption.
type Service struct {
	opts  Options
	admin adminauth.Authorizer
}

// New validates options and builds a Service.
func New(opts Options) (*Service, error) {
	if opts.Store == nil || opts.Auth == nil || opts.Users == nil || opts.Groups == nil || opts.PrivateKey == nil {
		return nil, errors.New("system logic: store/auth/users/groups/private key are required")
	}
	if opts.AdminTTL <= 0 {
		opts.AdminTTL = 2 * time.Hour
	}
	if opts.Location == nil {
		opts.Location = time.Local
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	return &Service{opts: opts, admin: adminauth.New(opts.AdminToken)}, nil
}

// adminCtx attaches internal admin credentials for downstream admin RPCs.
func (s *Service) adminCtx(ctx context.Context, actorID int64) context.Context {
	return adminauth.WithOutgoing(ctx, s.opts.AdminToken, actorID, adminauth.RoleAdmin)
}

func (s *Service) dateString(t time.Time) string {
	return t.In(s.opts.Location).Format("2006-01-02")
}

func (s *Service) activeKey(date string) string { return "im:stat:active:" + date }

func (s *Service) logError(op string, err error) {
	s.opts.Logger.Error("system operation failed", slog.String("op", op), slog.Any("error", err))
}
