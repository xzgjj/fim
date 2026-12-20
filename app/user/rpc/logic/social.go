package logic

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"fim/app/user/rpc/model"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/middleware"
	"fim/pkg/outbox"
	"fim/pkg/redisx"
)

// TopicUserEvent is the Kafka topic every user outbox event targets.
const TopicUserEvent = "im.event.user"

// Event types written to im.event.user (spec3-1 §1.3).
const (
	EventFriendApply   = "friend.apply"
	EventFriendAccept  = "friend.accept"
	EventFriendDelete  = "friend.delete"
	EventUserBlocked   = "user.blocked"
	EventUserUnblocked = "user.unblocked"
	EventUserBanned    = "user.banned"
)

const maxBatchUserIDs = 200

func (s *Service) socialStore() (model.SocialStore, error) {
	if s.opts.Social == nil {
		return nil, errno.New(errno.InternalError, "关系存储未接入")
	}
	return s.opts.Social, nil
}

func (s *Service) event(ctx context.Context, eventType, key string, payload map[string]any) outbox.Event {
	return outbox.Event{
		EventType: eventType, Topic: TopicUserEvent, MsgKey: key, Payload: payload,
		Producer: s.opts.Producer, TraceID: middleware.TraceID(ctx), OccurredAt: s.now(),
	}
}

func (s *Service) logMap(op string, err error) error {
	var biz *errno.Error
	if errors.As(err, &biz) {
		return err
	}
	if errors.Is(err, model.ErrNotFound) {
		return errno.New(errno.UserNotFound, "")
	}
	return s.logInternal(op, err)
}

func validID(id int64) bool { return id > 0 }

// GetUsers batch-loads profiles for group/conversation consumers.
func (s *Service) GetUsers(ctx context.Context, req *userpb.GetUsersReq) (*userpb.GetUsersResp, error) {
	if req == nil || len(req.UserIDs) > maxBatchUserIDs {
		return nil, errno.New(errno.InvalidParam, "")
	}
	ids := make([]uint64, 0, len(req.UserIDs))
	for _, id := range req.UserIDs {
		if id <= 0 {
			return nil, errno.New(errno.InvalidParam, "用户 ID 不合法")
		}
		ids = append(ids, uint64(id))
	}
	social, err := s.socialStore()
	if err != nil {
		return nil, err
	}
	rows, err := social.GetUsers(ctx, ids)
	if err != nil {
		return nil, s.logMap("GetUsers", err)
	}
	out := make([]*userpb.UserDTO, 0, len(rows))
	for i := range rows {
		out = append(out, toDTO(&rows[i]))
	}
	return &userpb.GetUsersResp{Users: out}, nil
}

// SearchUsers finds visible users: account exact first, nickname match after.
func (s *Service) SearchUsers(ctx context.Context, req *userpb.SearchUsersReq) (*userpb.SearchUsersResp, error) {
	if req == nil || !validID(req.ViewerID) {
		return nil, errno.New(errno.InvalidParam, "")
	}
	keyword := strings.TrimSpace(req.Keyword)
	if keyword == "" || utf8.RuneCountInString(keyword) > 64 {
		return nil, errno.New(errno.InvalidParam, "搜索关键词不合法")
	}
	limit := int(req.Limit)
	limit2 := s.CurrentSearchMax()
	if limit <= 0 || limit > limit2 {
		limit = limit2
	}
	social, err := s.socialStore()
	if err != nil {
		return nil, err
	}
	rows, err := social.SearchUsers(ctx, uint64(req.ViewerID), keyword, limit)
	if err != nil {
		return nil, s.logMap("SearchUsers", err)
	}
	out := make([]*userpb.PublicUserDTO, 0, len(rows))
	for i := range rows {
		out = append(out, toPublicDTO(&rows[i]))
	}
	return &userpb.SearchUsersResp{Users: out}, nil
}

