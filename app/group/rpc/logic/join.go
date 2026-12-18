package logic

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"fim/app/group/rpc/model"
	groupb "fim/app/group/rpc/pb"
	"fim/pkg/errno"
)

// errPendingJoinRace signals a concurrent insert won the active_key unique
// index while the current transaction snapshot still cannot see that row.
// ApplyJoin retries the read outside the transaction before surfacing an error.
var errPendingJoinRace = errors.New("group: pending join request race")

// ApplyJoin creates a pending join request (idempotent per group+user).
func (s *Service) ApplyJoin(ctx context.Context, req *groupb.ApplyJoinReq) (*groupb.ApplyJoinResp, error) {
	if req == nil || req.UserID <= 0 || req.GroupID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	message := strings.TrimSpace(req.Message)
	if utf8.RuneCountInString(message) > s.o.Limits.ApplyMessageMax {
		return nil, errno.New(errno.InvalidParam, "附言过长")
	}
	var requestID int64
	err := s.o.Store.Transaction(ctx, func(tx model.Store) error {
		var txErr error
		requestID, txErr = s.applyJoinTx(ctx, tx, req, message)
		return txErr
	})
	if err != nil {
		if errors.Is(err, errPendingJoinRace) {
			if dup, qErr := s.o.Store.PendingJoinRequest(ctx, uint64(req.GroupID), uint64(req.UserID)); qErr == nil && dup != nil {
				return &groupb.ApplyJoinResp{RequestID: int64(dup.ID)}, nil
			}
		}
		return nil, s.logErr("ApplyJoin", err)
	}
	return &groupb.ApplyJoinResp{RequestID: requestID}, nil
}

func (s *Service) applyJoinTx(ctx context.Context, tx model.Store, req *groupb.ApplyJoinReq, message string) (int64, error) {
	info, err := tx.GetGroup(ctx, uint64(req.GroupID))
	if err != nil {
		return 0, s.logErr("ApplyJoin group", err)
	}
	if info.Status != model.GroupActive {
		return 0, errno.New(errno.GroupDisbanded, "")
	}
	if m, mErr := tx.GetMember(ctx, info.ID, uint64(req.UserID)); mErr == nil && m.Status == model.MemberActive {
		return 0, errno.New(errno.InvalidParam, "已是群成员")
	}
	if existing, err := tx.PendingJoinRequest(ctx, info.ID, uint64(req.UserID)); err != nil {
		return 0, err
	} else if existing != nil {
		return int64(existing.ID), nil
	}
	requestID, err := s.createJoinRequest(ctx, tx, info, req.UserID, message)
	if err != nil {
		if errors.Is(err, model.ErrDuplicate) {
			return s.pendingJoinID(ctx, tx, info.ID, uint64(req.UserID))
		}
		return 0, err
	}
	return requestID, nil
}

func (s *Service) pendingJoinID(ctx context.Context, tx model.Store, groupID, userID uint64) (int64, error) {
	dup, err := tx.PendingJoinRequest(ctx, groupID, userID)
	if err != nil {
		return 0, err
	}
	if dup == nil {
		return 0, errPendingJoinRace
	}
	return int64(dup.ID), nil
}

func (s *Service) createJoinRequest(ctx context.Context, tx model.Store, info *model.GroupInfo,
	userID int64, message string) (int64, error) {
	now := s.o.Now()
	row := &model.GroupJoinRequest{
		ID: uint64(s.o.IDs()), GroupID: info.ID, UserID: uint64(userID),
		Message: message, Status: model.JoinPending, ActiveKey: joinActiveKey(info.ID, uint64(userID)),
		CreatedAt: now,
	}
	if err := tx.CreateJoinRequest(ctx, row); err != nil {
		return 0, err
	}
	members, err := tx.ListActiveMembers(ctx, info.ID)
	if err != nil {
		return 0, err
	}
	managerIDs := make([]int64, 0, len(members))
	for i := range members {
		if members[i].Role == model.RoleOwner || members[i].Role == model.RoleAdmin {
			managerIDs = append(managerIDs, int64(members[i].UserID))
		}
	}
	if err := s.emit(ctx, tx, EventJoinApplied, info, map[string]any{
		"operatorId": userID, "userId": userID, "requestId": int64(row.ID), "message": message,
		"managerIds": managerIDs,
	}, managerIDs); err != nil {
		return 0, err
	}
	return int64(row.ID), nil
}

func joinActiveKey(groupID, userID uint64) *string {
	v := strconv.FormatUint(groupID, 10) + ":" + strconv.FormatUint(userID, 10)
	return &v
}

// HandleJoinRequest lets the owner/admin accept or reject a pending request.
func (s *Service) HandleJoinRequest(ctx context.Context, req *groupb.HandleJoinRequestReq) (*groupb.HandleJoinRequestResp, error) {
	if req == nil || req.OperatorID <= 0 || req.RequestID <= 0 || (req.Action != "accept" && req.Action != "reject") {
		return nil, errno.New(errno.InvalidParam, "")
	}
	status := model.JoinRejected
	if req.Action == "accept" {
		status = model.JoinAccepted
	}
	err := s.o.Store.Transaction(ctx, func(tx model.Store) error {
		return s.handleJoinTx(ctx, tx, req, status)
	})
	if err != nil {
		return nil, s.logErr("HandleJoinRequest", err)
	}
	return &groupb.HandleJoinRequestResp{RequestID: req.RequestID, Status: int32(status)}, nil
}

