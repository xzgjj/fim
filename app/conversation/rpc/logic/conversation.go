package logic

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"

	"fim/app/conversation/rpc/model"
	"fim/app/conversation/rpc/pb"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/imdto"
)

// ListConversations lists the caller's visible conversations ordered by
// pinned desc, pinned_at desc, last_message_at desc with offset cursor paging.
func (s *Service) ListConversations(ctx context.Context, req *pb.ListConversationsReq) (*pb.ListConversationsResp, error) {
	if req == nil || req.UserID <= 0 {
		return nil, errno.New(errno.InvalidParam, "会话列表参数无效")
	}
	offset, err := parseOffset(req.Cursor)
	if err != nil {
		return nil, err
	}
	limit := s.pageLimit(int(req.Limit), s.o.Limits.PageMaxSize, s.o.Limits.PageMaxSize)
	rows, err := s.o.Store.ListConversationRows(ctx, uint64(req.UserID), offset, limit+1)
	if err != nil {
		return nil, s.storeErr("list conversations", err, 0)
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	items, err := s.buildConversationItems(ctx, uint64(req.UserID), rows)
	if err != nil {
		return nil, err
	}
	next := ""
	if hasMore {
		next = strconv.Itoa(offset + len(rows))
	}
	return &pb.ListConversationsResp{Items: items, HasMore: hasMore, NextCursor: next}, nil
}

func parseOffset(cursor string) (int, error) {
	if cursor == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(cursor)
	if err != nil || n < 0 {
		return 0, errno.New(errno.InvalidParam, "cursor 无效")
	}
	return n, nil
}

func (s *Service) buildConversationItems(ctx context.Context, uid uint64, rows []model.ConversationRow) ([]imdto.ConversationDTO, error) {
	items := make([]imdto.ConversationDTO, 0, len(rows))
	peers := make(map[int64]*imdto.UserDTO)
	peerIDs := make([]int64, 0, len(rows))
	peerOf := make([]int64, len(rows))
	for i := range rows {
		row := &rows[i]
		items = append(items, conversationDTO(row))
		if row.Type == model.TypeSingle {
			if peerID, err := otherMemberID(ctx, s.o.Store, row.ID, uid); err == nil && peerID > 0 {
				peerOf[i] = int64(peerID)
				peerIDs = append(peerIDs, int64(peerID))
			}
		}
	}
	s.loadPeerDTOs(ctx, peerIDs, peers)
	for i := range peerOf {
		if peerOf[i] > 0 {
			items[i].Peer = peers[peerOf[i]]
		}
	}
	return items, nil
}

type batchUserGetter interface {
	GetUsers(ctx context.Context, req *userpb.GetUsersReq) (*userpb.GetUsersResp, error)
}

// loadPeerDTOs resolves peers with one batch RPC when the client supports it,
// falling back to per-peer GetUser calls otherwise (review P1-5).
func (s *Service) batchUserDTOs(ctx context.Context, ids []int64, cache map[int64]*imdto.UserDTO) bool {
	if s.o.Users == nil || len(ids) == 0 {
		return true
	}
	batch, ok := s.o.Users.(batchUserGetter)
	if !ok {
		return false
	}
	unique := make([]int64, 0, len(ids))
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	resp, err := batch.GetUsers(ctx, &userpb.GetUsersReq{UserIDs: unique})
	if err != nil || resp == nil {
		s.o.Logger.Warn("batch resolve peers failed, falling back", slog.Any("error", err))
		return false
	}
	for _, u := range resp.Users {
		if u != nil {
			cache[u.UserID] = userDTO(u)
		}
	}
	return true
}

func (s *Service) loadPeerDTOs(ctx context.Context, ids []int64, cache map[int64]*imdto.UserDTO) {
	if len(ids) == 0 || s.o.Users == nil || s.batchUserDTOs(ctx, ids, cache) {
		return
	}
	for _, id := range ids {
		s.loadPeerDTO(ctx, id, cache)
	}
}

func (s *Service) loadPeerDTO(ctx context.Context, id int64, cache map[int64]*imdto.UserDTO) {
	if _, ok := cache[id]; ok {
		return
	}
	resp, err := s.o.Users.GetUser(ctx, &userpb.GetUserReq{UserID: id})
	if err != nil || resp == nil || resp.User == nil {
		if err != nil {
			s.o.Logger.Warn("resolve peer failed", slog.Int64("peerId", id), slog.Any("error", err))
		}
		cache[id] = nil
		return
	}
	cache[id] = userDTO(resp.User)
}

func userDTO(u *userpb.UserDTO) *imdto.UserDTO {
	return &imdto.UserDTO{
		UserID: u.UserID, Account: u.Account, Nickname: u.Nickname,
		AvatarFileID: u.AvatarFileID, Signature: u.Signature, Gender: u.Gender,
	}
}

func conversationDTO(row *model.ConversationRow) imdto.ConversationDTO {
	unread := row.LastSeq - row.ReadSeq
	if unread < 0 {
		unread = 0
	}
	return imdto.ConversationDTO{
		ID:            int64(row.ID),
		Type:          int32(row.Type),
		UniqueKey:     row.UniqueKey,
		GroupID:       int64(row.GroupID),
		LastSeq:       row.LastSeq,
		LastMessageID: int64(row.LastMessageID),
		LastMessageAt: millis(row.LastMessageAt),
		UnreadCount:   unread,
		Pinned:        row.Pinned == 1,
		PinnedAt:      millisPtr(row.PinnedAt),
		Status:        int32(row.Status),
	}
}

func (s *Service) resolvePeer(ctx context.Context, uid, convID uint64, cache map[int64]*imdto.UserDTO) *imdto.UserDTO {
	if s.o.Users == nil {
		return nil
	}
	peerID, err := otherMemberID(ctx, s.o.Store, convID, uid)
	if err != nil || peerID == 0 {
		return nil
	}
	if dto, ok := cache[int64(peerID)]; ok {
		return dto
	}
	resp, err := s.o.Users.GetUser(ctx, &userpb.GetUserReq{UserID: int64(peerID)})
	if err != nil || resp == nil || resp.User == nil {
		if err != nil {
			s.o.Logger.Warn("resolve peer failed", slog.Int64("peerId", int64(peerID)), slog.Any("error", err))
		}
		cache[int64(peerID)] = nil
		return nil
	}
	u := resp.User
	dto := &imdto.UserDTO{
		UserID: u.UserID, Account: u.Account, Nickname: u.Nickname,
		AvatarFileID: u.AvatarFileID, Signature: u.Signature, Gender: u.Gender,
	}
	cache[int64(peerID)] = dto
	return dto
}

// CreateSingleConversation gets or creates the canonical single chat
// (unique_key = s:<min>:<max>), rejecting self and blocked relations.
func (s *Service) CreateSingleConversation(ctx context.Context, req *pb.CreateSingleConversationReq) (*pb.CreateSingleConversationResp, error) {
	if req == nil || req.UserID <= 0 || req.PeerUserID <= 0 {
		return nil, errno.New(errno.InvalidParam, "单聊参数无效")
	}
	if req.UserID == req.PeerUserID {
		return nil, errno.New(errno.InvalidParam, "不能与自己创建会话")
	}
	if err := s.checkBlockedPair(ctx, req.UserID, req.PeerUserID); err != nil {
		return nil, err
	}
	conv, err := s.o.Store.CreateSingleConversation(ctx, s.singleConversation(req.UserID, req.PeerUserID), s.singleMembers(req.UserID, req.PeerUserID))
	if err != nil {
		s.o.Logger.Error("create single conversation failed", slog.Int64("userId", req.UserID), slog.Any("error", err))
		return nil, errno.New(errno.InternalError, "")
	}
	return &pb.CreateSingleConversationResp{ConversationID: int64(conv.ID)}, nil
}

func (s *Service) checkBlockedPair(ctx context.Context, uid, peerID int64) error {
	if s.o.Blocks == nil {
		return nil
	}
	for _, pair := range [][2]int64{{uid, peerID}, {peerID, uid}} {
		blocked, err := s.o.Blocks.IsBlocked(ctx, pair[0], pair[1])
		if err != nil {
			s.o.Logger.Error("block check failed", slog.Any("error", err))
			return errno.New(errno.InternalError, "")
		}
		if blocked {
			return errno.New(errno.BlockedRelation, "")
		}
	}
	return nil
}

func singleUniqueKey(a, b int64) string {
	if a > b {
		a, b = b, a
	}
	return fmt.Sprintf("s:%d:%d", a, b)
}

func (s *Service) singleConversation(uid, peerID int64) *model.Conversation {
	now := s.o.Now()
	return &model.Conversation{
		ID:            uint64(s.o.IDs()),
		Type:          model.TypeSingle,
		UniqueKey:     singleUniqueKey(uid, peerID),
		LastMessageAt: now,
		Status:        model.ConversationNormal,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
}

func (s *Service) singleMembers(uid, peerID int64) []*model.ConversationMember {
	now := s.o.Now()
	return []*model.ConversationMember{
		{ID: uint64(s.o.IDs()), UserID: uint64(uid), Status: model.MemberActive, JoinedAt: now, UpdatedAt: now},
		{ID: uint64(s.o.IDs()), UserID: uint64(peerID), Status: model.MemberActive, JoinedAt: now, UpdatedAt: now},
	}
}
