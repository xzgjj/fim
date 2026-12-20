package logic

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"fim/app/auth/rpc/model"
	authpb "fim/app/auth/rpc/pb"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/outbox"
)

// Register creates a pending account, creates the user profile via user RPC
// (with pending-row compensation on failure), then activates the account.
func (s *Service) Register(ctx context.Context, req *authpb.RegisterReq) (*authpb.RegisterResp, error) {
	if req == nil {
		return nil, errno.New(errno.InvalidParam, "")
	}
	if err := s.opts.Validator.Account(req.Account); err != nil {
		return nil, err
	}
	if err := s.opts.Validator.Password(req.Password); err != nil {
		return nil, err
	}
	if err := s.opts.Validator.Nickname(req.Nickname); err != nil {
		return nil, err
	}
	hash, err := bcryptHash(req.Password, s.opts.BcryptCost)
	if err != nil {
		return nil, errno.Wrap(err)
	}
	now := s.now()
	userID := uint64(s.opts.IDs())
	accountID := uint64(s.opts.IDs())
	acc := &model.Account{
		ID:           accountID,
		UserID:       userID,
		Account:      req.Account,
		PasswordHash: string(hash),
		Status:       model.AccountStatusPending,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.opts.Store.CreateAccount(ctx, acc); err != nil {
		if errors.Is(err, model.ErrDuplicate) {
			return nil, errno.New(errno.AccountExists, "")
		}
		return nil, err
	}
	if _, err := s.opts.Users.CreateUser(ctx, &userpb.CreateUserReq{
		UserID: userIDInt64(userID), Account: req.Account, Nickname: req.Nickname,
	}); err != nil {
		s.opts.Logger.Warn("register: user profile creation failed, compensating pending account",
			slog.Bool("pendingRemoved", s.removePendingAccount(ctx, accountID)), slog.Any("error", err))
		return nil, errno.New(errno.InternalError, "注册失败，请重试")
	}
	ev := s.newEvent(ctx, EventTypeUserRegister, userKey(userID), map[string]any{
		"userId": userIDInt64(userID), "registeredAt": now.UnixMilli(),
	})
	if es, ok := s.opts.Store.(activateEventStore); ok {
		if err := es.ActivateAccountWithEvent(ctx, accountID, now, ev); err != nil {
			s.opts.Logger.Error("register: activate account failed", slog.Uint64("accountId", accountID), slog.Any("error", err))
			return nil, errno.New(errno.InternalError, "注册失败，请重试")
		}
	} else if err := s.opts.Store.ActivateAccount(ctx, accountID, now); err != nil {
		s.opts.Logger.Error("register: activate account failed", slog.Uint64("accountId", accountID), slog.Any("error", err))
		return nil, errno.New(errno.InternalError, "注册失败，请重试")
	}
	return &authpb.RegisterResp{UserID: userIDInt64(userID)}, nil
}

// activateEventStore is the optional outbox-capable activation port;
// production GormStore implements it so user.register lands atomically.
type activateEventStore interface {
	ActivateAccountWithEvent(ctx context.Context, id uint64, now time.Time, ev outbox.Event) error
}

func (s *Service) removePendingAccount(ctx context.Context, accountID uint64) bool {
	if err := s.opts.Store.RemovePendingAccount(ctx, accountID); err != nil {
		s.opts.Logger.Error("register: pending account compensation failed",
			slog.Uint64("accountId", accountID), slog.Any("error", err))
		return false
	}
	return true
}

// CleanupPending deletes stale pending accounts left by interrupted registrations.
func (s *Service) CleanupPending(ctx context.Context) (int, error) {
	cutoff := s.now().Add(-s.opts.PendingTTL)
	accounts, err := s.opts.Store.ListPendingAccounts(ctx, cutoff, cleanupBatchSize)
	if err != nil {
		return 0, err
	}
	if len(accounts) == 0 {
		return 0, nil
	}
	ids := make([]uint64, 0, len(accounts))
	for i := range accounts {
		ids = append(ids, accounts[i].ID)
	}
	if err := s.opts.Store.DeleteAccounts(ctx, ids); err != nil {
		return 0, err
	}
	return len(ids), nil
}

// cleanupMaxRounds bounds one session cleanup call so a large backlog drains
// gradually without holding the background worker indefinitely.
const cleanupMaxRounds = 10

// CleanupSessions deletes expired and terminal sessions in bounded batches.
func (s *Service) CleanupSessions(ctx context.Context) (int, error) {
	total := 0
	for i := 0; i < cleanupMaxRounds; i++ {
		n, err := s.opts.Store.CleanupSessions(ctx, s.now(), cleanupBatchSize)
		if err != nil {
			return total, err
		}
		total += int(n)
		if n < int64(cleanupBatchSize) {
			break
		}
	}
	return total, nil
}
