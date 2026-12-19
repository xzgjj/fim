package logic

import (
	"context"
	"unicode/utf8"

	"fim/app/conversation/rpc/model"
	"fim/app/conversation/rpc/pb"
	"fim/pkg/errno"
)

// maxKeywordLen 限制聊天文件搜索输入，避免把超长串带进 LIKE。
const maxKeywordLen = 64

// ListChatFiles 返回用户可读的聊天文件（图片/文件/语音/视频），
// 支持按会话过滤与文件名搜索，按消息 id 倒序分页（spec4-7 F-01）。
func (s *Service) ListChatFiles(ctx context.Context, req *pb.ListChatFilesReq) (*pb.ListChatFilesResp, error) {
	if req == nil || req.UserID <= 0 || req.ConversationID < 0 || req.BeforeID < 0 {
		return nil, errno.New(errno.InvalidParam, "聊天文件查询参数无效")
	}
	if utf8.RuneCountInString(req.Keyword) > maxKeywordLen {
		return nil, errno.New(errno.InvalidParam, "搜索关键词过长")
	}
	limit := s.pageLimit(int(req.Limit), s.o.Limits.HistoryPageSize, s.o.Limits.PageMaxSize)
	if req.ConversationID > 0 {
		if _, err := s.requireActiveMember(ctx, s.o.Store, uint64(req.ConversationID), uint64(req.UserID)); err != nil {
			return nil, err
		}
	}
	msgs, err := s.o.Store.ListChatFiles(ctx, req.UserID, req.ConversationID, req.Keyword, uint64(req.BeforeID), limit+1)
	if err != nil {
		return nil, s.storeErr("list chat files", err, 0)
	}
	hasMore := len(msgs) > limit
	if hasMore {
		msgs = msgs[:limit]
	}
	items := make([]pb.ChatFileDTO, 0, len(msgs))
	for i := range msgs {
		msg := msgs[i]
		items = append(items, pb.ChatFileDTO{
			MessageID:      int64(msg.ID),
			ConversationID: int64(msg.ConversationID),
			SenderID:       int64(msg.SenderID),
			MsgType:        int32(msg.MsgType),
			Content:        append([]byte(nil), msg.Content...),
			CreatedAt:      millis(msg.CreatedAt),
		})
	}
	var next int64
	if len(items) > 0 {
		next = items[len(items)-1].MessageID
	}
	return &pb.ListChatFilesResp{Items: items, HasMore: hasMore, NextCursor: next}, nil
}

// AddFavorite 收藏一条消息：内容由服务端读取消息快照写入，
// 客户端无法伪造收藏文本，重复收藏返回同一条记录（幂等）。
func (s *Service) AddFavorite(ctx context.Context, req *pb.AddFavoriteReq) (*pb.AddFavoriteResp, error) {
	if req == nil || req.UserID <= 0 || req.MessageID <= 0 {
		return nil, errno.New(errno.InvalidParam, "收藏参数无效")
	}
	msg, err := s.o.Store.GetMessage(ctx, uint64(req.MessageID))
	if err != nil {
		return nil, s.storeErr("get message", err, errno.MessageNotFound)
	}
	if err := checkMember(ctx, s.o.Store, msg.ConversationID, uint64(req.UserID)); err != nil {
		return nil, err
	}
	fav := &model.Favorite{
		ID:             uint64(s.o.IDs()),
		UserID:         uint64(req.UserID),
		MessageID:      msg.ID,
		ConversationID: msg.ConversationID,
		SenderID:       msg.SenderID,
		MsgType:        msg.MsgType,
		Content:        append([]byte(nil), msg.Content...),
		CreatedAt:      s.o.Now(),
	}
	saved, err := s.o.Store.InsertFavorite(ctx, fav)
	if err != nil {
		return nil, s.storeErr("insert favorite", err, 0)
	}
	dto := toFavoriteDTO(saved)
	return &pb.AddFavoriteResp{Favorite: &dto}, nil
}

// ListFavorites 按收藏 id 倒序分页。
func (s *Service) ListFavorites(ctx context.Context, req *pb.ListFavoritesReq) (*pb.ListFavoritesResp, error) {
	if req == nil || req.UserID <= 0 || req.Cursor < 0 {
		return nil, errno.New(errno.InvalidParam, "收藏查询参数无效")
	}
	limit := s.pageLimit(int(req.Limit), s.o.Limits.HistoryPageSize, s.o.Limits.PageMaxSize)
	favs, err := s.o.Store.ListFavorites(ctx, uint64(req.UserID), uint64(req.Cursor), limit+1)
	if err != nil {
		return nil, s.storeErr("list favorites", err, 0)
	}
	hasMore := len(favs) > limit
	if hasMore {
		favs = favs[:limit]
	}
	items := make([]pb.FavoriteDTO, 0, len(favs))
	for i := range favs {
		items = append(items, toFavoriteDTO(&favs[i]))
	}
	var next int64
	if len(items) > 0 {
		next = items[len(items)-1].FavoriteID
	}
	return &pb.ListFavoritesResp{Items: items, HasMore: hasMore, NextCursor: next}, nil
}

// DeleteFavorite 删除自己的收藏；不存在或不属于自己统一返回 FavoriteNotFound。
func (s *Service) DeleteFavorite(ctx context.Context, req *pb.DeleteFavoriteReq) (*pb.DeleteFavoriteResp, error) {
	if req == nil || req.UserID <= 0 || req.FavoriteID <= 0 {
		return nil, errno.New(errno.InvalidParam, "收藏删除参数无效")
	}
	ok, err := s.o.Store.DeleteFavorite(ctx, uint64(req.UserID), uint64(req.FavoriteID))
	if err != nil {
		return nil, s.storeErr("delete favorite", err, 0)
	}
	if !ok {
		return nil, errno.New(errno.FavoriteNotFound, "")
	}
	return &pb.DeleteFavoriteResp{FavoriteID: req.FavoriteID}, nil
}

func toFavoriteDTO(f *model.Favorite) pb.FavoriteDTO {
	if f == nil {
		return pb.FavoriteDTO{}
	}
	return pb.FavoriteDTO{
		FavoriteID:     int64(f.ID),
		MessageID:      int64(f.MessageID),
		ConversationID: int64(f.ConversationID),
		SenderID:       int64(f.SenderID),
		MsgType:        int32(f.MsgType),
		Content:        append([]byte(nil), f.Content...),
		CreatedAt:      millis(f.CreatedAt),
	}
}