// ApplyFriend sends a friend request; a duplicate pending request is idempotent.
func (s *Service) ApplyFriend(ctx context.Context, req *userpb.ApplyFriendReq) (*userpb.ApplyFriendResp, error) {
	if req == nil || !validID(req.FromUserID) || !validID(req.ToUserID) {
		return nil, errno.New(errno.InvalidParam, "")
	}
	if req.FromUserID == req.ToUserID {
		return nil, errno.New(errno.CannotAddSelf, "")
	}
	message := strings.TrimSpace(req.Message)
	if utf8.RuneCountInString(message) > s.opts.FriendMessageMax {
		return nil, errno.New(errno.InvalidParam, "附言过长")
	}
	social, err := s.socialStore()
	if err != nil {
		return nil, err
	}
	if err := s.checkApplyTarget(ctx, social, req); err != nil {
		return nil, err
	}
	from, to, now := uint64(req.FromUserID), uint64(req.ToUserID), s.now()
	requestID, err := s.createFriendRequest(ctx, social, from, to, message, now)
	if err != nil {
		if errors.Is(err, model.ErrDuplicate) {
			return s.resolveFriendRequestRace(ctx, social, from, to)
		}
		return nil, s.logMap("ApplyFriend", err)
	}
	return &userpb.ApplyFriendResp{RequestID: requestID}, nil
}

// resolveFriendRequestRace handles a concurrent insert that won the
// uk_pending active_key index: the pending row is read outside the failed
// transaction snapshot so both callers receive the same request id.
func (s *Service) resolveFriendRequestRace(ctx context.Context, social model.SocialStore, from, to uint64) (*userpb.ApplyFriendResp, error) {
	existing, err := social.PendingRequest(ctx, from, to)
	if err != nil {
		return nil, s.logMap("ApplyFriend resolve duplicate", err)
	}
	if existing == nil {
		return nil, errno.New(errno.InternalError, "好友申请状态冲突")
	}
	return &userpb.ApplyFriendResp{RequestID: int64(existing.ID)}, nil
}

func (s *Service) checkApplyTarget(ctx context.Context, social model.SocialStore, req *userpb.ApplyFriendReq) error {
	targets, err := social.GetUsers(ctx, []uint64{uint64(req.ToUserID)})
	if err != nil {
		return s.logMap("ApplyFriend target", err)
	}
	if len(targets) == 0 {
		return errno.New(errno.UserNotFound, "")
	}
	if targets[0].Status != model.StatusNormal {
		return errno.New(errno.UserBanned, "")
	}
	if ok, err := social.IsFriend(ctx, uint64(req.FromUserID), uint64(req.ToUserID)); err != nil {
		return s.logMap("ApplyFriend friend check", err)
	} else if ok {
		return errno.New(errno.AlreadyFriends, "")
	}
	if blocked, err := social.HasBlockEither(ctx, uint64(req.FromUserID), uint64(req.ToUserID)); err != nil {
		return s.logMap("ApplyFriend block check", err)
	} else if blocked {
		return errno.New(errno.BlockedRelation, "")
	}
	return nil
}

func (s *Service) createFriendRequest(ctx context.Context, social model.SocialStore, from, to uint64, message string, now time.Time) (int64, error) {
	var requestID int64
	err := social.Transaction(ctx, func(tx model.SocialStore) error {
		existing, err := tx.PendingRequest(ctx, from, to)
		if err != nil {
			return err
		}
		if existing != nil {
			requestID = int64(existing.ID)
			return nil
		}
		activeKey := strconv.FormatUint(from, 10) + ":" + strconv.FormatUint(to, 10)
		row := &model.FriendRequest{
			ID: uint64(s.nextID()), FromUserID: from, ToUserID: to,
			Message: message, Status: model.ReqPending, ActiveKey: &activeKey, CreatedAt: now,
		}
		if err := tx.CreateFriendRequest(ctx, row); err != nil {
			return err
		}
		requestID = int64(row.ID)
		return tx.EnqueueOutbox(ctx, s.event(ctx, EventFriendApply, strconv.FormatUint(to, 10), map[string]any{
			"requestId": row.ID, "fromUserId": from, "toUserId": to, "message": message,
		}))
	})
	return requestID, err
}

