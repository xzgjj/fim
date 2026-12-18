package logic

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	"fim/app/conversation/rpc/model"
	"fim/app/conversation/rpc/pb"
	"fim/pkg/errno"
)

// ListMessages returns reverse-cursor history (newest first) for one member.
func (s *Service) ListMessages(ctx context.Context, req *pb.ListMessagesReq) (*pb.ListMessagesResp, error) {
	if req == nil || req.UserID <= 0 || req.ConversationID <= 0 {
		return nil, errno.New(errno.InvalidParam, "历史查询参数无效")
	}
	convID, uid := uint64(req.ConversationID), uint64(req.UserID)
	if _, err := s.requireActiveMember(ctx, s.o.Store, convID, uid); err != nil {
		return nil, err
	}
	limit := s.pageLimit(int(req.Limit), s.o.Limits.HistoryPageSize, s.o.Limits.HistoryPageMax)
	msgs, err := s.o.Store.ListMessagesBefore(ctx, convID, req.BeforeSeq, limit+1)
	if err != nil {
		return nil, s.storeErr("list messages", err, 0)
	}
	hasMore := len(msgs) > limit
	if hasMore {
		msgs = msgs[:limit]
	}
	items := toMessageDTOs(msgs)
	var next int64
	if len(items) > 0 {
		next = items[len(items)-1].Seq
	}
	return &pb.ListMessagesResp{Items: items, HasMore: hasMore, NextCursor: next}, nil
}

// SyncMessages returns each conversation's messages with seq > afterSeq
// (ascending, clamped limit), without touching read_seq (spec2-1 1.2).
func (s *Service) SyncMessages(ctx context.Context, req *pb.SyncMessagesReq) (*pb.SyncMessagesResp, error) {
	if req == nil || req.UserID <= 0 {
		return nil, errno.New(errno.InvalidParam, "同步参数无效")
	}
	if len(req.Items) > s.o.Limits.SyncMaxConvs {
		return nil, errno.New(errno.InvalidParam, "同步会话数超过上限")
	}
	resultsByIndex := make([]pb.SyncResult, len(req.Items))
	okByIndex := make([]bool, len(req.Items))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i := range req.Items {
		item := req.Items[i]
		if item.ConversationID <= 0 || item.AfterSeq < 0 {
			return nil, errno.New(errno.InvalidParam, "同步项无效")
		}
		wg.Add(1)
		go func(idx int, it pb.SyncItem) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			res, err := s.syncOne(ctx, uint64(req.UserID), it)
			if err != nil {
				s.o.Logger.Warn("sync conversation skipped", slog.Int64("conversationId", it.ConversationID), slog.Any("error", err))
				return
			}
			resultsByIndex[idx] = res
			okByIndex[idx] = true
		}(i, item)
	}
	wg.Wait()
	results := make([]pb.SyncResult, 0, len(req.Items))
	for i := range resultsByIndex {
		if okByIndex[i] {
			results = append(results, resultsByIndex[i])
		}
	}
	return &pb.SyncMessagesResp{Results: results}, nil
}

func (s *Service) syncOne(ctx context.Context, uid uint64, item pb.SyncItem) (pb.SyncResult, error) {
	if item.ConversationID <= 0 || item.AfterSeq < 0 {
		return pb.SyncResult{}, errno.New(errno.InvalidParam, "同步项无效")
	}
	convID := uint64(item.ConversationID)
	conv, err := s.requireActiveMember(ctx, s.o.Store, convID, uid)
	if err != nil {
		return pb.SyncResult{}, err
	}
	limit := s.pageLimit(int(item.Limit), s.o.Limits.SyncMaxPerConv, s.o.Limits.SyncMaxPerConv)
	msgs, err := s.o.Store.ListMessagesAfter(ctx, convID, item.AfterSeq, limit+1)
	if err != nil {
		return pb.SyncResult{}, s.storeErr("list after", err, 0)
	}
	hasMore := len(msgs) > limit
	if hasMore {
		msgs = msgs[:limit]
	}
	return pb.SyncResult{
		ConversationID: int64(convID),
		LastSeq:        s.lastSeq(ctx, conv),
		HasMore:        hasMore,
		Messages:       toMessageDTOs(msgs),
	}, nil
}

func (s *Service) lastSeq(ctx context.Context, conv *model.Conversation) int64 {
	if seq, ok, err := s.o.Cache.GetLastSeq(ctx, conv.ID); err == nil && ok {
		return seq
	} else if err != nil {
		s.o.Logger.Warn("conversation cache read failed", slog.Int64("conversationId", int64(conv.ID)), slog.Any("error", err))
	}
	if err := s.o.Cache.SetLastSeq(ctx, int64(conv.ID), conv.LastSeq); err != nil {
		s.o.Logger.Warn("conversation cache fill failed", slog.Int64("conversationId", int64(conv.ID)), slog.Any("error", err))
	}
	return conv.LastSeq
}

func (s *Service) pageLimit(requested, def, max int) int {
	if requested <= 0 {
		return def
	}
	if requested > max {
		return max
	}
	return requested
}

// GetMessage fetches one message after membership authorization.
func (s *Service) GetMessage(ctx context.Context, req *pb.GetMessageReq) (*pb.GetMessageResp, error) {
	if req == nil || req.UserID <= 0 || req.MessageID <= 0 {
		return nil, errno.New(errno.InvalidParam, "消息查询参数无效")
	}
	msg, err := s.o.Store.GetMessage(ctx, uint64(req.MessageID))
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, errno.New(errno.MessageNotFound, "")
		}
		return nil, s.storeErr("get message", err, 0)
	}
	if err := checkMember(ctx, s.o.Store, msg.ConversationID, uint64(req.UserID)); err != nil {
		return nil, errno.New(errno.NotConversationMember, "")
	}
	dto := toMessageDTO(msg)
	return &pb.GetMessageResp{Message: &dto}, nil
}
