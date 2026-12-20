// Package logic implements the user RPC use cases on top of model.Store.
package logic

import (
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"

	"fim/app/user/rpc/model"
	"fim/pkg/adminauth"
)

// Options configures a Service.
type Options struct {
	Store            model.Store
	Social           model.SocialStore
	Redis            redis.Cmdable
	NicknameMin      int
	NicknameMax      int
	SignatureMax     int
	AvatarMax        int64
	SearchMax        int
	PageMax          int
	FriendMessageMax int
	FriendRequestTTL time.Duration
	ConsumedDedupTTL time.Duration
	Producer         string
	AdminToken       string
	IDs              func() int64
	Now              func() time.Time
	Logger           *slog.Logger
}

// Service implements userpb.UserServer.
type Service struct {
	opts      Options
	admin     adminauth.Authorizer
	now       func() time.Time
	idSeq     atomic.Int64
	searchMax atomic.Int64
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
	if opts.Social == nil {
		if social, ok := opts.Store.(model.SocialStore); ok {
			opts.Social = social
		}
	}
	applySocialDefaults(&opts)
	svc := &Service{opts: opts, admin: adminauth.New(opts.AdminToken), now: opts.Now}
	svc.idSeq.Store(opts.Now().UnixMilli() << 20)
	svc.searchMax.Store(int64(opts.SearchMax))
	return svc, nil
}

// SetSearchMax updates the hot-refreshable search result cap.
func (s *Service) SetSearchMax(n int) bool {
	if n <= 0 {
		return false
	}
	s.searchMax.Store(int64(n))
	return true
}

// CurrentSearchMax returns the active search result cap.
func (s *Service) CurrentSearchMax() int {
	if n := int(s.searchMax.Load()); n > 0 {
		return n
	}
	return s.opts.SearchMax
}

func applySocialDefaults(opts *Options) {
	if opts.SearchMax <= 0 {
		opts.SearchMax = 20
	}
	if opts.PageMax <= 0 {
		opts.PageMax = 50
	}
	if opts.FriendMessageMax <= 0 {
		opts.FriendMessageMax = 200
	}
	if opts.FriendRequestTTL <= 0 {
		opts.FriendRequestTTL = 7 * 24 * time.Hour
	}
	if opts.ConsumedDedupTTL <= 0 {
		opts.ConsumedDedupTTL = 72 * time.Hour
	}
	if opts.Producer == "" {
		opts.Producer = "user"
	}
}

func (s *Service) nextID() int64 {
	if s.opts.IDs != nil {
		return s.opts.IDs()
	}
	return s.idSeq.Add(1)
}