// HandleFriendRequest accepts or rejects a received pending request.
func (s *Service) HandleFriendRequest(ctx context.Context, req *userpb.HandleFriendRequestReq) (*userpb.HandleFriendRequestResp, error) {
	if req == nil || !validID(req.UserID) || !validID(req.RequestID) || (req.Action != "accept" && req.Action != "reject") {
		return nil, errno.New(errno.InvalidParam, "")
	}
	social, err := s.socialStore()
	if err != nil {
		return nil, err
	}
	now := s.now()
	status := model.ReqRejected
	if req.Action == "accept" {
		status = model.ReqAccepted
	}
	err = social.Transaction(ctx, func(tx model.SocialStore) error {
		row, err := tx.LockRequest(ctx, uint64(req.RequestID))
		if err != nil || row.ToUserID != uint64(req.UserID) || row.Status != model.ReqPending {
			return errno.New(errno.FriendRequestNotFound, "")
		}
		if err := tx.UpdateRequestStatus(ctx, row.ID, status, now); err != nil {
			return err
		}
		if status == model.ReqAccepted {
			if err := tx.InsertFriendPair(ctx, row.FromUserID, row.ToUserID, now); err != nil {
				return err
			}
		}
		return tx.EnqueueOutbox(ctx, s.event(ctx, EventFriendAccept, strconv.FormatUint(row.FromUserID, 10), map[string]any{
			"requestId": row.ID, "fromUserId": row.FromUserID, "toUserId": row.ToUserID, "result": req.Action,
		}))
	})
	if err != nil {
		return nil, s.logMap("HandleFriendRequest", err)
	}
	return &userpb.HandleFriendRequestResp{RequestID: req.RequestID, Status: int32(status)}, nil
}

// CancelFriendRequest withdraws a pending request sent by the caller.
func (s *Service) CancelFriendRequest(ctx context.Context, req *userpb.CancelFriendRequestReq) (*userpb.CancelFriendRequestResp, error) {
	if req == nil || !validID(req.UserID) || !validID(req.RequestID) {
		return nil, errno.New(errno.InvalidParam, "")
	}
	social, err := s.socialStore()
	if err != nil {
		return nil, err
	}
	now := s.now()
	err = social.Transaction(ctx, func(tx model.SocialStore) error {
		row, err := tx.LockRequest(ctx, uint64(req.RequestID))
		if err != nil || row.FromUserID != uint64(req.UserID) || row.Status != model.ReqPending {
			return errno.New(errno.FriendRequestNotFound, "")
		}
		return tx.UpdateRequestStatus(ctx, row.ID, model.ReqCanceled, now)
	})
	if err != nil {
		return nil, s.logMap("CancelFriendRequest", err)
	}
	return &userpb.CancelFriendRequestResp{}, nil
}

// DeleteFriend removes both friendship rows (idempotent) and notifies both sides.
func (s *Service) DeleteFriend(ctx context.Context, req *userpb.DeleteFriendReq) (*userpb.DeleteFriendResp, error) {
	if req == nil || !validID(req.UserID) || !validID(req.FriendID) {
		return nil, errno.New(errno.InvalidParam, "")
	}
	social, err := s.socialStore()
	if err != nil {
		return nil, err
	}
	err = social.Transaction(ctx, func(tx model.SocialStore) error {
		if err := tx.DeleteFriendPair(ctx, uint64(req.UserID), uint64(req.FriendID)); err != nil {
			return err
		}
		return tx.EnqueueOutbox(ctx, s.event(ctx, EventFriendDelete, strconv.FormatInt(req.UserID, 10), map[string]any{
			"operatorId": req.UserID, "friendId": req.FriendID,
		}))
	})
	if err != nil {
		return nil, s.logMap("DeleteFriend", err)
	}
	return &userpb.DeleteFriendResp{}, nil
}

