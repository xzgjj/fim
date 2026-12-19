package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"fim/app/conversation/rpc/model"
	"fim/app/conversation/rpc/pb"
	"fim/pkg/errno"
)

// RecallEventPayload is the im.event.conversation message.recalled payload.
type RecallEventPayload struct {
	ConversationID int64   `json:"conversationId"`
	MemberIDs      []int64 `json:"memberIds"`
	MessageID      int64   `json:"messageId"`
	OperatorID     int64   `json:"operatorId"`
	RecalledAt     int64   `json:"recalledAt"`
	Seq            int64   `json:"seq"`
}

// RecallMessage recalls the caller's own message within recall_window and
// appends a msg_type=6 tip message (spec2-1 1.3).
func (s *Service) RecallMessage(ctx context.Context, req *pb.RecallMessageReq) (*pb.RecallMessageResp, error) {
	if req == nil || req.UserID <= 0 || req.MessageID <= 0 {
		return nil, errno.New(errno.InvalidParam, "撤回参数无效")
	}
	// Resolve conversation outside the write transaction; all write locks then
	// follow the global order conversation -> message.
	hint, err := s.o.Store.GetMessage(ctx, uint64(req.MessageID))
	if err != nil {
		return nil, mapSendErr(s.storeErr("get message", err, errno.MessageNotFound))
	}
	// Idempotent recall is read-only and keeps working even after the
	// conversation is dissolved, matching the previous behavior.
	if hint.Status == model.MessageRecalled {
		if hint.SenderID != uint64(req.UserID) {
			return nil, errno.New(errno.RecallExpired, "仅本人消息可撤回")
		}
		return recallResp(hint, hint.ConversationID, recalledTime(hint)), nil
	}
	// Sender never changes, so reject non-owners before touching the hot
	// conversation row.
	if hint.SenderID != uint64(req.UserID) {
		return nil, errno.New(errno.RecallExpired, "仅本人消息可撤回")
	}
	var resp *pb.RecallMessageResp
	err = s.o.Store.Transaction(ctx, func(tx model.Store) error {
		var txErr error
		resp, txErr = s.recallInTx(ctx, tx, hint.ConversationID, uint64(req.UserID), uint64(req.MessageID))
		return txErr
	})
	if err != nil {
		s.o.Logger.Error("recall failed", slog.Int64("messageId", req.MessageID), slog.Any("error", err))
		return nil, mapSendErr(err)
	}
	s.invalidate(ctx, uint64(resp.ConversationID))
	return resp, nil
}

func (s *Service) recallInTx(ctx context.Context, tx model.Store, convID, uid, msgID uint64) (*pb.RecallMessageResp, error) {
	conv, err := tx.LockConversation(ctx, convID)
	if err != nil {
		return nil, s.storeErr("lock conversation", err, errno.ConversationNotFound)
	}
	if conv.Status != model.ConversationNormal {
		return nil, errno.New(errno.ConversationNotFound, "会话已解散")
	}
	msg, err := tx.LockMessage(ctx, msgID)
	if err != nil {
		return nil, s.storeErr("lock message", err, errno.MessageNotFound)
	}
	if msg.ConversationID != convID {
		return nil, errno.New(errno.MessageNotFound, "消息不存在")
	}
	if msg.SenderID != uid {
		return nil, errno.New(errno.RecallExpired, "仅本人消息可撤回")
	}
	if msg.Status == model.MessageRecalled {
		return recallResp(msg, conv.ID, recalledTime(msg)), nil
	}
	now := s.o.Now()
	if now.Sub(msg.CreatedAt) > s.o.Limits.RecallWindow {
		return nil, errno.New(errno.RecallExpired, "超过24小时不可撤回")
	}
	if err := tx.MarkMessageRecalled(ctx, msg.ID, now); err != nil {
		return nil, s.storeErr("mark recalled", err, 0)
	}
	tip, err := s.insertRecallTip(ctx, tx, conv, uid, msg.ID, now)
	if err != nil {
		return nil, s.storeErr("insert recall tip", err, 0)
	}
	if err := s.finishRecallWrite(ctx, tx, conv, uid, msg.ID, tip, now); err != nil {
		return nil, s.storeErr("finish recall", err, 0)
	}
	return recallResp(msg, conv.ID, now.UnixMilli()), nil
}

func recalledTime(m *model.Message) int64 {
	if m.RecalledAt != nil {
		return millis(*m.RecalledAt)
	}
	return millis(m.UpdatedAt)
}

func recallResp(msg *model.Message, convID uint64, at int64) *pb.RecallMessageResp {
	return &pb.RecallMessageResp{
		MessageID: int64(msg.ID), ConversationID: int64(convID),
		OperatorID: int64(msg.SenderID), RecalledAt: at,
	}
}

func (s *Service) insertRecallTip(ctx context.Context, tx model.Store, conv *model.Conversation, uid, recalledID uint64, now time.Time) (*model.Message, error) {
	tipID := uint64(s.o.IDs())
	content, err := json.Marshal(map[string]int64{
		"operatorId": int64(uid), "recalledMessageId": int64(recalledID),
	})
	if err != nil {
		return nil, err
	}
	tip := &model.Message{
		ID:             tipID,
		ConversationID: conv.ID,
		Seq:            conv.LastSeq + 1,
		SenderID:       uid,
		MsgType:        model.MsgTypeRecall,
		Content:        content,
		ClientMsgID:    fmt.Sprintf("r%d", tipID),
		Status:         model.MessageNormal,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := tx.InsertMessage(ctx, tip); err != nil {
		return nil, err
	}
	return tip, nil
}

func (s *Service) finishRecallWrite(ctx context.Context, tx model.Store, conv *model.Conversation, uid, msgID uint64, tip *model.Message, now time.Time) error {
	if err := tx.UpdateConversationTail(ctx, conv.ID, tip.Seq, tip.ID, now); err != nil {
		return err
	}
	if conv.Type == model.TypeSingle {
		if err := tx.ReactivateSingleMembers(ctx, conv.ID, now); err != nil {
			return err
		}
	}
	members, err := tx.ActiveMemberIDs(ctx, conv.ID)
	if err != nil {
		return err
	}
	payload := RecallEventPayload{
		ConversationID: int64(conv.ID),
		MemberIDs:      fanoutMemberIDs(members),
		MessageID:      int64(msgID),
		OperatorID:     int64(uid),
		RecalledAt:     now.UnixMilli(),
		Seq:            tip.Seq,
	}
	return s.enqueue(ctx, tx, TopicIMEvent, "message.recalled", strconv.FormatInt(int64(conv.ID), 10), payload)
}
