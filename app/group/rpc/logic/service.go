// Package logic implements the group domain service (spec3-2).
package logic

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"math/big"
	"strconv"
	"sync/atomic"
	"time"

	"fim/app/group/rpc/model"
	groupb "fim/app/group/rpc/pb"
	"fim/pkg/adminauth"
	"fim/pkg/errno"
	"fim/pkg/middleware"
	"fim/pkg/outbox"
)

// TopicGroupEvent is the Kafka topic for every group outbox event.
const TopicGroupEvent = "im.event.group"

// Group event types (spec3-2 §1.3).
const (
	EventGroupCreated    = "group.created"
	EventMemberJoined    = "group.member.joined"
	EventMemberLeft      = "group.member.left"
	EventMemberKicked    = "group.member.kicked"
	EventRoleChanged     = "group.role.changed"
	EventMuted           = "group.muted"
	EventMuteAll         = "group.mute_all"
	EventDisbanded       = "group.disbanded"
	EventNoticePublished = "group.notice.published"
	EventNoticeUpdated   = "group.notice.updated"
	EventNoticeDeleted   = "group.notice.deleted"
	EventJoinApplied     = "group.join.applied"
	EventJoinRejected    = "group.join.rejected"
	EventBanned          = "group.banned"
	EventUnbanned        = "group.unbanned"
)

// UserInfo is the user profile subset group logic needs.
type UserInfo struct {
	UserID       int64
	Account      string
	Nickname     string
	AvatarFileID int64
	Status       int32
}

// UserClient verifies users and block relations.
type UserClient interface {
	GetUsers(ctx context.Context, ids []int64) ([]UserInfo, error)
	IsBlocked(ctx context.Context, a, b int64) (bool, error)
	IsBlockedBatch(ctx context.Context, a int64, others []int64) (map[int64]bool, error)
}

// ConversationClient creates and compensates group conversations.
type ConversationClient interface {
	CreateGroupConversation(ctx context.Context, groupID int64, memberIDs []int64) (int64, error)
	DisbandGroupConversation(ctx context.Context, groupID int64) error
}

// Limits carries configurable group policy values.
type Limits struct {
	MaxMember          int
	MuteMaxMinutes     int
	BroadcastThreshold int
	NoticeMaxLen       int
	NameMaxLen         int
	ApplyMessageMax    int
	SearchMax          int
	PageMax            int
	MaxGroupNoRetry    int
}

// Options wires Group Service dependencies.
type Options struct {
	Store      model.Store
	Users      UserClient
	Conv       ConversationClient
	IDs        func() int64
	Now        func() time.Time
	Limits     Limits
	Producer   string
	AdminToken string
	Logger     *slog.Logger
}

// Service implements groupb.GroupServer.
type Service struct {
	o         Options
	admin     adminauth.Authorizer
	maxMember atomic.Int64
}