// ListFriends pages the caller's friends with aliases.
func (s *Service) ListFriends(ctx context.Context, req *userpb.ListFriendsReq) (*userpb.ListFriendsResp, error) {
	if req == nil || !validID(req.UserID) {
		return nil, errno.New(errno.InvalidParam, "")
	}
	social, err := s.socialStore()
	if err != nil {
		return nil, err
	}
	page, size := s.normalizePage(req.Page, req.PageSize)
	rows, err := social.ListFriends(ctx, uint64(req.UserID), (page-1)*size, size+1)
	if err != nil {
		return nil, s.logMap("ListFriends", err)
	}
	hasMore := len(rows) > size
	if hasMore {
		rows = rows[:size]
	}
	items := make([]*userpb.FriendDTO, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		items = append(items, &userpb.FriendDTO{
			UserID: int64(r.UserID), Account: maskAccount(r.Account), Nickname: r.Nickname,
			AvatarFileID: int64(r.AvatarFileID), Signature: r.Signature, Alias: r.Alias,
			BlockedByMe: r.BlockedByMe,
		})
	}
	return &userpb.ListFriendsResp{Items: items, HasMore: hasMore}, nil
}

// ListFriendIDs returns active friend ids (consumed by presence fan-out).
func (s *Service) ListFriendIDs(ctx context.Context, req *userpb.ListFriendIDsReq) (*userpb.ListFriendIDsResp, error) {
	if req == nil || !validID(req.UserID) {
		return nil, errno.New(errno.InvalidParam, "")
	}
	if _, err := s.opts.Store.Get(ctx, uint64(req.UserID)); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, errno.New(errno.UserNotFound, "")
		}
		return nil, s.logInternal("ListFriendIDs", err)
	}
	social, err := s.socialStore()
	if err != nil {
		return nil, err
	}
	ids, err := social.ListFriendIDs(ctx, uint64(req.UserID))
	if err != nil {
		return nil, s.logMap("ListFriendIDs", err)
	}
	if ids == nil {
		ids = []int64{}
	}
	return &userpb.ListFriendIDsResp{UserIDs: ids}, nil
}

// ListFriendRequests lists received or sent friend requests.
func (s *Service) ListFriendRequests(ctx context.Context, req *userpb.ListFriendRequestsReq) (*userpb.ListFriendRequestsResp, error) {
	if req == nil || !validID(req.UserID) || (req.Type != "received" && req.Type != "sent") {
		return nil, errno.New(errno.InvalidParam, "")
	}
	var status *int8
	if req.Status != nil {
		if *req.Status < int32(model.ReqPending) || *req.Status > int32(model.ReqExpired) {
			return nil, errno.New(errno.InvalidParam, "申请状态不合法")
		}
		v := int8(*req.Status)
		status = &v
	}
	social, err := s.socialStore()
	if err != nil {
		return nil, err
	}
	page, size := s.normalizePage(req.Page, req.PageSize)
	rows, err := social.ListRequests(ctx, uint64(req.UserID), req.Type == "received", status, (page-1)*size, size+1)
	if err != nil {
		return nil, s.logMap("ListFriendRequests", err)
	}
	hasMore := len(rows) > size
	if hasMore {
		rows = rows[:size]
	}
	items := make([]*userpb.FriendRequestDTO, 0, len(rows))
	for i := range rows {
		items = append(items, toRequestDTO(&rows[i]))
	}
	return &userpb.ListFriendRequestsResp{Items: items, HasMore: hasMore}, nil
}

