package logic

import (
	"context"
	"errors"
	"strings"
	"time"

	"fim/app/group/rpc/model"
	groupb "fim/app/group/rpc/pb"
	"fim/pkg/errno"
)

func muteUntilMillis(t *time.Time) int64 {
	if t == nil {
		return 0
	}
	return t.UnixMilli()
}

// ListMembers pages active members with profile data; keyword matches nickname,
// account, group nickname or user id.
func (s *Service) ListMembers(ctx context.Context, req *groupb.ListMembersReq) (*groupb.ListMembersResp, error) {
	if req == nil || req.GroupID <= 0 || req.ViewerID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	info, err := s.o.Store.GetGroup(ctx, uint64(req.GroupID))
	if err != nil {
		return nil, s.logErr("ListMembers group", err)
	}
	viewer, err := s.o.Store.GetMember(ctx, info.ID, uint64(req.ViewerID))
	if err != nil || viewer.Status != model.MemberActive {
		return nil, errno.New(errno.NotGroupMember, "")
	}
	page, size := s.normalizePage(req.Page, req.PageSize)
	offset := (page - 1) * size
	kw := strings.ToLower(strings.TrimSpace(req.Keyword))
	if kw == "" {
		return s.listMembersPage(ctx, info.ID, offset, size)
	}
	return s.listMembersByKeyword(ctx, info.ID, req.Keyword, offset, size)
}

func (s *Service) listMembersPage(ctx context.Context, groupID uint64, offset, size int) (*groupb.ListMembersResp, error) {
	rows, err := s.o.Store.ListActiveMembersPage(ctx, groupID, offset, size+1)
	if err != nil {
		return nil, s.logErr("ListMembers", err)
	}
	hasMore := len(rows) > size
	if hasMore {
		rows = rows[:size]
	}
	users, err := s.loadUsers(ctx, memberRowIDs(rows))
	if err != nil {
		return nil, err
	}
	return &groupb.ListMembersResp{Items: s.buildMemberDTOs(rows, users), HasMore: hasMore}, nil
}

func (s *Service) listMembersByKeyword(ctx context.Context, groupID uint64, keyword string, offset, size int) (*groupb.ListMembersResp, error) {
	rows, err := s.o.Store.ListActiveMembers(ctx, groupID)
	if err != nil {
		return nil, s.logErr("ListMembers", err)
	}
	users, err := s.loadUsers(ctx, memberRowIDs(rows))
	if err != nil {
		return nil, err
	}
	filtered := filterMembers(s.buildMemberDTOs(rows, users), keyword)
	return pageMembers(filtered, offset, size), nil
}

func memberRowIDs(rows []model.GroupMember) []int64 {
	ids := make([]int64, 0, len(rows))
	for i := range rows {
		ids = append(ids, int64(rows[i].UserID))
	}
	return ids
}

func pageMembers(items []*groupb.GroupMemberDTO, offset, size int) *groupb.ListMembersResp {
	if offset >= len(items) {
		return &groupb.ListMembersResp{Items: []*groupb.GroupMemberDTO{}}
	}
	end := offset + size
	if end > len(items) {
		end = len(items)
	}
	return &groupb.ListMembersResp{Items: items[offset:end], HasMore: end < len(items)}
}

func (s *Service) buildMemberDTOs(rows []model.GroupMember, users map[int64]UserInfo) []*groupb.GroupMemberDTO {
	out := make([]*groupb.GroupMemberDTO, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		u := users[int64(r.UserID)]
		out = append(out, &groupb.GroupMemberDTO{
			GroupID: int64(r.GroupID), UserID: int64(r.UserID), Account: maskAccount(u.Account),
			Nickname: u.Nickname, AvatarFileID: u.AvatarFileID, Role: int32(r.Role),
			Status: int32(r.Status), MuteUntil: muteUntilMillis(r.MuteUntil),
			NicknameInGroup: r.NicknameInGrp, JoinedAt: r.JoinedAt.UnixMilli(),
		})
	}
	return out
}