// New validates options and builds a Service.
func New(o Options) (*Service, error) {
	if o.Store == nil || o.IDs == nil {
		return nil, errors.New("group logic: store and ids are required")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.Producer == "" {
		o.Producer = "group"
	}
	if o.Limits.MaxGroupNoRetry <= 0 {
		o.Limits.MaxGroupNoRetry = 5
	}
	if o.Limits.ApplyMessageMax <= 0 {
		o.Limits.ApplyMessageMax = 200
	}
	if err := checkLimits(o.Limits); err != nil {
		return nil, err
	}
	svc := &Service{o: o, admin: adminauth.New(o.AdminToken)}
	svc.maxMember.Store(int64(o.Limits.MaxMember))
	return svc, nil
}

// SetMaxMember updates the hot-refreshable group member cap.
func (s *Service) SetMaxMember(n int) bool {
	if n <= 0 {
		return false
	}
	s.maxMember.Store(int64(n))
	return true
}

// CurrentMaxMember returns the active group member cap.
func (s *Service) CurrentMaxMember() int {
	if n := int(s.maxMember.Load()); n > 0 {
		return n
	}
	return s.o.Limits.MaxMember
}

func checkLimits(l Limits) error {
	vals := []int{l.MaxMember, l.MuteMaxMinutes, l.BroadcastThreshold, l.NoticeMaxLen, l.NameMaxLen, l.SearchMax, l.PageMax}
	for _, v := range vals {
		if v <= 0 {
			return errors.New("group logic: limits must be positive")
		}
	}
	if l.MuteMaxMinutes > 7*24*60 {
		return errors.New("group logic: mute max minutes too large")
	}
	return nil
}

func (s *Service) logErr(op string, err error) error {
	var biz *errno.Error
	if errors.As(err, &biz) && biz != nil {
		return biz
	}
	if errors.Is(err, model.ErrNotFound) {
		return errno.New(errno.GroupNotFound, "")
	}
	s.o.Logger.Error("group store error", slog.String("op", op), slog.Any("error", err))
	return errno.New(errno.InternalError, "")
}

func (s *Service) normalizePage(page, size int32) (int, int) {
	p := int(page)
	if p < 1 {
		p = 1
	}
	sz := int(size)
	if sz <= 0 || sz > s.o.Limits.PageMax {
		sz = s.o.Limits.PageMax
	}
	return p, sz
}

func (s *Service) genGroupNo() (string, error) {
	lo := big.NewInt(10_000_000)
	span := big.NewInt(90_000_000)
	n, err := rand.Int(rand.Reader, span)
	if err != nil {
		return "", err
	}
	return strconv.FormatInt(n.Int64()+lo.Int64(), 10), nil
}

// event builds one outbox event; memberIDs expand only when the member count is
// within broadcast_threshold (R-06).
func (s *Service) event(ctx context.Context, eventType string, info *model.GroupInfo, payload map[string]any, memberIDs []int64) outbox.Event {
	body := make(map[string]any, len(payload)+4)
	for k, v := range payload {
		body[k] = v
	}
	if _, ok := body["operatorId"]; !ok {
		body["operatorId"] = int64(0)
	}
	body["groupId"] = int64(info.ID)
	body["conversationId"] = int64(info.ConversationID)
	if len(memberIDs) > 0 && info.MemberCount <= int32(s.o.Limits.BroadcastThreshold) {
		body["memberIds"] = memberIDs
	} else {
		delete(body, "memberIds")
	}
	return outbox.Event{
		EventType: eventType, Topic: TopicGroupEvent,
		MsgKey: strconv.FormatInt(int64(info.ID), 10), Payload: body,
		Producer: s.o.Producer, TraceID: middleware.TraceID(ctx), OccurredAt: s.o.Now(),
	}
}
func (s *Service) requireRole(role int8, allowed ...int8) error {
	for _, a := range allowed {
		if role == a {
			return nil
		}
	}
	return errno.New(errno.GroupPermissionDenied, "")
}

// requireOperatorMember verifies an active group and active operator with an
// allowed role; it is the common authorization gate for management mutations.
func (s *Service) requireOperatorMember(ctx context.Context, st model.Store, info *model.GroupInfo,
	operatorID int64, allowed ...int8) (*model.GroupMember, error) {
	if info.Status != model.GroupActive {
		return nil, errno.New(errno.GroupDisbanded, "")
	}
	op, err := st.GetMember(ctx, info.ID, uint64(operatorID))
	if err != nil || op.Status != model.MemberActive {
		return nil, errno.New(errno.NotGroupMember, "")
	}
	if err := s.requireRole(op.Role, allowed...); err != nil {
		return nil, err
	}
	return op, nil
}

func (s *Service) groupDTO(info *model.GroupInfo, myRole int8, muteUntil int64) *groupb.GroupDTO {
	return &groupb.GroupDTO{
		GroupID: int64(info.ID), GroupNo: info.GroupNo, ConversationID: int64(info.ConversationID),
		Name: info.Name, AvatarFileID: int64(info.AvatarFileID), OwnerID: int64(info.OwnerID),
		MemberCount: info.MemberCount, MaxMember: info.MaxMember, MyRole: int32(myRole),
		MuteUntil: muteUntil, MuteAll: info.MuteAll == 1, Status: int32(info.Status),
		BanReason: info.BanReason, CreatedAt: info.CreatedAt.UnixMilli(),
	}
}

func (s *Service) viewerDTO(ctx context.Context, st model.Store, info *model.GroupInfo, viewerID int64) *groupb.GroupDTO {
	var role int8
	var muteUntil int64
	if viewerID > 0 {
		if m, err := st.GetMember(ctx, info.ID, uint64(viewerID)); err == nil && m.Status == model.MemberActive {
			role = m.Role
			if m.MuteUntil != nil {
				muteUntil = m.MuteUntil.UnixMilli()
			}
		}
	}
	return s.groupDTO(info, role, muteUntil)
}

// viewerDTOList builds list items with one batched member lookup for the
// viewer instead of one GetMember per row; it falls back to viewerDTO only if
// the batch query fails.
func (s *Service) viewerDTOList(ctx context.Context, rows []model.GroupInfo, viewerID int64) []*groupb.GroupDTO {
	items := make([]*groupb.GroupDTO, len(rows))
	if len(rows) == 0 {
		return items
	}
	if viewerID <= 0 {
		for i := range rows {
			items[i] = s.groupDTO(&rows[i], 0, 0)
		}
		return items
	}
	ids := make([]uint64, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
	}
	members, err := s.o.Store.MembersForViewer(ctx, uint64(viewerID), ids)
	if err != nil {
		for i := range rows {
			items[i] = s.viewerDTO(ctx, s.o.Store, &rows[i], viewerID)
		}
		return items
	}
	for i := range rows {
		m := members[rows[i].ID]
		if m == nil {
			items[i] = s.groupDTO(&rows[i], 0, 0)
			continue
		}
		var muteUntil int64
		if m.MuteUntil != nil {
			muteUntil = m.MuteUntil.UnixMilli()
		}
		items[i] = s.groupDTO(&rows[i], m.Role, muteUntil)
	}
	return items
}

// broadcastMemberIDs returns all member ids only for groups within the
// broadcast threshold; larger groups rely on event-driven fan-out instead of
// loading the full member list.
func (s *Service) broadcastMemberIDs(ctx context.Context, st model.Store, info *model.GroupInfo) ([]int64, error) {
	if info.MemberCount > int32(s.o.Limits.BroadcastThreshold) {
		return nil, nil
	}
	return st.ListMemberIDs(ctx, info.ID)
}

// emit delegates event construction; member lists are passed only when already
// loaded for small groups (callers pre-check BroadcastThreshold).
func (s *Service) emit(ctx context.Context, st model.Store, eventType string, info *model.GroupInfo, payload map[string]any, memberIDs []int64) error {
	return st.EnqueueOutbox(ctx, s.event(ctx, eventType, info, payload, memberIDs))
}

// maskAccount desensitizes an account for display.
func maskAccount(account string) string {
	runes := []rune(account)
	if len(runes) == 0 {
		return ""
	}
	if len(runes) <= 2 {
		return string(runes[0]) + "*"
	}
	return string(runes[0]) + "***" + string(runes[len(runes)-1])
}

// Profile returns the group profile plus viewer-specific role/mute state.
func (s *Service) GetGroup(ctx context.Context, req *groupb.GetGroupReq) (*groupb.GetGroupResp, error) {
	if req == nil || req.GroupID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	info, err := s.o.Store.GetGroup(ctx, uint64(req.GroupID))
	if err != nil {
		return nil, s.logErr("GetGroup", err)
	}
	dto := s.viewerDTO(ctx, s.o.Store, info, req.ViewerID)
	return &groupb.GetGroupResp{Group: dto}, nil
}

// GetGroups batch-loads group profiles.
func (s *Service) GetGroups(ctx context.Context, req *groupb.GetGroupsReq) (*groupb.GetGroupsResp, error) {
	if req == nil || len(req.GroupIDs) > 200 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	out := make([]*groupb.GroupDTO, 0, len(req.GroupIDs))
	ids := make([]uint64, 0, len(req.GroupIDs))
	for _, id := range req.GroupIDs {
		if id > 0 {
			ids = append(ids, uint64(id))
		}
	}
	groups, err := s.o.Store.GetGroupsByIDs(ctx, ids)
	if err != nil {
		return nil, s.logErr("GetGroups", err)
	}
	byID := make(map[uint64]*model.GroupInfo, len(groups))
	for i := range groups {
		byID[groups[i].ID] = &groups[i]
	}
	for _, id := range ids {
		if info, ok := byID[id]; ok {
			out = append(out, s.groupDTO(info, 0, 0))
		}
	}
	return &groupb.GetGroupsResp{Groups: out}, nil
}
