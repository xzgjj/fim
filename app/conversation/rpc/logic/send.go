package logic

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"unicode/utf8"

	"fim/app/conversation/rpc/model"
	"fim/app/conversation/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/imdto"
)

// MessageEventPayload is the im.message message.created payload (spec2-1 2.1).
type MessageEventPayload struct {
	ConversationID   int64                     `json:"conversationId"`
	ConversationType int32                     `json:"conversationType"`
	MemberIDs        []int64                   `json:"memberIds"`
	Conversation     imdto.ConversationSummary `json:"conversation"`
	Message          imdto.MessageDTO          `json:"message"`
}

// SendMessage validates, allocates seq, persists message + outbox atomically
// and returns the idempotent ack (spec2-1 1.1).
func (s *Service) SendMessage(ctx context.Context, req *pb.SendMessageReq) (*pb.SendMessageResp, error) {
	if err := validateSendBasic(req); err != nil {
		return nil, err
	}
	convID, senderID := uint64(req.ConversationID), uint64(req.SenderID)
	// Permission/block RPCs run before the transaction so the conversation row
	// lock is never held across network round-trips (review P1-1).
	if err := s.precheckSend(ctx, convID, senderID); err != nil {
		return nil, err
	}
	var resp *pb.SendMessageResp
	var created bool
	err := s.o.Store.Transaction(ctx, func(tx model.Store) error {
		var txErr error
		resp, created, txErr = s.sendInTx(ctx, tx, req, convID, senderID)
		return txErr
	})
	if err != nil {
		if errors.Is(err, errDuplicateMessage) {
			existing, qErr := s.o.Store.FindByClientMsgID(ctx, senderID, req.ClientMsgID)
			if qErr == nil {
				return existingResp(existing), nil
			}
			return nil, mapSendErr(qErr)
		}
		s.o.Logger.Error("send message failed", slog.Int64("conversationId", int64(convID)), slog.Any("error", err))
		return nil, mapSendErr(err)
	}
	if created {
		s.invalidate(ctx, convID)
	}
	return resp, nil
}

// errDuplicateMessage signals a concurrent insert of the same clientMsgId; the
// caller rolls back and re-reads the committed row outside the transaction
// snapshot (review P2-3).
var errDuplicateMessage = errors.New("duplicate clientMsgId")

// precheckSend validates conversation state and external relations without
// holding a database lock.
func (s *Service) precheckSend(ctx context.Context, convID, senderID uint64) error {
	conv, err := s.o.Store.GetConversation(ctx, convID)
	if err != nil {
		return s.storeErr("get conversation", err, errno.ConversationNotFound)
	}
	if conv.Status != model.ConversationNormal {
		return errno.New(errno.ConversationNotFound, "会话已解散")
	}
	return s.checkSendRelation(ctx, s.o.Store, conv, senderID)
}

func (s *Service) sendInTx(ctx context.Context, tx model.Store, req *pb.SendMessageReq, convID, senderID uint64) (*pb.SendMessageResp, bool, error) {
	conv, err := tx.LockConversation(ctx, convID)
	if err != nil {
		return nil, false, s.storeErr("lock conversation", err, errno.ConversationNotFound)
	}
	// Local state re-check inside the lock (review P2-2) adds defence in depth
	// against a group service that still allows sends.
	if conv.Status != model.ConversationNormal {
		return nil, false, errno.New(errno.ConversationNotFound, "会话已解散")
	}
	if err := checkMember(ctx, tx, convID, senderID); err != nil {
		return nil, false, s.storeErr("check member", err, 0)
	}
	content, err := s.validateContent(req)
	if err != nil {
		return nil, false, err
	}
	if err := s.checkReplyTo(ctx, tx, convID, req.ReplyToID); err != nil {
		return nil, false, err
	}
	if resp, found, err := s.findIdempotent(ctx, tx, senderID, req.ClientMsgID); found || err != nil {
		return resp, false, err
	}
	msg := s.buildMessage(req, conv, senderID, content)
	if err := tx.InsertMessage(ctx, msg); err != nil {
		if errors.Is(err, model.ErrDuplicate) {
			return nil, false, errDuplicateMessage
		}
		return nil, false, s.storeErr("insert message", err, 0)
	}
	if err := s.finishSendWrite(ctx, tx, conv, msg); err != nil {
		return nil, false, s.storeErr("finish send", err, 0)
	}
	return existingResp(msg), true, nil
}

func validateSendBasic(req *pb.SendMessageReq) error {
	if req == nil || req.ConversationID <= 0 || req.SenderID <= 0 {
		return errno.New(errno.InvalidParam, "会话或发送者无效")
	}
	if req.ClientMsgID == "" || len(req.ClientMsgID) > 64 {
		return errno.New(errno.InvalidParam, "clientMsgId 缺失或超长")
	}
	if req.ReplyToID < 0 {
		return errno.New(errno.InvalidParam, "replyToId 无效")
	}
	return nil
}

func (s *Service) checkSendRelation(ctx context.Context, tx model.Store, conv *model.Conversation, senderID uint64) error {
	if conv.Type == model.TypeGroup {
		if s.o.Groups == nil {
			return errno.New(errno.NotGroupMember, "群服务未接入")
		}
		groupID := conv.GroupID
		if groupID == 0 {
			groupID = conv.ID
		}
		return s.o.Groups.CheckSendPermission(ctx, int64(groupID), int64(senderID))
	}
	if s.o.Blocks == nil {
		return nil
	}
	peerID, err := otherMemberID(ctx, tx, conv.ID, senderID)
	if err != nil {
		return err
	}
	return s.checkBlockedPair(ctx, int64(senderID), int64(peerID))
}