func filterMembers(items []*groupb.GroupMemberDTO, keyword string) []*groupb.GroupMemberDTO {
	kw := strings.ToLower(strings.TrimSpace(keyword))
	if kw == "" {
		return items
	}
	out := make([]*groupb.GroupMemberDTO, 0, len(items))
	for _, m := range items {
		if strings.Contains(strings.ToLower(m.Nickname), kw) ||
			strings.Contains(strings.ToLower(m.NicknameInGroup), kw) ||
			strings.Contains(strings.ToLower(m.Account), kw) ||
			strings.Contains(int64String(m.UserID), kw) {
			out = append(out, m)
		}
	}
	return out
}

func int64String(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// checkInviteCandidates validates invitees before acquiring the group lock.
func (s *Service) checkInviteCandidates(ctx context.Context, req *groupb.InviteMembersReq) ([]int64, error) {
	candidates, err := s.normalizeInvitees(req.UserIDs, req.OperatorID)
	if err != nil {
		return nil, err
	}
	if len(candidates)+1 > s.CurrentMaxMember() {
		return nil, errno.New(errno.GroupMemberFull, "群成员已达上限")
	}
	users, err := s.loadUsers(ctx, candidates)
	if err != nil {
		return nil, err
	}
	if err := s.checkUsersUsable(candidates, users); err != nil {
		return nil, err
	}
	if err := s.checkNotBlocked(ctx, req.OperatorID, candidates); err != nil {
		return nil, err
	}
	return candidates, nil
}

// InviteMembers adds users to a group (any active member may invite).
func (s *Service) InviteMembers(ctx context.Context, req *groupb.InviteMembersReq) (*groupb.InviteMembersResp, error) {
	if req == nil || req.OperatorID <= 0 || req.GroupID <= 0 || len(req.UserIDs) == 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	candidates, err := s.checkInviteCandidates(ctx, req)
	if err != nil {
		return nil, err
	}
	var added int
	err = s.o.Store.Transaction(ctx, func(tx model.Store) error {
		var txErr error
		added, txErr = s.inviteInTx(ctx, tx, req, candidates)
		return txErr
	})
	if err != nil {
		return nil, s.logErr("InviteMembers", err)
	}
	return &groupb.InviteMembersResp{Added: int32(added)}, nil
}

func (s *Service) inviteInTx(ctx context.Context, tx model.Store, req *groupb.InviteMembersReq, candidates []int64) (int, error) {
	info, err := tx.LockGroup(ctx, uint64(req.GroupID))
	if err != nil {
		return 0, s.logErr("InviteMembers lock", err)
	}
	if _, err := s.requireOperatorMember(ctx, tx, info, req.OperatorID, model.RoleOwner, model.RoleAdmin, model.RoleUser); err != nil {
		return 0, err
	}
	now := s.o.Now()
	plans, err := s.prepareInviteRows(ctx, tx, info.ID, candidates, now)
	if err != nil {
		return 0, err
	}
	if int(info.MemberCount)+len(plans) > s.CurrentMaxMember() {
		return 0, errno.New(errno.GroupMemberFull, "群成员已达上限")
	}
	return s.addInvitedRows(ctx, tx, info, req.OperatorID, plans, now)
}

type invitePlan struct {
	uid      int64
	existing *model.GroupMember
}

func (s *Service) addInvitedRows(ctx context.Context, tx model.Store, info *model.GroupInfo,
	operatorID int64, plans []invitePlan, now time.Time) (int, error) {
	toAdd := make([]int64, 0, len(plans))
	for _, p := range plans {
		added, err := s.upsertInvitedMember(ctx, tx, info.ID, p.uid, p.existing, now)
		if err != nil {
			return 0, err
		}
		if added {
			toAdd = append(toAdd, p.uid)
		}
	}
	if len(toAdd) == 0 {
		return 0, nil
	}
	if err := tx.UpdateGroup(ctx, info.ID, map[string]any{"member_count": info.MemberCount + int32(len(toAdd))}, now); err != nil {
		return 0, err
	}
	info.MemberCount += int32(len(toAdd))
	memberIDs, err := s.broadcastMemberIDs(ctx, tx, info)
	if err != nil {
		return 0, err
	}
	if err := s.emit(ctx, tx, EventMemberJoined, info, map[string]any{
		"operatorId": operatorID, "userIds": toAdd,
	}, memberIDs); err != nil {
		return 0, err
	}
	return len(toAdd), nil
}

func (s *Service) prepareInviteRows(ctx context.Context, tx model.Store, groupID uint64, candidates []int64, _ time.Time) ([]invitePlan, error) {
	plans := make([]invitePlan, 0, len(candidates))
	ids := make([]uint64, 0, len(candidates))
	for _, uid := range candidates {
		ids = append(ids, uint64(uid))
	}
	locked, err := tx.LockMembers(ctx, groupID, ids)
	if err != nil {
		return nil, err
	}
	for _, uid := range candidates {
		m := locked[uint64(uid)]
		if m != nil && m.Status == model.MemberActive {
			continue
		}
		plans = append(plans, invitePlan{uid: uid, existing: m})
	}
	return plans, nil
}

// upsertInvitedMember activates one member idempotently and reports whether the
// member was newly activated. A unique-key race on insert re-reads the row with
// a locking read so concurrent joins never double-count member_count.
func (s *Service) upsertInvitedMember(ctx context.Context, tx model.Store, groupID uint64, uid int64, m *model.GroupMember, now time.Time) (bool, error) {
	if m == nil {
		err := tx.InsertMember(ctx, &model.GroupMember{
			ID: uint64(s.o.IDs()), GroupID: groupID, UserID: uint64(uid),
			Role: model.RoleUser, Status: model.MemberActive, JoinedAt: now, UpdatedAt: now,
		})
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, model.ErrDuplicate) {
			return false, err
		}
		latest, lockErr := tx.LockMember(ctx, groupID, uint64(uid))
		if lockErr != nil {
			return false, lockErr
		}
		if latest.Status == model.MemberActive {
			return false, nil
		}
	}
	if err := tx.UpdateMember(ctx, groupID, uint64(uid), map[string]any{
		"role": model.RoleUser, "status": model.MemberActive, "mute_until": nil,
		"joined_at": now, "updated_at": now,
	}); err != nil {
		return false, err
	}
	return true, nil
}

