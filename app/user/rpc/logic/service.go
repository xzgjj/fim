// Package logic implements the user RPC use cases on top of model.Store.
package logic

import (
	"errors"
	"log/slog"
	"time"

	"fim/app/user/rpc/model"
)

// Options configures a Service.
type Options struct {
	Store        model.Store
	NicknameMin  int
	NicknameMax  int
	SignatureMax int
	AvatarMax    int64
	Now          func() time.Time
	Logger       *slog.Logger
}

// Service implements userpb.UserServer.
type Service struct {
	opts Options
	now  func() time.Time
}

// New validates options and builds a Service.
func New(opts Options) (*Service, error) {
	if opts.Store == nil {
		return nil, errors.New("user logic: Store is required")
	}
	if opts.NicknameMin <= 0 || opts.NicknameMax < opts.NicknameMin {
		return nil, errors.New("user logic: invalid nickname bounds")
	}
	if opts.SignatureMax <= 0 || opts.AvatarMax < 0 {
		return nil, errors.New("user logic: invalid signature/avatar limits")
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	return &Service{opts: opts, now: opts.Now}, nil
}
