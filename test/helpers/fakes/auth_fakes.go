// Package fakes provides in-memory test doubles shared by unit and e2e tests.
package fakes

import (
	"context"
	"errors"
	"sync"
	"time"

	"fim/app/auth/rpc/model"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/outbox"
)

// AuthStore is an in-memory model.AuthStore with optional per-operation errors.
type AuthStore struct {
	errBox
	mu       sync.Mutex
	Accounts map[uint64]*model.Account
	Sessions map[uint64]*model.Session
	Events   []outbox.Event
	// ForceRotateFail makes RotateSession report a lost race without error.
	ForceRotateFail bool
}

// NewAuthStore creates an empty in-memory auth store.
func NewAuthStore() *AuthStore {
	store := &AuthStore{
		Accounts: make(map[uint64]*model.Account),
		Sessions: make(map[uint64]*model.Session),
	}
	store.Errors = make(map[string]error)
	return store
}

// CreateAccount inserts an account, rejecting duplicate ids or account names.
func (s *AuthStore) CreateAccount(_ context.Context, acc *model.Account) error {
	if err := s.fail("CreateAccount"); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.Accounts {
		if existing.ID == acc.ID || existing.Account == acc.Account {
			return model.ErrDuplicate
		}
	}
	cp := *acc
	s.Accounts[acc.ID] = &cp
	return nil
}

// RemovePendingAccount deletes a pending account by id.
func (s *AuthStore) RemovePendingAccount(_ context.Context, id uint64) error {
	if err := s.fail("RemovePendingAccount"); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if acc, ok := s.Accounts[id]; ok && acc.Status == model.AccountStatusPending {
		delete(s.Accounts, id)
	}
	return nil
}

// ActivateAccount marks a pending account active.
func (s *AuthStore) ActivateAccount(_ context.Context, id uint64, now time.Time) error {
	if err := s.fail("ActivateAccount"); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	acc, ok := s.Accounts[id]
	if !ok {
		return model.ErrNotFound
	}
	if acc.Status == model.AccountStatusPending {
		acc.Status = model.AccountStatusActive
		acc.UpdatedAt = now
	}
	return nil
}

// ActivateAccountWithEvent activates the account and records the outbox event
// atomically under the fake store mutex.
func (s *AuthStore) ActivateAccountWithEvent(ctx context.Context, id uint64, now time.Time, ev outbox.Event) error {
	if err := s.fail("ActivateAccountWithEvent"); err != nil {
		return err
	}
	if err := s.ActivateAccount(ctx, id, now); err != nil {
		return err
	}
	s.mu.Lock()
	s.Events = append(s.Events, ev)
	s.mu.Unlock()
	return nil
}

// AccountByAccount finds an account by login name.
func (s *AuthStore) AccountByAccount(_ context.Context, account string) (*model.Account, error) {
	if err := s.fail("AccountByAccount"); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, acc := range s.Accounts {
		if acc.Account == account {
			cp := *acc
			return &cp, nil
		}
	}
	return nil, model.ErrNotFound
}

// AccountByUserID finds an account by user id.
func (s *AuthStore) AccountByUserID(_ context.Context, userID uint64) (*model.Account, error) {
	if err := s.fail("AccountByUserID"); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, acc := range s.Accounts {
		if acc.UserID == userID {
			cp := *acc
			return &cp, nil
		}
	}
	return nil, model.ErrNotFound
}

// CreateSessionWithEvent stores a session copy and appends the event. It
// mirrors the real store by rejecting a second active session of the same
// user on the same device.
func (s *AuthStore) CreateSessionWithEvent(_ context.Context, sess *model.Session, ev outbox.Event) error {
	if err := s.fail("CreateSessionWithEvent"); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.Sessions {
		if existing.UserID == sess.UserID && existing.DeviceID == sess.DeviceID &&
			existing.Status == model.SessionStatusActive && existing.ExpiresAt.After(sess.CreatedAt) {
			return model.ErrSessionActive
		}
	}
	cp := *sess
	s.Sessions[sess.ID] = &cp
	s.Events = append(s.Events, ev)
	return nil
}