// KickMember removes a member; owner is untouchable and admins cannot kick admins.
func (s *Service) KickMember(ctx context.Context, req *groupb.KickMemberReq) (*groupb.KickMemberResp, error) {
	if req == nil || req.OperatorID <= 0 || req.GroupID <= 0 || req.TargetID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	err := s.o.Store.Transaction(ctx, func(tx model.Store) error {
		return s.kickInTx(ctx, tx, req)
	})
	if err != nil {
		return nil, s.logErr("KickMember", err)
	}
	return &groupb.KickMemberResp{}, nil
}

func (s *Service) kickInTx(ctx context.Context, tx model.Store, req *groupb.KickMemberReq) error {
	info, err := tx.LockGroup(ctx, uint64(req.GroupID))
	if err != nil {
		return s.logErr("KickMember lock", err)
	}
	op, err := s.requireOperatorMember(ctx, tx, info, req.OperatorID, model.RoleOwner, model.RoleAdmin)
	if err != nil {
		return err
	}
	target, err := tx.LockMember(ctx, info.ID, uint64(req.TargetID))
	if err != nil {
		return errno.New(errno.NotGroupMember, "")
	}
	if target.Status == model.MemberKicked {
		return nil
	}
	if err := checkKickTarget(op, target, info); err != nil {
		return err
	}
	now := s.o.Now()
	if err := tx.UpdateMember(ctx, info.ID, target.UserID, map[string]any{
		"status": model.MemberKicked, "mute_until": nil, "updated_at": now,
	}); err != nil {
		return err
	}
	if err := s.decMemberCount(ctx, tx, info, now); err != nil {
		return err
	}
	memberIDs, err := s.broadcastMemberIDs(ctx, tx, info)
	if err != nil {
		return err
	}
	return s.emit(ctx, tx, EventMemberKicked, info, map[string]any{
		"operatorId": req.OperatorID, "targetId": req.TargetID,
	}, memberIDs)
}

