package logic

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"fim/app/group/rpc/model"
	groupb "fim/app/group/rpc/pb"
	"fim/pkg/errno"
)

// CreateGroup creates a group: validate -> create conversation -> write group
// and members atomically; group-write failure compensates the conversation.
func (s *Service) CreateGroup(ctx context.Context, req *groupb.CreateGroupReq) (*groupb.CreateGroupResp, error) {
	if req == nil || req.OwnerID <= 0 {
		return nil, errno.New(errno.InvalidParam, "建群参数无效")
	}
	invitees, err := s.normalizeInvitees(req.MemberIDs, req.OwnerID)
	if err != nil {
		return nil, err
	}
	if 1+len(invitees) > s.CurrentMaxMember() {
		return nil, errno.New(errno.GroupMemberFull, "群成员已达上限")
	}
	allIDs := append([]int64{req.OwnerID}, invitees...)
	users, err := s.loadUsers(ctx, allIDs)
	if err != nil {
		return nil, err
	}
	if err := s.checkUsersUsable(allIDs, users); err != nil {
		return nil, err
	}
	if err := s.checkNotBlocked(ctx, req.OwnerID, invitees); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = defaultGroupName(users[req.OwnerID].Nickname, 1+len(invitees))
	}
	if utf8.RuneCountInString(name) > s.o.Limits.NameMaxLen {
		return nil, errno.New(errno.InvalidParam, "群名称过长")
	}
	if req.Avatar < 0 {
		return nil, errno.New(errno.InvalidParam, "群头像无效")
	}
	if s.o.Conv == nil {
		return nil, errno.New(errno.InternalError, "会话服务未接入")
	}
	groupID := s.o.IDs()
	convID, err := s.o.Conv.CreateGroupConversation(ctx, groupID, allIDs)
	if err != nil {
		return nil, s.mapConvErr("create group conversation", err)
	}
	info, err := s.insertGroupWithMembers(ctx, req, groupID, convID, name, allIDs)
	if err != nil {
		// Compensate the orphan conversation without rolling back committed group data.
		if err := s.o.Conv.DisbandGroupConversation(ctx, groupID); err != nil {
			s.o.Logger.Warn("disband group conversation compensation failed",
				"groupId", groupID, "error", err)
		}
		return nil, err
	}
	return &groupb.CreateGroupResp{Group: s.groupDTO(info, model.RoleOwner, 0)}, nil
}

func (s *Service) insertGroupWithMembers(ctx context.Context, req *groupb.CreateGroupReq, groupID, convID int64,
	name string, allIDs []int64) (*model.GroupInfo, error) {
	for attempt := 0; attempt < s.o.Limits.MaxGroupNoRetry; attempt++ {
		groupNo, err := s.genGroupNo()
		if err != nil {
			return nil, errno.New(errno.InternalError, "")
		}
		now := s.o.Now()
		info := &model.GroupInfo{
			ID: uint64(groupID), GroupNo: groupNo, ConversationID: uint64(convID), Name: name,
			AvatarFileID: uint64(req.Avatar), OwnerID: uint64(req.OwnerID), MemberCount: int32(len(allIDs)),
			MaxMember: int32(s.CurrentMaxMember()), Status: model.GroupActive, CreatedAt: now, UpdatedAt: now,
		}
		err = s.o.Store.Transaction(ctx, func(tx model.Store) error {
			if err := tx.InsertGroup(ctx, info); err != nil {
				return err
			}
			for _, uid := range allIDs {
				role := model.RoleUser
				if uid == req.OwnerID {
					role = model.RoleOwner
				}
				m := &model.GroupMember{
					ID: uint64(s.o.IDs()), GroupID: info.ID, UserID: uint64(uid),
					Role: role, Status: model.MemberActive, JoinedAt: now, UpdatedAt: now,
				}
				if err := tx.InsertMember(ctx, m); err != nil {
					return err
				}
			}
			memberIDs := append([]int64(nil), allIDs...)
			if err := s.emit(ctx, tx, EventGroupCreated, info, map[string]any{
				"operatorId": req.OwnerID, "name": name,
			}, memberIDs); err != nil {
				return err
			}
			if len(allIDs) > 1 {
				return s.emit(ctx, tx, EventMemberJoined, info, map[string]any{
					"operatorId": req.OwnerID, "userIds": allIDs[1:],
				}, memberIDs)
			}
			return nil
		})
		if err == nil {
			return info, nil
		}
		if errors.Is(err, model.ErrDuplicate) {
			continue
		}
		return nil, s.logErr("CreateGroup", err)
	}
	return nil, errno.New(errno.InternalError, "群号生成失败")
}

