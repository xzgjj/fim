// Package logic implements the conversation domain service (spec2-1).
package logic

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"fim/app/conversation/rpc/model"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/imdto"
	"fim/pkg/middleware"
	"fim/pkg/outbox"
	"fim/pkg/redisx"
	"github.com/redis/go-redis/v9"
)

// Kafka topics produced by the conversation service.
const (
	TopicIMMessage = "im.message"
	TopicIMEvent   = "im.event.conversation"
)

// Cache is the last_seq read cache port (im:conv:last:{id}, write-invalidate).
type Cache interface {
	GetLastSeq(ctx context.Context, conversationID uint64) (int64, bool, error)
	SetLastSeq(ctx context.Context, conversationID, lastSeq int64) error
	DelLastSeq(ctx context.Context, conversationID uint64) error
}

// RedisCache implements Cache over Redis.
type RedisCache struct {
	RDB redis.Cmdable
	TTL time.Duration
}

// GetLastSeq reads im:conv:last:{id}.
func (c *RedisCache) GetLastSeq(ctx context.Context, id uint64) (int64, bool, error) {
	return redisx.ConvLastGet(ctx, c.RDB, int64(id))
}

// SetLastSeq writes im:conv:last:{id} with the configured TTL.
func (c *RedisCache) SetLastSeq(ctx context.Context, id, seq int64) error {
	return redisx.ConvLastSet(ctx, c.RDB, int64(id), seq, c.TTL)
}

// DelLastSeq invalidates im:conv:last:{id} after a write commit.
func (c *RedisCache) DelLastSeq(ctx context.Context, id uint64) error {
	return redisx.ConvLastDel(ctx, c.RDB, int64(id))
}

// UserClient resolves peer profiles for single-chat list items.
type UserClient interface {
	GetUser(ctx context.Context, req *userpb.GetUserReq) (*userpb.GetUserResp, error)
	// GetUsers batch-resolves profiles (required port; no silent N+1 fallback
	// on type assertions — review 隐藏契约).
	GetUsers(ctx context.Context, req *userpb.GetUsersReq) (*userpb.GetUsersResp, error)
}

// GroupClient checks group send permission (spec3-2 checkout against this port).
type GroupClient interface {
	CheckSendPermission(ctx context.Context, groupID, userID int64) error
}

// GroupMemberIDs lists active conversation member ids for large-group fan-out.
type GroupMemberIDs interface {
	ListMemberIDs(ctx context.Context, conversationID int64, cursor int64, limit int32) ([]int64, int64, error)
}

// GroupLeaver delegates group conversation deletion to the group service.
type GroupLeaver interface {
	LeaveGroup(ctx context.Context, groupID, userID int64) error
}

// BlockChecker checks whether either side has blocked the other (spec3-1).
type BlockChecker interface {
	IsBlocked(ctx context.Context, userID, otherID int64) (bool, error)
}

// Limits carries the configurable conversation policy values.
type Limits struct {
	TextMaxLen      int
	HistoryPageSize int
	HistoryPageMax  int
	SyncMaxConvs    int
	SyncMaxPerConv  int
	RecallWindow    time.Duration
	EditWindow      time.Duration
	PageMaxSize     int
}

// Options wires the service dependencies; only Store, Cache, IDs and valid
// Limits are mandatory, peer ports may stay nil during M2.
type Options struct {
	Store    model.Store
	Cache    Cache
	Redis    redis.Cmdable
	DedupTTL time.Duration
	Users    UserClient
	Groups   GroupClient
	Leaver   GroupLeaver
	Blocks   BlockChecker
	IDs      func() int64
	Now      func() time.Time
	Limits   Limits
	Producer string
	Logger   *slog.Logger
	// NotifyOutbox wakes the local outbox relay after a transaction commits a
	// new outbox row. It is optional (nil keeps pure interval polling) and must
	// be non-blocking; Relayer.Notify satisfies it.
	NotifyOutbox func()
}

// Service implements pb.ConversationServer.
type Service struct {
	o            Options
	recallWindow atomic.Int64
}