func checkKickTarget(op *model.GroupMember, target *model.GroupMember, info *model.GroupInfo) error {
	if target.Status != model.MemberActive {
		return errno.New(errno.NotGroupMember, "")
	}
	if target.Role == model.RoleOwner || target.UserID == info.OwnerID {
		return errno.New(errno.CannotOperateOwner, "")
	}
	if op.Role == model.RoleAdmin && target.Role == model.RoleAdmin {
		return errno.New(errno.GroupPermissionDenied, "")
	}
	return nil
}

func (s *Service) decMemberCount(ctx context.Context, tx model.Store, info *model.GroupInfo, now time.Time) error {
	count := info.MemberCount - 1
	if count < 0 {
		count = 0
	}
	if err := tx.UpdateGroup(ctx, info.ID, map[string]any{"member_count": count}, now); err != nil {
		return err
	}
	info.MemberCount = count
	return nil
}

// LeaveGroup removes the caller from the group; owner must disband first.
func (s *Service) LeaveGroup(ctx context.Context, req *groupb.LeaveGroupReq) (*groupb.LeaveGroupResp, error) {
	if req == nil || req.UserID <= 0 || req.GroupID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	err := s.o.Store.Transaction(ctx, func(tx model.Store) error {
		info, err := tx.LockGroup(ctx, uint64(req.GroupID))
		if err != nil {
			return s.logErr("LeaveGroup lock", err)
		}
		// Dissolved or banned groups are frozen: no leave/member_count change
		// (review P2-8).
		if info.Status != model.GroupActive {
			return errno.New(errno.GroupDisbanded, "")
		}
		m, err := tx.LockMember(ctx, info.ID, uint64(req.UserID))
		if err != nil {
			return errno.New(errno.NotGroupMember, "")
		}
		if m.Status == model.MemberLeft {
			return nil
		}
		if m.Status != model.MemberActive {
			return errno.New(errno.NotGroupMember, "")
		}
		if m.Role == model.RoleOwner {
			return errno.New(errno.OwnerCannotLeave, "")
		}
		now := s.o.Now()
		if err := tx.UpdateMember(ctx, info.ID, m.UserID, map[string]any{
			"status": model.MemberLeft, "mute_until": nil, "updated_at": now,
		}); err != nil {
			return err
		}
		if err := s.decMemberCount(ctx, tx, info, now); err != nil {
			return err
		}
		memberIDs, err := s.broadcastMemberIDs(ctx, tx, info)
		if err != nil {
			return err
		}
		return s.emit(ctx, tx, EventMemberLeft, info, map[string]any{
			"operatorId": req.UserID, "targetId": req.UserID,
		}, memberIDs)
	})
	if err != nil {
		return nil, s.logErr("LeaveGroup", err)
	}
	return &groupb.LeaveGroupResp{}, nil
}

// SetMemberRole promotes (2) or demotes (3) an admin; owner only.
func (s *Service) SetMemberRole(ctx context.Context, req *groupb.SetMemberRoleReq) (*groupb.SetMemberRoleResp, error) {
	if req == nil || req.OperatorID <= 0 || req.GroupID <= 0 || req.TargetID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	newRole := int8(req.Role)
	if newRole != model.RoleAdmin && newRole != model.RoleUser {
		return nil, errno.New(errno.InvalidParam, "角色不合法")
	}
	err := s.o.Store.Transaction(ctx, func(tx model.Store) error {
		return s.setRoleInTx(ctx, tx, req, newRole)
	})
	if err != nil {
		return nil, s.logErr("SetMemberRole", err)
	}
	return &groupb.SetMemberRoleResp{}, nil
}