// RotateSession conditionally replaces the refresh hash.
func (s *AuthStore) RotateSession(_ context.Context, id uint64, oldHash, newHash string, expires, now time.Time) (bool, error) {
	if err := s.fail("RotateSession"); err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ForceRotateFail {
		return false, nil
	}
	sess, ok := s.Sessions[id]
	if !ok || sess.RefreshTokenHash != oldHash || sess.Status != model.SessionStatusActive || !sess.ExpiresAt.After(now) {
		return false, nil
	}
	sess.RefreshTokenHash = newHash
	sess.ExpiresAt = expires
	sess.LastActiveAt = now
	sess.UpdatedAt = now
	return true, nil
}

// RevokeSessionsWithEvent revokes active sessions of a device (or all) + event.
func (s *AuthStore) RevokeSessionsWithEvent(_ context.Context, userID uint64, deviceID string, now time.Time, ev outbox.Event) ([]uint64, error) {
	if err := s.fail("RevokeSessionsWithEvent"); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]uint64, 0)
	for id, sess := range s.Sessions {
		if sess.UserID != userID || sess.Status != model.SessionStatusActive {
			continue
		}
		if deviceID != "" && sess.DeviceID != deviceID {
			continue
		}
		sess.Status = model.SessionStatusRevoked
		sess.UpdatedAt = now
		ids = append(ids, id)
	}
	s.Events = append(s.Events, ev)
	return ids, nil
}

// LogoutSessionWithEvent logs out active sessions of a device + event.
func (s *AuthStore) LogoutSessionWithEvent(_ context.Context, userID uint64, deviceID string, now time.Time, ev outbox.Event) ([]uint64, error) {
	if err := s.fail("LogoutSessionWithEvent"); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]uint64, 0)
	for id, sess := range s.Sessions {
		if sess.UserID == userID && sess.DeviceID == deviceID && sess.Status == model.SessionStatusActive {
			sess.Status = model.SessionStatusLogout
			sess.UpdatedAt = now
			ids = append(ids, id)
		}
	}
	s.Events = append(s.Events, ev)
	return ids, nil
}

// SetAccountStatusWithEvent updates status, revokes all active sessions + event.
func (s *AuthStore) SetAccountStatusWithEvent(_ context.Context, userID uint64, status int8, now time.Time, ev outbox.Event) ([]uint64, error) {
	if err := s.fail("SetAccountStatusWithEvent"); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	found := false
	for _, acc := range s.Accounts {
		if acc.UserID == userID {
			acc.Status = status
			acc.UpdatedAt = now
			found = true
		}
	}
	if !found {
		return nil, model.ErrNotFound
	}
	ids := make([]uint64, 0)
	for id, sess := range s.Sessions {
		if sess.UserID == userID && sess.Status == model.SessionStatusActive {
			sess.Status = model.SessionStatusRevoked
			sess.UpdatedAt = now
			ids = append(ids, id)
		}
	}
	s.Events = append(s.Events, ev)
	return ids, nil
}

// SetAccountStatus updates only account status.
func (s *AuthStore) SetAccountStatus(_ context.Context, userID uint64, status int8, now time.Time) error {
	if err := s.fail("SetAccountStatus"); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, acc := range s.Accounts {
		if acc.UserID == userID {
			acc.Status = status
			acc.UpdatedAt = now
			return nil
		}
	}
	return model.ErrNotFound
}

// UpdateSessionActivity records last_active_at and client metadata.
func (s *AuthStore) UpdateSessionActivity(_ context.Context, id uint64, ip, userAgent string, now time.Time) error {
	if err := s.fail("UpdateSessionActivity"); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.Sessions[id]
	if !ok {
		return model.ErrNotFound
	}
	sess.LastActiveAt = now
	sess.UpdatedAt = now
	if ip != "" {
		sess.IP = ip
	}
	if userAgent != "" {
		sess.UserAgent = userAgent
	}
	return nil
}

// ListActiveSessions returns active unexpired sessions of the user.
func (s *AuthStore) ListActiveSessions(_ context.Context, userID uint64, now time.Time) ([]model.Session, error) {
	if err := s.fail("ListActiveSessions"); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]model.Session, 0)
	for _, sess := range s.Sessions {
		if sess.UserID == userID && sess.Status == model.SessionStatusActive && sess.ExpiresAt.After(now) {
			out = append(out, *sess)
		}
	}
	return out, nil
}