// BlockUser adds target to the caller's blocklist (idempotent).
func (s *Service) BlockUser(ctx context.Context, req *userpb.BlockUserReq) (*userpb.BlockUserResp, error) {
	if req == nil || !validID(req.UserID) || !validID(req.TargetID) || req.UserID == req.TargetID {
		return nil, errno.New(errno.InvalidParam, "")
	}
	social, err := s.socialStore()
	if err != nil {
		return nil, err
	}
	targets, err := social.GetUsers(ctx, []uint64{uint64(req.TargetID)})
	if err != nil {
		return nil, s.logMap("BlockUser target", err)
	}
	if len(targets) == 0 {
		return nil, errno.New(errno.UserNotFound, "")
	}
	now := s.now()
	err = social.Transaction(ctx, func(tx model.SocialStore) error {
		inserted, err := tx.CreateBlock(ctx, uint64(req.UserID), uint64(req.TargetID), now)
		if err != nil || !inserted {
			return err
		}
		return tx.EnqueueOutbox(ctx, s.event(ctx, EventUserBlocked, strconv.FormatInt(req.UserID, 10), map[string]any{
			"operatorId": req.UserID, "blockedUserId": req.TargetID,
		}))
	})
	if err != nil {
		return nil, s.logMap("BlockUser", err)
	}
	return &userpb.BlockUserResp{}, nil
}

// UnblockUser removes target from the caller's blocklist (idempotent).
func (s *Service) UnblockUser(ctx context.Context, req *userpb.UnblockUserReq) (*userpb.UnblockUserResp, error) {
	if req == nil || !validID(req.UserID) || !validID(req.TargetID) {
		return nil, errno.New(errno.InvalidParam, "")
	}
	social, err := s.socialStore()
	if err != nil {
		return nil, err
	}
	err = social.Transaction(ctx, func(tx model.SocialStore) error {
		deleted, err := tx.DeleteBlock(ctx, uint64(req.UserID), uint64(req.TargetID))
		if err != nil || !deleted {
			return err
		}
		return tx.EnqueueOutbox(ctx, s.event(ctx, EventUserUnblocked, strconv.FormatInt(req.UserID, 10), map[string]any{
			"operatorId": req.UserID, "blockedUserId": req.TargetID,
		}))
	})
	if err != nil {
		return nil, s.logMap("UnblockUser", err)
	}
	return &userpb.UnblockUserResp{}, nil
}

// IsFriend is a point lookup of the accepted friend relation (used by the
// gateway call policy instead of loading the whole friend list).
func (s *Service) IsFriend(ctx context.Context, req *userpb.IsFriendReq) (*userpb.IsFriendResp, error) {
	if req == nil {
		return nil, errno.New(errno.InvalidParam, "")
	}
	return relationRPC(s, ctx, "IsFriend", req.UserID, req.FriendID,
		model.SocialStore.IsFriend,
		func(ok bool) *userpb.IsFriendResp { return &userpb.IsFriendResp{IsFriend: ok} })
}

// relationRPC validates ids and wraps a boolean social lookup into a typed
// response; it is the shared error-mapping path for 0/1 relation RPCs.
func relationRPC[Resp any](s *Service, ctx context.Context, op string, a, b int64,
	lookup func(model.SocialStore, context.Context, uint64, uint64) (bool, error),
	wrap func(bool) *Resp) (*Resp, error) {
	if !validID(a) || !validID(b) {
		return nil, errno.New(errno.InvalidParam, "")
	}
	social, err := s.socialStore()
	if err != nil {
		return nil, err
	}
	ok, err := lookup(social, ctx, uint64(a), uint64(b))
	if err != nil {
		return nil, s.logMap(op, err)
	}
	return wrap(ok), nil
}

// IsBlocked reports whether either direction has a block relation.
func (s *Service) IsBlocked(ctx context.Context, req *userpb.IsBlockedReq) (*userpb.IsBlockedResp, error) {
	if req == nil {
		return nil, errno.New(errno.InvalidParam, "")
	}
	return relationRPC(s, ctx, "IsBlocked", req.UserID, req.OtherID,
		model.SocialStore.HasBlockEither,
		func(blocked bool) *userpb.IsBlockedResp { return &userpb.IsBlockedResp{Blocked: blocked} })
}