func (s *Service) setRoleInTx(ctx context.Context, tx model.Store, req *groupb.SetMemberRoleReq, newRole int8) error {
	info, err := tx.LockGroup(ctx, uint64(req.GroupID))
	if err != nil {
		return s.logErr("SetMemberRole lock", err)
	}
	if _, err := s.requireOperatorMember(ctx, tx, info, req.OperatorID, model.RoleOwner); err != nil {
		return err
	}
	target, err := tx.LockMember(ctx, info.ID, uint64(req.TargetID))
	if err != nil || target.Status != model.MemberActive {
		return errno.New(errno.NotGroupMember, "")
	}
	if target.Role == model.RoleOwner || target.UserID == info.OwnerID {
		return errno.New(errno.CannotOperateOwner, "")
	}
	if target.Role == newRole {
		return nil
	}
	if err := tx.UpdateMember(ctx, info.ID, target.UserID, map[string]any{
		"role": newRole, "updated_at": s.o.Now(),
	}); err != nil {
		return err
	}
	memberIDs, err := s.broadcastMemberIDs(ctx, tx, info)
	if err != nil {
		return err
	}
	return s.emit(ctx, tx, EventRoleChanged, info, map[string]any{
		"operatorId": req.OperatorID, "targetId": req.TargetID, "role": req.Role,
	}, memberIDs)
}

// MuteMember mutes or unmutes one member (minutes in [0, mute_max_minutes]).
func (s *Service) MuteMember(ctx context.Context, req *groupb.MuteMemberReq) (*groupb.MuteMemberResp, error) {
	if req == nil || req.OperatorID <= 0 || req.GroupID <= 0 || req.TargetID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	if req.Muted && (req.Minutes < 0 || int(req.Minutes) > s.o.Limits.MuteMaxMinutes) {
		return nil, errno.New(errno.InvalidParam, "禁言时长不合法")
	}
	err := s.o.Store.Transaction(ctx, func(tx model.Store) error {
		return s.muteInTx(ctx, tx, req)
	})
	if err != nil {
		return nil, s.logErr("MuteMember", err)
	}
	return &groupb.MuteMemberResp{}, nil
}

func (s *Service) muteInTx(ctx context.Context, tx model.Store, req *groupb.MuteMemberReq) error {
	info, op, err := s.lockGroupForAdmin(ctx, tx, req.GroupID, req.OperatorID)
	if err != nil {
		return err
	}
	target, err := tx.LockMember(ctx, info.ID, uint64(req.TargetID))
	if err != nil || target.Status != model.MemberActive {
		return errno.New(errno.NotGroupMember, "")
	}
	if target.Role == model.RoleOwner || target.UserID == info.OwnerID {
		return errno.New(errno.CannotOperateOwner, "")
	}
	if op.Role == model.RoleAdmin && target.Role == model.RoleAdmin {
		return errno.New(errno.GroupPermissionDenied, "")
	}
	now := s.o.Now()
	var until *time.Time
	muting := req.Muted && req.Minutes > 0
	if muting {
		t := now.Add(time.Duration(req.Minutes) * time.Minute)
		until = &t
	}
	if err := tx.UpdateMember(ctx, info.ID, target.UserID, map[string]any{
		"mute_until": until, "updated_at": now,
	}); err != nil {
		return err
	}
	memberIDs, err := s.broadcastMemberIDs(ctx, tx, info)
	if err != nil {
		return err
	}
	return s.emit(ctx, tx, EventMuted, info, map[string]any{
		"operatorId": req.OperatorID, "targetId": req.TargetID,
		"muted": muting, "muteUntil": muteUntilMillis(until),
	}, memberIDs)
}

