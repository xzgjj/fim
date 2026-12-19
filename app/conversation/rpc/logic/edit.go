package logic

import (
	"context"
	"log/slog"
	"strconv"

	"fim/app/conversation/rpc/model"
	"fim/app/conversation/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/imdto"
)

// EditEventPayload is the im.event.conversation message.edited payload.
// Conversation carries the tail snapshot so the gateway can refresh the
// conversation preview only when the edited message is the latest one.
type EditEventPayload struct {
	ConversationID int64                     `json:"conversationId"`
	MemberIDs      []int64                   `json:"memberIds"`
	MessageID      int64                     `json:"messageId"`
	OperatorID     int64                     `json:"operatorId"`
	EditedAt       int64                     `json:"editedAt"`
	Conversation   imdto.ConversationSummary `json:"conversation"`
	Message        imdto.MessageDTO          `json:"message"`
}

// EditMessage replaces the text content of the caller's own message within
// edit_window; seq, reply target and conversation order stay unchanged.
func (s *Service) EditMessage(ctx context.Context, req *pb.EditMessageReq) (*pb.EditMessageResp, error) {
	if req == nil || req.UserID <= 0 || req.MessageID <= 0 {
		return nil, errno.New(errno.InvalidParam, "编辑参数无效")
	}
	content, verr := s.validateTextContent(req.Content)
	if verr != nil {
		return nil, verr
	}
	// Resolve conversation outside the write transaction; all write locks follow
	// the global order conversation -> message (same as recall).
	hint, err := s.o.Store.GetMessage(ctx, uint64(req.MessageID))
	if err != nil {
		return nil, mapSendErr(s.storeErr("get message", err, errno.MessageNotFound))
	}
	if hint.SenderID != uint64(req.UserID) {
		return nil, errno.New(errno.EditNotAllowed, "仅本人消息可编辑")
	}
	var resp *pb.EditMessageResp
	err = s.o.Store.Transaction(ctx, func(tx model.Store) error {
		var txErr error
		resp, txErr = s.editInTx(ctx, tx, hint.ConversationID, uint64(req.UserID), uint64(req.MessageID), content)
		return txErr
	})
	if err != nil {
		s.o.Logger.Error("edit failed", slog.Int64("messageId", req.MessageID), slog.Any("error", err))
		return nil, mapSendErr(err)
	}
	return resp, nil
}

func (s *Service) editInTx(ctx context.Context, tx model.Store, convID, uid, msgID uint64, content []byte) (*pb.EditMessageResp, error) {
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
		return nil, errno.New(errno.EditNotAllowed, "仅本人消息可编辑")
	}
	if msg.Status == model.MessageRecalled {
		return nil, errno.New(errno.EditNotAllowed, "已撤回消息不可编辑")
	}
	if msg.MsgType != model.MsgTypeText {
		return nil, errno.New(errno.EditNotAllowed, "仅文本消息可编辑")
	}
	now := s.o.Now()
	if now.Sub(msg.CreatedAt) > s.o.Limits.EditWindow {
		return nil, errno.New(errno.EditExpired, "超过24小时不可编辑")
	}
	if err := tx.MarkMessageEdited(ctx, msg.ID, content, now); err != nil {
		return nil, s.storeErr("mark edited", err, 0)
	}
	msg.Content = append([]byte(nil), content...)
	msg.EditedAt = &now
	msg.UpdatedAt = now
	members, err := tx.ActiveMemberIDs(ctx, conv.ID)
	if err != nil {
		return nil, s.storeErr("list members", err, 0)
	}
	dto := toMessageDTO(msg)
	payload := EditEventPayload{
		ConversationID: int64(conv.ID),
		MemberIDs:      fanoutMemberIDs(members),
		MessageID:      int64(msg.ID),
		OperatorID:     int64(uid),
		EditedAt:       now.UnixMilli(),
		Conversation:   convSummary(conv),
		Message:        dto,
	}
	if err := s.enqueue(ctx, tx, TopicIMEvent, "message.edited", strconv.FormatInt(int64(conv.ID), 10), payload); err != nil {
		return nil, s.storeErr("enqueue edit", err, 0)
	}
	return &pb.EditMessageResp{
		MessageID:      int64(msg.ID),
		ConversationID: int64(conv.ID),
		OperatorID:     int64(uid),
		EditedAt:       now.UnixMilli(),
		Message:        &dto,
	}, nil
}
