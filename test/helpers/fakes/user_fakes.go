package fakes

import (
	"context"
	"sync"
	"time"

	"fim/app/user/rpc/model"
)

// UserStore is an in-memory model.Store for user profiles.
type UserStore struct {
	errBox
	mu         sync.Mutex
	Users      map[uint64]*model.User
	NoopUpdate bool // when true Update reports success without touching rows
}

// NewUserStore creates an empty in-memory user store.
func NewUserStore() *UserStore {
	store := &UserStore{Users: make(map[uint64]*model.User)}
	store.Errors = make(map[string]error)
	return store
}

// Create inserts u, enforcing unique ids and accounts.
func (s *UserStore) Create(_ context.Context, u *model.User) error {
	if err := s.fail("Create"); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.Users {
		if existing.ID == u.ID {
			return model.ErrDuplicate
		}
		if existing.Account == u.Account {
			return model.ErrDuplicate
		}
	}
	cp := *u
	s.Users[u.ID] = &cp
	return nil
}

// Get returns a copy of the profile or ErrNotFound.
func (s *UserStore) Get(_ context.Context, id uint64) (*model.User, error) {
	if err := s.fail("Get"); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.Users[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	cp := *u
	return &cp, nil
}

// Update applies fields to an existing profile and returns a copy.
func (s *UserStore) Update(_ context.Context, id uint64, fields map[string]any, now time.Time) (*model.User, error) {
	if err := s.fail("Update"); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.Users[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	if s.NoopUpdate {
		cp := *u
		return &cp, nil
	}
	if v, ok := fields["nickname"].(string); ok {
		u.Nickname = v
	}
	if v, ok := fields["signature"].(string); ok {
		u.Signature = v
	}
	if v, ok := fields["avatar_file_id"].(int64); ok {
		u.AvatarFileID = uint64(v)
	}
	if v, ok := fields["gender"].(int32); ok {
		u.Gender = int8(v)
	}
	u.UpdatedAt = now
	cp := *u
	return &cp, nil
}