// IsBlockedBatch reports which other users have a block relation in either
// direction with UserID, using one query for up to 500 targets.
func (s *Service) IsBlockedBatch(ctx context.Context, req *userpb.IsBlockedBatchReq) (*userpb.IsBlockedBatchResp, error) {
	if req == nil || !validID(req.UserID) || len(req.OtherIDs) > 500 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	seen := make(map[uint64]bool, len(req.OtherIDs))
	targets := make([]uint64, 0, len(req.OtherIDs))
	for _, id := range req.OtherIDs {
		if !validID(id) {
			return nil, errno.New(errno.InvalidParam, "")
		}
		if !seen[uint64(id)] {
			seen[uint64(id)] = true
			targets = append(targets, uint64(id))
		}
	}
	if len(targets) == 0 {
		return &userpb.IsBlockedBatchResp{}, nil
	}
	social, err := s.socialStore()
	if err != nil {
		return nil, err
	}
	ids, err := social.BlockedTargets(ctx, uint64(req.UserID), targets)
	if err != nil {
		return nil, s.logMap("IsBlockedBatch", err)
	}
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		out = append(out, int64(id))
	}
	return &userpb.IsBlockedBatchResp{BlockedIDs: out}, nil
}

// AdminSetUserStatus bans (1) or restores (0) a profile.
func (s *Service) AdminSetUserStatus(ctx context.Context, req *userpb.AdminSetUserStatusReq) (*userpb.AdminSetUserStatusResp, error) {
	if _, err := s.admin.Authorize(ctx); err != nil {
		return nil, err
	}
	if req == nil || !validID(req.UserID) || (req.Status != int32(model.StatusNormal) && req.Status != int32(model.StatusBanned)) {
		return nil, errno.New(errno.InvalidParam, "")
	}
	social, err := s.socialStore()
	if err != nil {
		return nil, err
	}
	if err := social.SetStatus(ctx, uint64(req.UserID), int8(req.Status), s.now()); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, errno.New(errno.UserNotFound, "")
		}
		return nil, s.logInternal("AdminSetUserStatus", err)
	}
	got, err := s.opts.Store.Get(ctx, uint64(req.UserID))
	if err != nil {
		return nil, s.logMap("AdminSetUserStatus reload", err)
	}
	return &userpb.AdminSetUserStatusResp{User: toDTO(got)}, nil
}

// AdminListUsers lists profiles with keyword/status filters.
func (s *Service) AdminListUsers(ctx context.Context, req *userpb.AdminListUsersReq) (*userpb.AdminListUsersResp, error) {
	if _, err := s.admin.Authorize(ctx); err != nil {
		return nil, err
	}
	if req == nil {
		return nil, errno.New(errno.InvalidParam, "")
	}
	var status *int8
	if req.Status != nil {
		if *req.Status != int32(model.StatusNormal) && *req.Status != int32(model.StatusBanned) {
			return nil, errno.New(errno.InvalidParam, "")
		}
		v := int8(*req.Status)
		status = &v
	}
	social, err := s.socialStore()
	if err != nil {
		return nil, err
	}
	page, size := s.normalizePage(req.Page, req.PageSize)
	rows, total, err := social.ListUsers(ctx, strings.TrimSpace(req.Keyword), status, (page-1)*size, size)
	if err != nil {
		return nil, s.logInternal("AdminListUsers", err)
	}
	items := make([]*userpb.UserDTO, 0, len(rows))
	for i := range rows {
		items = append(items, toDTO(&rows[i]))
	}
	return &userpb.AdminListUsersResp{Items: items, Total: total, HasMore: int64((page-1)*size+len(rows)) < total}, nil
}