func defaultGroupName(ownerNickname string, total int) string {
	nick := strings.TrimSpace(ownerNickname)
	if nick == "" {
		nick = "群主"
	}
	return nick + "等" + strconv.Itoa(total) + "人"
}

func (s *Service) normalizeInvitees(ids []int64, owner int64) ([]int64, error) {
	// Reject oversized invite arrays before dedup/allocation (BIZ-015): a
	// request can never legitimately exceed the group's member cap.
	if len(ids) > s.CurrentMaxMember() {
		return nil, errno.New(errno.InvalidParam, "成员列表过长")
	}
	seen := map[int64]bool{owner: true}
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			return nil, errno.New(errno.InvalidParam, "成员 ID 不合法")
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out, nil
}

// userBatchLimit matches user service GetUsers' per-call id limit.
const userBatchLimit = 200

func (s *Service) loadUsers(ctx context.Context, ids []int64) (map[int64]UserInfo, error) {
	if s.o.Users == nil {
		return nil, errno.New(errno.InternalError, "用户服务未接入")
	}
	unique := make([]int64, 0, len(ids))
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	out := make(map[int64]UserInfo, len(unique))
	for start := 0; start < len(unique); start += userBatchLimit {
		end := start + userBatchLimit
		if end > len(unique) {
			end = len(unique)
		}
		rows, err := s.o.Users.GetUsers(ctx, unique[start:end])
		if err != nil {
			var biz *errno.Error
			if errors.As(err, &biz) && biz != nil {
				return nil, biz
			}
			return nil, s.logErr("GetUsers", err)
		}
		for _, u := range rows {
			out[u.UserID] = u
		}
	}
	return out, nil
}

func (s *Service) checkUsersUsable(ids []int64, users map[int64]UserInfo) error {
	for _, id := range ids {
		u, ok := users[id]
		if !ok || u.Status != 0 {
			return errno.New(errno.UserNotFound, "")
		}
	}
	return nil
}

func (s *Service) checkNotBlocked(ctx context.Context, operator int64, targets []int64) error {
	if s.o.Users == nil {
		return nil
	}
	for _, uid := range targets {
		blocked, err := s.o.Users.IsBlocked(ctx, operator, uid)
		if err != nil {
			return s.logErr("IsBlocked", err)
		}
		if blocked {
			return errno.New(errno.BlockedRelation, "")
		}
	}
	return nil
}

func (s *Service) mapConvErr(op string, err error) error {
	var biz *errno.Error
	if errors.As(err, &biz) && biz != nil {
		return biz
	}
	s.o.Logger.Error("conversation rpc failed", "op", op, "error", err)
	return errno.New(errno.InternalError, "")
}

// groupUpdateFields validates and builds the whitelisted update patch.
func (s *Service) groupUpdateFields(req *groupb.UpdateGroupReq) (map[string]any, error) {
	fields := map[string]any{}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" || utf8.RuneCountInString(name) > s.o.Limits.NameMaxLen {
			return nil, errno.New(errno.InvalidParam, "群名称不合法")
		}
		fields["name"] = name
	}
	if req.Avatar != nil {
		if *req.Avatar < 0 {
			return nil, errno.New(errno.InvalidParam, "群头像无效")
		}
		fields["avatar_file_id"] = *req.Avatar
	}
	return fields, nil
}

// UpdateGroup changes name/avatar for owner/admin.
func (s *Service) UpdateGroup(ctx context.Context, req *groupb.UpdateGroupReq) (*groupb.UpdateGroupResp, error) {
	if req == nil || req.OperatorID <= 0 || req.GroupID <= 0 || (req.Name == nil && req.Avatar == nil) {
		return nil, errno.New(errno.InvalidParam, "")
	}
	fields, err := s.groupUpdateFields(req)
	if err != nil {
		return nil, err
	}
	var dto *groupb.GroupDTO
	err = s.o.Store.Transaction(ctx, func(tx model.Store) error {
		info, err := tx.LockGroup(ctx, uint64(req.GroupID))
		if err != nil {
			return s.logErr("UpdateGroup lock", err)
		}
		op, err := s.requireOperatorMember(ctx, tx, info, req.OperatorID, model.RoleOwner, model.RoleAdmin)
		if err != nil {
			return err
		}
		if err := tx.UpdateGroup(ctx, info.ID, fields, s.o.Now()); err != nil {
			return err
		}
		updated, err := tx.GetGroup(ctx, info.ID)
		if err != nil {
			return err
		}
		dto = s.groupDTO(updated, op.Role, muteUntilMillis(op.MuteUntil))
		return nil
	})
	if err != nil {
		return nil, s.logErr("UpdateGroup", err)
	}
	return &groupb.UpdateGroupResp{Group: dto}, nil
}