// New validates options and builds the service.
func New(o Options) (*Service, error) {
	if o.Store == nil || o.Cache == nil || o.IDs == nil {
		return nil, errors.New("conversation logic: store, cache and ids are required")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if err := checkLimits(o.Limits); err != nil {
		return nil, err
	}
	if o.Producer == "" {
		return nil, errors.New("conversation logic: producer is required")
	}
	if o.DedupTTL <= 0 {
		o.DedupTTL = 72 * time.Hour
	}
	svc := &Service{o: o}
	svc.recallWindow.Store(int64(o.Limits.RecallWindow))
	return svc, nil
}

// SetRecallWindow updates the hot-refreshable recall window at runtime.
func (s *Service) SetRecallWindow(d time.Duration) bool {
	if d <= 0 {
		return false
	}
	s.recallWindow.Store(int64(d))
	return true
}

// CurrentRecallWindow returns the active recall window.
func (s *Service) CurrentRecallWindow() time.Duration {
	if d := time.Duration(s.recallWindow.Load()); d > 0 {
		return d
	}
	return s.o.Limits.RecallWindow
}

func checkLimits(l Limits) error {
	if l.TextMaxLen <= 0 || l.HistoryPageSize <= 0 || l.HistoryPageMax <= 0 || l.PageMaxSize <= 0 {
		return errors.New("conversation logic: text/history/page limits must be positive")
	}
	if l.SyncMaxConvs <= 0 || l.SyncMaxPerConv <= 0 || l.RecallWindow <= 0 || l.EditWindow <= 0 {
		return errors.New("conversation logic: sync/recall/edit limits must be positive")
	}
	if l.HistoryPageSize > l.HistoryPageMax {
		return errors.New("conversation logic: history page size exceeds max")
	}
	return nil
}

// storeErr maps store failures to business errors without leaking DB details.
func (s *Service) storeErr(op string, err error, notFound errno.Code) error {
	if err == nil {
		return nil
	}
	var biz *errno.Error
	if errors.As(err, &biz) && biz != nil {
		return biz
	}
	if errors.Is(err, model.ErrNotFound) && notFound != 0 {
		return errno.New(notFound, "")
	}
	s.o.Logger.Error("conversation store error", slog.String("op", op), slog.Any("error", err))
	return errno.New(errno.InternalError, "")
}

// requireActiveMember checks existence + active membership outside a tx.
func (s *Service) requireActiveMember(ctx context.Context, st model.Store, convID, uid uint64) (*model.Conversation, error) {
	conv, err := st.GetConversation(ctx, convID)
	if err != nil {
		return nil, s.storeErr("get conversation", err, errno.ConversationNotFound)
	}
	if err := checkMember(ctx, st, convID, uid); err != nil {
		return nil, s.storeErr("get member", err, errno.NotConversationMember)
	}
	return conv, nil
}

func checkMember(ctx context.Context, st model.Store, convID, uid uint64) error {
	m, err := st.GetMember(ctx, convID, uid)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return errno.New(errno.NotConversationMember, "")
		}
		return err
	}
	if m.Status != model.MemberActive {
		return errno.New(errno.NotConversationMember, "")
	}
	return nil
}

func (s *Service) invalidate(ctx context.Context, convID uint64) {
	if err := s.o.Cache.DelLastSeq(ctx, convID); err != nil {
		s.o.Logger.Warn("conversation cache invalidate failed",
			slog.Int64("conversationId", int64(convID)), slog.Any("error", err))
	}
}

// notifyOutbox wakes the outbox relay after a committed transaction enqueued a
// row. Missing notifier (unit tests, standalone deployments) is a no-op and the
// interval ticker remains the fallback.
func (s *Service) notifyOutbox() {
	if s.o.NotifyOutbox != nil {
		s.o.NotifyOutbox()
	}
}

func (s *Service) enqueue(ctx context.Context, st model.Store, topic, eventType, key string, payload any) error {
	return st.EnqueueOutbox(ctx, outbox.Event{
		EventID:    uuid.NewString(),
		EventType:  eventType,
		TraceID:    middleware.TraceID(ctx),
		Producer:   s.o.Producer,
		Topic:      topic,
		MsgKey:     key,
		Payload:    payload,
		OccurredAt: s.o.Now(),
	})
}

func toMessageDTO(m *model.Message) imdto.MessageDTO {
	return imdto.MessageDTO{
		ID:             int64(m.ID),
		ConversationID: int64(m.ConversationID),
		Seq:            m.Seq,
		SenderID:       int64(m.SenderID),
		MsgType:        int32(m.MsgType),
		Content:        append([]byte(nil), m.Content...),
		ClientMsgID:    m.ClientMsgID,
		ReplyToID:      int64(m.ReplyToID),
		Status:         int32(m.Status),
		CreatedAt:      millis(m.CreatedAt),
		EditedAt:       millisPtr(m.EditedAt),
	}
}

func toMessageDTOs(msgs []model.Message) []imdto.MessageDTO {
	out := make([]imdto.MessageDTO, 0, len(msgs))
	for i := range msgs {
		out = append(out, toMessageDTO(&msgs[i]))
	}
	return out
}

func millis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func millisPtr(t *time.Time) int64 {
	if t == nil {
		return 0
	}
	return millis(*t)
}

func convSummary(c *model.Conversation) imdto.ConversationSummary {
	return imdto.ConversationSummary{
		ID:            int64(c.ID),
		GroupID:       int64(c.GroupID),
		LastSeq:       c.LastSeq,
		LastMessageID: int64(c.LastMessageID),
		LastMessageAt: millis(c.LastMessageAt),
	}
}