func otherMemberID(ctx context.Context, st model.Store, convID, selfID uint64) (uint64, error) {
	ids, err := st.ActiveMemberIDs(ctx, convID)
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if id != selfID {
			return id, nil
		}
	}
	return 0, nil
}

func (s *Service) validateContent(req *pb.SendMessageReq) ([]byte, error) {
	if req.MsgType != int32(model.MsgTypeText) {
		return nil, errno.New(errno.InvalidParam, "M2 仅支持文本消息")
	}
	var body struct {
		Text string `json:"text"`
	}
	if len(req.Content) == 0 || json.Unmarshal(req.Content, &body) != nil {
		return nil, errno.New(errno.InvalidParam, "消息内容不是合法 JSON")
	}
	if strings.TrimSpace(body.Text) == "" {
		return nil, errno.New(errno.InvalidParam, "消息文本不能为空")
	}
	if utf8.RuneCountInString(body.Text) > s.o.Limits.TextMaxLen {
		return nil, errno.New(errno.InvalidParam, "消息文本超长")
	}
	normalized, err := json.Marshal(struct {
		Text string `json:"text"`
	}{Text: body.Text})
	if err != nil {
		return nil, errno.New(errno.InvalidParam, "消息内容无法序列化")
	}
	return normalized, nil
}

func (s *Service) checkReplyTo(ctx context.Context, tx model.Store, convID uint64, replyTo int64) error {
	if replyTo == 0 {
		return nil
	}
	if replyTo < 0 {
		return errno.New(errno.InvalidParam, "replyToId 无效")
	}
	parent, err := tx.GetMessage(ctx, uint64(replyTo))
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return errno.New(errno.MessageNotFound, "")
		}
		return s.storeErr("get reply parent", err, 0)
	}
	if parent.ConversationID != convID {
		return errno.New(errno.MessageNotFound, "被回复消息不在当前会话")
	}
	return nil
}

func (s *Service) findIdempotent(ctx context.Context, tx model.Store, senderID uint64, clientMsgID string) (*pb.SendMessageResp, bool, error) {
	existing, err := tx.FindByClientMsgID(ctx, senderID, clientMsgID)
	if err == nil {
		return existingResp(existing), true, nil
	}
	if errors.Is(err, model.ErrNotFound) {
		return nil, false, nil
	}
	return nil, true, s.storeErr("find idempotent", err, 0)
}

func (s *Service) replayDuplicate(ctx context.Context, tx model.Store, senderID uint64, clientMsgID string) (*pb.SendMessageResp, error) {
	existing, err := tx.FindByClientMsgID(ctx, senderID, clientMsgID)
	if err != nil {
		return nil, s.storeErr("replay duplicate", err, 0)
	}
	return existingResp(existing), nil
}

func existingResp(m *model.Message) *pb.SendMessageResp {
	resp := messageAck(m)
	dto := toMessageDTO(m)
	resp.Message = &dto
	return resp
}

func messageAck(m *model.Message) *pb.SendMessageResp {
	return &pb.SendMessageResp{
		MessageID: int64(m.ID), Seq: m.Seq,
		ConversationID: int64(m.ConversationID), CreatedAt: millis(m.CreatedAt),
	}
}

func (s *Service) buildMessage(req *pb.SendMessageReq, conv *model.Conversation, senderID uint64, content []byte) *model.Message {
	now := s.o.Now()
	return &model.Message{
		ID:             uint64(s.o.IDs()),
		ConversationID: conv.ID,
		Seq:            conv.LastSeq + 1,
		SenderID:       senderID,
		MsgType:        int8(req.MsgType),
		Content:        content,
		ClientMsgID:    req.ClientMsgID,
		ReplyToID:      uint64(req.ReplyToID),
		Status:         model.MessageNormal,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
}

// finishSendWrite updates the conversation tail, restores hidden single-chat
// members and enqueues message.created in the same transaction.
func (s *Service) finishSendWrite(ctx context.Context, tx model.Store, conv *model.Conversation, msg *model.Message) error {
	if err := tx.UpdateConversationTail(ctx, conv.ID, msg.Seq, msg.ID, msg.CreatedAt); err != nil {
		return err
	}
	if conv.Type == model.TypeSingle {
		if err := tx.ReactivateSingleMembers(ctx, conv.ID, msg.CreatedAt); err != nil {
			return err
		}
	}
	members, err := tx.ActiveMemberIDs(ctx, conv.ID)
	if err != nil {
		return err
	}
	conv.LastSeq, conv.LastMessageID, conv.LastMessageAt = msg.Seq, msg.ID, msg.CreatedAt
	payload := MessageEventPayload{
		ConversationID:   int64(conv.ID),
		ConversationType: int32(conv.Type),
		MemberIDs:        fanoutMemberIDs(members),
		Conversation:     convSummary(conv),
		Message:          toMessageDTO(msg),
	}
	return s.enqueue(ctx, tx, TopicIMMessage, "message.created", strconv.FormatInt(int64(conv.ID), 10), payload)
}

// MemberFanoutThreshold bounds inline memberIds in event payloads. Larger
// groups omit the list and the gateway pages members via ListMemberIDs, so
// event size stays bounded by the threshold (review P2-1).
const MemberFanoutThreshold = 200

func fanoutMemberIDs(members []uint64) []int64 {
	if len(members) > MemberFanoutThreshold {
		return nil
	}
	return toInt64IDs(members)
}

func toInt64IDs(ids []uint64) []int64 {
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		out = append(out, int64(id))
	}
	return out
}

func mapSendErr(err error) error {
	var biz *errno.Error
	if errors.As(err, &biz) && biz != nil {
		return biz
	}
	if errors.Is(err, model.ErrNotFound) {
		return errno.New(errno.ConversationNotFound, "")
	}
	return errno.New(errno.InternalError, "")
}