// SearchGroups searches active groups by group_no exact then name match.
func (s *Service) SearchGroups(ctx context.Context, req *groupb.SearchGroupsReq) (*groupb.SearchGroupsResp, error) {
	if req == nil || strings.TrimSpace(req.Keyword) == "" {
		return nil, errno.New(errno.InvalidParam, "")
	}
	keyword := strings.TrimSpace(req.Keyword)
	if utf8.RuneCountInString(keyword) > 64 {
		return nil, errno.New(errno.InvalidParam, "关键词过长")
	}
	limit := int(req.Limit)
	if limit <= 0 || limit > s.o.Limits.SearchMax {
		limit = s.o.Limits.SearchMax
	}
	rows, err := s.o.Store.SearchGroups(ctx, keyword, limit)
	if err != nil {
		return nil, s.logErr("SearchGroups", err)
	}
	items := make([]*groupb.GroupDTO, 0, len(rows))
	for i := range rows {
		items = append(items, s.viewerDTO(ctx, s.o.Store, &rows[i], req.ViewerID))
	}
	return &groupb.SearchGroupsResp{Items: items}, nil
}

// ListMyGroups pages groups I created or joined.
func (s *Service) ListMyGroups(ctx context.Context, req *groupb.ListMyGroupsReq) (*groupb.ListMyGroupsResp, error) {
	if req == nil || req.UserID <= 0 || (req.Type != "created" && req.Type != "joined") {
		return nil, errno.New(errno.InvalidParam, "")
	}
	page, size := s.normalizePage(req.Page, req.PageSize)
	offset := (page - 1) * size
	var rows []model.GroupInfo
	var err error
	if req.Type == "created" {
		rows, err = s.o.Store.ListMyCreated(ctx, uint64(req.UserID), offset, size+1)
	} else {
		rows, err = s.o.Store.ListMyJoined(ctx, uint64(req.UserID), offset, size+1)
	}
	if err != nil {
		return nil, s.logErr("ListMyGroups", err)
	}
	hasMore := len(rows) > size
	if hasMore {
		rows = rows[:size]
	}
	items := make([]*groupb.GroupDTO, 0, len(rows))
	for i := range rows {
		items = append(items, s.viewerDTO(ctx, s.o.Store, &rows[i], req.UserID))
	}
	return &groupb.ListMyGroupsResp{Items: items, HasMore: hasMore}, nil
}

// DisbandGroup disbands a group (owner only).
func (s *Service) DisbandGroup(ctx context.Context, req *groupb.DisbandGroupReq) (*groupb.DisbandGroupResp, error) {
	if req == nil || req.OperatorID <= 0 || req.GroupID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	err := s.o.Store.Transaction(ctx, func(tx model.Store) error {
		info, err := tx.LockGroup(ctx, uint64(req.GroupID))
		if err != nil {
			return s.logErr("DisbandGroup lock", err)
		}
		if info.Status != model.GroupActive {
			return errno.New(errno.GroupDisbanded, "")
		}
		op, err := tx.GetMember(ctx, info.ID, uint64(req.OperatorID))
		if err != nil || op.Status != model.MemberActive {
			return errno.New(errno.NotGroupMember, "")
		}
		if op.Role != model.RoleOwner || info.OwnerID != uint64(req.OperatorID) {
			return errno.New(errno.GroupPermissionDenied, "")
		}
		if err := tx.SetGroupStatus(ctx, info.ID, model.GroupDisbanded, "", s.o.Now()); err != nil {
			return err
		}
		memberIDs, err := s.broadcastMemberIDs(ctx, tx, info)
		if err != nil {
			return err
		}
		return s.emit(ctx, tx, EventDisbanded, info, map[string]any{"operatorId": req.OperatorID}, memberIDs)
	})
	if err != nil {
		return nil, s.logErr("DisbandGroup", err)
	}
	return &groupb.DisbandGroupResp{}, nil
}
