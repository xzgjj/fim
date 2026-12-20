package logic

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"

	"fim/app/conversation/rpc/model"
	"fim/app/conversation/rpc/pb"
	"fim/pkg/errno"
)

// AppendCallRecord writes a msg_type=8 record into the caller/callee single
// conversation. It is idempotent by (callerId, clientMsgId="call:<callId>")
// and reuses the SendMessage transaction/seq/outbox pipeline (spec4-2 V-03).
func (s *Service) AppendCallRecord(ctx context.Context, req *pb.AppendCallRecordReq) (*pb.AppendCallRecordResp, error) {
	if err := validateCallRecordReq(req); err != nil {
		return nil, err
	}
	now := s.o.Now()
	conv, err := s.o.Store.CreateSingleConversation(ctx,
		s.singleConversation(req.CallerID, req.CalleeID, now),
		s.singleMembers(req.CallerID, req.CalleeID, now))
	if err != nil {
		s.o.Logger.Error("append call record conversation failed", slog.Any("error", err))
		return nil, errno.New(errno.InternalError, "")
	}
	rawContent, err := json.Marshal(callRecordContent{
		CallID: req.CallID, Media: req.Media, Duration: req.Duration, Status: req.Status,
	})
	if err != nil {
		return nil, errno.New(errno.InternalError, "")
	}
	content, err := s.validateContent(int32(model.MsgTypeCallRecord), rawContent, true)
	if err != nil {
		return nil, err
	}
	msgReq := &pb.SendMessageReq{
		ConversationID: int64(conv.ID),
		SenderID:       req.CallerID,
		ClientMsgID:    "call:" + req.CallID,
		MsgType:        int32(model.MsgTypeCallRecord),
		Content:        content,
	}
	convID, senderID := conv.ID, uint64(req.CallerID)
	var resp *pb.SendMessageResp
	var created bool
	err = s.o.Store.Transaction(ctx, func(tx model.Store) error {
		now := s.o.Now()
		if err := tx.UpsertMemberActive(ctx, convID, senderID, now); err != nil {
			return s.storeErr("reactivate caller member", err, 0)
		}
		if err := tx.UpsertMemberActive(ctx, convID, uint64(req.CalleeID), now); err != nil {
			return s.storeErr("reactivate callee member", err, 0)
		}
		var txErr error
		resp, created, txErr = s.sendInTx(ctx, tx, msgReq, convID, senderID, content)
		return txErr
	})
	if err != nil {
		if errors.Is(err, errDuplicateMessage) {
			existing, qErr := s.o.Store.FindByClientMsgID(ctx, convID, senderID, msgReq.ClientMsgID)
			if qErr == nil {
				return callRecordResp(existing), nil
			}
			return nil, mapSendErr(qErr)
		}
		s.o.Logger.Error("append call record failed", slog.Int64("conversationId", int64(convID)), slog.Any("error", err))
		return nil, mapSendErr(err)
	}
	if created {
		s.invalidate(ctx, convID)
		s.notifyOutbox()
	}
	return callRecordRespFromSend(resp), nil
}

func validateCallRecordReq(req *pb.AppendCallRecordReq) error {
	if req == nil || req.CallerID <= 0 || req.CalleeID <= 0 || req.CallerID == req.CalleeID {
		return errno.New(errno.InvalidParam, "通话记录参数无效")
	}
	if req.CallID == "" || len(req.CallID) > 48 || !validCallID(req.CallID) {
		return errno.New(errno.InvalidParam, "callId 无效")
	}
	if req.Media != "audio" && req.Media != "video" {
		return errno.New(errno.InvalidParam, "media 无效")
	}
	if req.Duration < 0 || req.Status < 1 || req.Status > 4 {
		return errno.New(errno.InvalidParam, "通话记录内容无效")
	}
	return nil
}

func validCallID(id string) bool {
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == ':' {
			continue
		}
		return false
	}
	return strings.TrimSpace(id) == id
}

func callRecordResp(m *model.Message) *pb.AppendCallRecordResp {
	return &pb.AppendCallRecordResp{
		MessageID: int64(m.ID), Seq: m.Seq,
		ConversationID: int64(m.ConversationID), CreatedAt: millis(m.CreatedAt),
	}
}

func callRecordRespFromSend(resp *pb.SendMessageResp) *pb.AppendCallRecordResp {
	if resp == nil {
		return &pb.AppendCallRecordResp{}
	}
	return &pb.AppendCallRecordResp{
		MessageID: resp.MessageID, Seq: resp.Seq,
		ConversationID: resp.ConversationID, CreatedAt: resp.CreatedAt,
		Message: resp.Message,
	}
}