func (s *Service) lockGroupForAdmin(ctx context.Context, tx model.Store, groupID, operatorID int64) (*model.GroupInfo, *model.GroupMember, error) {
	info, err := tx.LockGroup(ctx, uint64(groupID))
	if err != nil {
		return nil, nil, s.logErr("lock group", err)
	}
	op, err := s.requireOperatorMember(ctx, tx, info, operatorID, model.RoleOwner, model.RoleAdmin)
	if err != nil {
		return nil, nil, err
	}
	return info, op, nil
}

// SetMuteAll toggles all-member mute; owner/admin only.
func (s *Service) SetMuteAll(ctx context.Context, req *groupb.SetMuteAllReq) (*groupb.SetMuteAllResp, error) {
	if req == nil || req.OperatorID <= 0 || req.GroupID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	err := s.o.Store.Transaction(ctx, func(tx model.Store) error {
		info, _, err := s.lockGroupForAdmin(ctx, tx, req.GroupID, req.OperatorID)
		if err != nil {
			return err
		}
		val := int8(0)
		if req.Enabled {
			val = 1
		}
		if err := tx.UpdateGroup(ctx, info.ID, map[string]any{"mute_all": val}, s.o.Now()); err != nil {
			return err
		}
		memberIDs, err := s.broadcastMemberIDs(ctx, tx, info)
		if err != nil {
			return err
		}
		return s.emit(ctx, tx, EventMuteAll, info, map[string]any{
			"operatorId": req.OperatorID, "enabled": req.Enabled,
		}, memberIDs)
	})
	if err != nil {
		return nil, s.logErr("SetMuteAll", err)
	}
	return &groupb.SetMuteAllResp{}, nil
}

// CheckSendPermission is the synchronous group-chat send gate (R-03).
func (s *Service) CheckSendPermission(ctx context.Context, req *groupb.CheckSendPermissionReq) (*groupb.CheckSendPermissionResp, error) {
	if req == nil || req.GroupID <= 0 || req.UserID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	info, err := s.o.Store.GetGroup(ctx, uint64(req.GroupID))
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, errno.New(errno.GroupNotFound, "")
		}
		return nil, errno.New(errno.InternalError, "")
	}
	if info.Status != model.GroupActive {
		return nil, errno.New(errno.GroupDisbanded, "")
	}
	m, err := s.o.Store.GetMember(ctx, info.ID, uint64(req.UserID))
	if err != nil || m.Status != model.MemberActive {
		return nil, errno.New(errno.NotGroupMember, "")
	}
	isManager := m.Role == model.RoleOwner || m.Role == model.RoleAdmin
	if !isManager && info.MuteAll == 1 {
		return nil, errno.New(errno.GroupMuteAll, "")
	}
	now := s.o.Now()
	if req.NowMs > 0 {
		now = time.UnixMilli(req.NowMs)
	}
	if m.MuteUntil != nil && m.MuteUntil.After(now) {
		return nil, errno.New(errno.MemberMuted, "")
	}
	return &groupb.CheckSendPermissionResp{
		Allowed: true, Role: int32(m.Role), MuteUntil: muteUntilMillis(m.MuteUntil),
	}, nil
}

// ListMemberIDs returns active member ids (used by conversation & push fan-out).
func (s *Service) ListMemberIDs(ctx context.Context, req *groupb.ListMemberIDsReq) (*groupb.ListMemberIDsResp, error) {
	if req == nil || req.GroupID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	if _, err := s.o.Store.GetGroup(ctx, uint64(req.GroupID)); err != nil {
		return nil, s.logErr("ListMemberIDs group", err)
	}
	ids, err := s.o.Store.ListMemberIDs(ctx, uint64(req.GroupID))
	if err != nil {
		return nil, s.logErr("ListMemberIDs", err)
	}
	if ids == nil {
		ids = []int64{}
	}
	return &groupb.ListMemberIDsResp{UserIDs: ids}, nil
}