// ExpireFriendRequests marks pending requests older than friend.request_ttl expired.
func (s *Service) ExpireFriendRequests(ctx context.Context) (int64, error) {
	social, err := s.socialStore()
	if err != nil {
		return 0, err
	}
	n, err := social.ExpireRequests(ctx, s.now().Add(-s.opts.FriendRequestTTL))
	if err != nil {
		return 0, s.logInternal("ExpireFriendRequests", err)
	}
	return n, nil
}

// authEnvelope mirrors outbox.Envelope for consumed auth events.
type authEnvelope struct {
	EventID   string          `json:"eventId"`
	EventType string          `json:"eventType"`
	Payload   json.RawMessage `json:"payload"`
}

// ConsumeAuthEvent consumes one im.event.auth record; only user.banned matters.
// Duplicate deliveries are suppressed with im:consumed:{eventId}.
func (s *Service) ConsumeAuthEvent(ctx context.Context, raw []byte) error {
	var env authEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return errno.New(errno.InvalidParam, "事件格式错误")
	}
	if env.EventType != EventUserBanned {
		return nil
	}
	if s.opts.Redis != nil && env.EventID != "" {
		done, err := redisx.IsConsumed(ctx, s.opts.Redis, env.EventID)
		if err != nil {
			return err
		}
		if done {
			return nil
		}
	}
	var payload struct {
		UserID int64 `json:"userId"`
	}
	if err := json.Unmarshal(env.Payload, &payload); err != nil {
		return errno.New(errno.InvalidParam, "事件载荷错误")
	}
	if payload.UserID <= 0 {
		return nil
	}
	social, err := s.socialStore()
	if err != nil {
		return s.logInternal("ConsumeAuthEvent", err)
	}
	if err := social.SetStatus(ctx, uint64(payload.UserID), model.StatusBanned, s.now()); err != nil && !errors.Is(err, model.ErrNotFound) {
		return s.logInternal("ConsumeAuthEvent", err)
	}
	if s.opts.Redis != nil && env.EventID != "" {
		if err := redisx.MarkConsumed(ctx, s.opts.Redis, env.EventID, s.opts.ConsumedDedupTTL); err != nil {
			s.opts.Logger.Warn("mark auth event consumed failed", slog.Any("error", err))
		}
	}
	return nil
}

func (s *Service) normalizePage(page, size int32) (int, int) {
	p := int(page)
	if p < 1 {
		p = 1
	}
	sz := int(size)
	if sz <= 0 || sz > s.opts.PageMax {
		sz = s.opts.PageMax
	}
	return p, sz
}

func toPublicDTO(u *model.User) *userpb.PublicUserDTO {
	return &userpb.PublicUserDTO{
		UserID: int64(u.ID), Account: maskAccount(u.Account), Nickname: u.Nickname,
		AvatarFileID: int64(u.AvatarFileID), Signature: u.Signature,
	}
}

func toRequestDTO(r *model.RequestView) *userpb.FriendRequestDTO {
	dto := &userpb.FriendRequestDTO{
		RequestID: int64(r.ID), FromUserID: int64(r.FromUserID), ToUserID: int64(r.ToUserID),
		Message: r.Message, Status: int32(r.Status), CreatedAt: r.CreatedAt.UnixMilli(),
		FromNickname: r.FromNickname, FromAccount: maskAccount(r.FromAccount),
		ToNickname: r.ToNickname, ToAccount: maskAccount(r.ToAccount),
	}
	if r.HandledAt != nil {
		dto.HandledAt = r.HandledAt.UnixMilli()
	}
	return dto
}

// maskAccount keeps the first and last rune, masking the middle.
func maskAccount(account string) string {
	runes := []rune(account)
	switch len(runes) {
	case 0:
		return ""
	case 1, 2:
		return string(runes[0]) + "*"
	default:
		return string(runes[0]) + "***" + string(runes[len(runes)-1])
	}
}
