// Package logic implements the auth service use cases (spec1-1).
package logic

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"io"
	"log/slog"
	"strconv"
	"time"

	"fim/app/auth/rpc/model"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/middleware"
	"fim/pkg/outbox"
	"fim/pkg/validate"
)

// AuthEventTopic is the Kafka topic every auth outbox event targets.
const AuthEventTopic = "im.event.auth"

// Event types written to the outbox.
const (
	EventTypeUserLogin      = "user.login"
	EventTypeUserLogout     = "user.logout"
	EventTypeSessionRevoked = "session.revoked"
	EventTypeUserBanned     = "user.banned"
	EventTypeUserRegister   = "user.register"
)

// cleanupBatchSize bounds one pending-account cleanup run.
const cleanupBatchSize = 200

// ticketEntropyBytes is the one-time WS ticket strength (256 bit).
const ticketEntropyBytes = 32

// Cache is the Redis-backed cache port used by auth.
type Cache interface {
	SetSession(ctx context.Context, sessionID uint64, ttl time.Duration) error
	DeleteSessions(ctx context.Context, ids []uint64) error
	SetWsTicket(ctx context.Context, ticket, value string, ttl time.Duration) error
}

// UserClient is the user-service RPC port consumed by auth.
type UserClient interface {
	CreateUser(ctx context.Context, req *userpb.CreateUserReq) (*userpb.CreateUserResp, error)
	GetUser(ctx context.Context, req *userpb.GetUserReq) (*userpb.GetUserResp, error)
}

// Options carries all auth logic dependencies and tunables.
type Options struct {
	Store           model.AuthStore
	Cache           Cache
	Users           UserClient
	PrivateKey      *rsa.PrivateKey
	AccessTokenTTL  time.Duration
	RefreshTokenTTL time.Duration
	WSTicketTTL     time.Duration
	PendingTTL      time.Duration
	BcryptCost      int
	Producer        string
	SessionCacheTTL time.Duration
	Validator       *validate.Validator
	IDs             func() int64
	Now             func() time.Time
	Rand            io.Reader
	Logger          *slog.Logger
}

// Service implements all Auth RPC methods.
type Service struct {
	opts      Options
	dummyHash []byte
}

// New validates dependencies and prepares the timing-equalization bcrypt hash.
func New(opts Options) (*Service, error) {
	if opts.Store == nil || opts.Cache == nil || opts.Users == nil || opts.PrivateKey == nil || opts.Validator == nil || opts.IDs == nil {
		return nil, errors.New("auth logic: missing required dependency")
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Rand == nil {
		opts.Rand = rand.Reader
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	s := &Service{opts: opts}
	hash, err := bcryptHash("timing-equalization-only", opts.BcryptCost)
	if err != nil {
		return nil, err
	}
	s.dummyHash = hash
	return s, nil
}

func (s *Service) now() time.Time { return s.opts.Now() }

func (s *Service) newEvent(ctx context.Context, eventType, msgKey string, payload map[string]any) outbox.Event {
	return outbox.Event{
		EventType:  eventType,
		TraceID:    middleware.TraceID(ctx),
		Producer:   s.opts.Producer,
		Topic:      AuthEventTopic,
		MsgKey:     msgKey,
		Payload:    payload,
		OccurredAt: s.now(),
	}
}

func (s *Service) setSessionCache(ctx context.Context, sessionID uint64) {
	if err := s.opts.Cache.SetSession(ctx, sessionID, s.opts.SessionCacheTTL); err != nil {
		s.opts.Logger.Warn("auth session cache set failed, gateway will fall back to CheckToken",
			slog.Uint64("sessionId", sessionID), slog.Any("error", err))
	}
}

func (s *Service) deleteSessions(ctx context.Context, ids []uint64) error {
	if len(ids) == 0 {
		return nil
	}
	if err := s.opts.Cache.DeleteSessions(ctx, ids); err != nil {
		s.opts.Logger.Error("auth session cache delete failed", slog.Any("error", err))
		return errno.New(errno.InternalError, "会话缓存清理失败，请重试")
	}
	return nil
}

// randomTicket returns a URL-safe random one-time ticket.
func (s *Service) randomTicket() (string, error) {
	buf := make([]byte, ticketEntropyBytes)
	if _, err := io.ReadFull(s.opts.Rand, buf); err != nil {
		return "", err
	}
	return base64RawURL(buf), nil
}

// userKey returns the decimal string form of a user id.
func userKey(userID uint64) string { return strconv.FormatUint(userID, 10) }

// userIDInt64 converts a uint64 user id to int64 (IDs are positive snowflake values).
func userIDInt64(id uint64) int64 { return int64(id) }
