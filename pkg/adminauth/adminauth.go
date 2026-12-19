// Package adminauth verifies internal administrator RPC identity.
//
// Callers must attach three gRPC metadata headers: x-fim-admin-token,
// x-fim-actor-id and x-fim-actor-role. Missing or mismatching credentials are
// rejected in the service logic layer so every admin entry point shares one
// unified authorization gate.
package adminauth

import (
	"context"
	"crypto/subtle"
	"strconv"
	"strings"

	"google.golang.org/grpc/metadata"

	"fim/pkg/errno"
)

const (
	HeaderToken     = "x-fim-admin-token"
	HeaderActorID   = "x-fim-actor-id"
	HeaderActorRole = "x-fim-actor-role"
	RoleAdmin       = "admin"
)

// Identity is the verified administrator caller.
type Identity struct {
	ActorID int64
	Role    string
}

// Authorizer validates the shared admin token and actor role/identity.
type Authorizer struct {
	Token string
}

// New builds an Authorizer; empty tokens fail closed at Authorize time.
func New(token string) Authorizer {
	return Authorizer{Token: strings.TrimSpace(token)}
}

// Authorize checks incoming gRPC metadata and returns the verified identity.
func (a Authorizer) Authorize(ctx context.Context) (Identity, error) {
	if a.Token == "" {
		return Identity{}, errno.New(errno.Unauthorized, "管理员鉴权未配置")
	}
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return Identity{}, errno.New(errno.Unauthorized, "缺少管理员身份")
	}
	token := firstValue(md.Get(HeaderToken))
	if token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(a.Token)) != 1 {
		return Identity{}, errno.New(errno.Unauthorized, "管理员令牌无效")
	}
	role := firstValue(md.Get(HeaderActorRole))
	if role != RoleAdmin {
		return Identity{}, errno.New(errno.Forbidden, "需要管理员角色")
	}
	actorRaw := firstValue(md.Get(HeaderActorID))
	actorID, err := strconv.ParseInt(actorRaw, 10, 64)
	if err != nil || actorID <= 0 {
		return Identity{}, errno.New(errno.Unauthorized, "缺少操作者身份")
	}
	return Identity{ActorID: actorID, Role: role}, nil
}

func firstValue(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return strings.TrimSpace(values[0])
}

// WithIncoming attaches admin credentials as incoming metadata. It is intended
// for in-process calls and tests; network clients use WithOutgoing.
func WithIncoming(ctx context.Context, token string, actorID int64, role string) context.Context {
	md := metadata.Pairs(
		HeaderToken, token,
		HeaderActorID, strconv.FormatInt(actorID, 10),
		HeaderActorRole, role,
	)
	return metadata.NewIncomingContext(ctx, md)
}

// WithOutgoing appends admin credentials to outgoing gRPC metadata.
func WithOutgoing(ctx context.Context, token string, actorID int64, role string) context.Context {
	return metadata.AppendToOutgoingContext(ctx,
		HeaderToken, token,
		HeaderActorID, strconv.FormatInt(actorID, 10),
		HeaderActorRole, role,
	)
}