// SessionByID returns a session copy.
func (s *AuthStore) SessionByID(_ context.Context, id uint64) (*model.Session, error) {
	if err := s.fail("SessionByID"); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.Sessions[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	cp := *sess
	return &cp, nil
}

// ListPendingAccounts returns pending accounts created before the cutoff.
func (s *AuthStore) ListPendingAccounts(_ context.Context, createdBefore time.Time, limit int) ([]model.Account, error) {
	if err := s.fail("ListPendingAccounts"); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]model.Account, 0)
	for _, acc := range s.Accounts {
		if acc.Status == model.AccountStatusPending && acc.CreatedAt.Before(createdBefore) {
			out = append(out, *acc)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

// DeleteAccounts removes account rows by id.
func (s *AuthStore) DeleteAccounts(_ context.Context, ids []uint64) error {
	if err := s.fail("DeleteAccounts"); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range ids {
		delete(s.Accounts, id)
	}
	return nil
}

// CleanupSessions removes expired and terminal sessions in fake storage.
func (s *AuthStore) CleanupSessions(_ context.Context, now time.Time, limit int) (int64, error) {
	if err := s.fail("CleanupSessions"); err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var removed int64
	for id, sess := range s.Sessions {
		if int(removed) >= limit {
			break
		}
		expired := !sess.ExpiresAt.After(now)
		terminal := sess.Status != model.SessionStatusActive && sess.ExpiresAt.After(now)
		if expired || terminal {
			delete(s.Sessions, id)
			removed++
		}
	}
	return removed, nil
}

// MemoryCache is an in-memory logic.Cache test double.
type MemoryCache struct {
	mu        sync.Mutex
	Sessions  map[uint64]time.Duration
	Tickets   map[string]string
	SetErr    error
	DeleteErr error
	TicketErr error
}

// NewMemoryCache creates an empty cache double.
func NewMemoryCache() *MemoryCache {
	return &MemoryCache{Sessions: make(map[uint64]time.Duration), Tickets: make(map[string]string)}
}

// SetSession stores a session marker.
func (c *MemoryCache) SetSession(_ context.Context, sessionID uint64, ttl time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.SetErr != nil {
		return c.SetErr
	}
	c.Sessions[sessionID] = ttl
	return nil
}

// DeleteSessions deletes markers, honoring DeleteErr.
func (c *MemoryCache) DeleteSessions(_ context.Context, ids []uint64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.DeleteErr != nil {
		return c.DeleteErr
	}
	for _, id := range ids {
		delete(c.Sessions, id)
	}
	return nil
}

// SetWsTicket stores a ticket value.
func (c *MemoryCache) SetWsTicket(_ context.Context, ticket, value string, _ time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.TicketErr != nil {
		return c.TicketErr
	}
	c.Tickets[ticket] = value
	return nil
}

// UserClient is an in-memory User RPC double for auth logic tests.
type UserClient struct {
	mu          sync.Mutex
	Users       map[int64]*userpb.UserDTO
	CreateErr   error
	GetErr      error
	CreateCalls int
}

// NewUserClient creates an empty user client double.
func NewUserClient() *UserClient {
	return &UserClient{Users: make(map[int64]*userpb.UserDTO)}
}

// CreateUser remembers the user profile unless CreateErr is set.
func (c *UserClient) CreateUser(_ context.Context, req *userpb.CreateUserReq) (*userpb.CreateUserResp, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.CreateCalls++
	if c.CreateErr != nil {
		return nil, c.CreateErr
	}
	c.Users[req.UserID] = &userpb.UserDTO{
		UserID: req.UserID, Account: req.Account, Nickname: req.Nickname, Status: 0,
	}
	return &userpb.CreateUserResp{}, nil
}

// GetUser returns the stored profile unless GetErr is set.
func (c *UserClient) GetUser(_ context.Context, req *userpb.GetUserReq) (*userpb.GetUserResp, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.GetErr != nil {
		return nil, c.GetErr
	}
	u, ok := c.Users[req.UserID]
	if !ok {
		return nil, errno.New(errno.UserNotFound, "")
	}
	cp := *u
	return &userpb.GetUserResp{User: &cp}, nil
}

// SeqIDs returns a deterministic id generator starting at start.
func SeqIDs(start int64) func() int64 {
	var mu sync.Mutex
	next := start
	return func() int64 {
		mu.Lock()
		defer mu.Unlock()
		v := next
		next++
		return v
	}
}

// ErrBoom is a generic injected failure for tests.
var ErrBoom = errors.New("injected failure")