func (s *Service) handleJoinTx(ctx context.Context, tx model.Store, req *groupb.HandleJoinRequestReq, status int8) error {
	row, err := tx.LockJoinRequest(ctx, uint64(req.RequestID))
	if err != nil || row.Status != model.JoinPending {
		return errno.New(errno.JoinRequestNotFound, "")
	}
	info, err := tx.LockGroup(ctx, row.GroupID)
	if err != nil {
		return s.logErr("HandleJoinRequest lock group", err)
	}
	if _, err := s.requireOperatorMember(ctx, tx, info, req.OperatorID, model.RoleOwner, model.RoleAdmin); err != nil {
		return err
	}
	now := s.o.Now()
	if status == model.JoinRejected {
		if err := tx.UpdateJoinRequest(ctx, row.ID, status, uint64(req.OperatorID), now); err != nil {
			return err
		}
		return s.emit(ctx, tx, EventJoinRejected, info, map[string]any{
			"operatorId": req.OperatorID, "targetId": int64(row.UserID), "userId": int64(row.UserID),
			"requestId": int64(row.ID),
		}, []int64{int64(row.UserID)})
	}
	return s.acceptJoin(ctx, tx, info, row, req.OperatorID, now)
}

func (s *Service) acceptJoin(ctx context.Context, tx model.Store, info *model.GroupInfo, row *model.GroupJoinRequest, operatorID int64, now time.Time) error {
	existing, err := tx.GetMember(ctx, info.ID, row.UserID)
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		return err
	}
	added := false
	if existing == nil || existing.Status != model.MemberActive {
		if int(info.MemberCount)+1 > s.o.Limits.MaxMember {
			return errno.New(errno.GroupMemberFull, "群成员已达上限")
		}
		if err := s.upsertInvitedMember(ctx, tx, info.ID, int64(row.UserID), now); err != nil {
			return err
		}
		if err := tx.UpdateGroup(ctx, info.ID, map[string]any{"member_count": info.MemberCount + 1}, now); err != nil {
			return err
		}
		info.MemberCount++
		added = true
	}
	if err := tx.UpdateJoinRequest(ctx, row.ID, model.JoinAccepted, uint64(operatorID), now); err != nil {
		return err
	}
	if !added {
		return nil
	}
	memberIDs, err := tx.ListMemberIDs(ctx, info.ID)
	if err != nil {
		return err
	}
	return s.emit(ctx, tx, EventMemberJoined, info, map[string]any{
		"operatorId": operatorID, "targetId": int64(row.UserID),
		"userIds": []int64{int64(row.UserID)}, "requestId": int64(row.ID),
	}, memberIDs)
}

// ListJoinRequests lists join requests received by managed groups or sent by me.
func (s *Service) ListJoinRequests(ctx context.Context, req *groupb.ListJoinRequestsReq) (*groupb.ListJoinRequestsResp, error) {
	if req == nil || req.UserID <= 0 || (req.Type != "received" && req.Type != "sent") {
		return nil, errno.New(errno.InvalidParam, "")
	}
	var status *int8
	if req.Status != nil {
		if *req.Status < int32(model.JoinPending) || *req.Status > int32(model.JoinRejected) {
			return nil, errno.New(errno.InvalidParam, "申请状态不合法")
		}
		v := int8(*req.Status)
		status = &v
	}
	page, size := s.normalizePage(req.Page, req.PageSize)
	offset := (page - 1) * size
	var rows []model.JoinRequestRow
	var err error
	if req.Type == "received" {
		rows, err = s.o.Store.ListJoinRequestsReceived(ctx, uint64(req.UserID), status, offset, size+1)
	} else {
		rows, err = s.o.Store.ListJoinRequestsSent(ctx, uint64(req.UserID), status, offset, size+1)
	}
	if err != nil {
		return nil, s.logErr("ListJoinRequests", err)
	}
	hasMore := len(rows) > size
	if hasMore {
		rows = rows[:size]
	}
	userIDs := make([]int64, 0, len(rows))
	for i := range rows {
		userIDs = append(userIDs, int64(rows[i].UserID))
	}
	users, err := s.loadUsers(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	items := make([]*groupb.JoinRequestDTO, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		u := users[int64(r.UserID)]
		dto := &groupb.JoinRequestDTO{
			RequestID: int64(r.ID), GroupID: int64(r.GroupID), GroupName: r.GroupName,
			UserID: int64(r.UserID), Nickname: u.Nickname, Account: maskAccount(u.Account),
			InviterID: int64(r.InviterID), Message: r.Message, Status: int32(r.Status),
			CreatedAt: r.CreatedAt.UnixMilli(),
		}
		if r.HandledAt != nil {
			dto.HandledAt = r.HandledAt.UnixMilli()
		}
		items = append(items, dto)
	}
	return &groupb.ListJoinRequestsResp{Items: items, HasMore: hasMore}, nil
}
