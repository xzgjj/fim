package logic

import (
	"context"
	"errors"
	"log/slog"
	"strconv"

	"fim/app/conversation/rpc/model"
	"fim/app/conversation/rpc/pb"
	"fim/pkg/errno"
)

// ReadEventPayload is the im.event.conversation conv.read payload.
type ReadEventPayload struct {
	ConversationID int64   `json:"conversationId"`
	MemberIDs      []int64 `json:"memberIds"`
	UserID         int64   `json:"userId"`
	ReadSeq        int64   `json:"readSeq"`
	LastSeq        int64   `json:"lastSeq"`
}

// PinEventPayload is the im.event.conversation conv.pin payload.
type PinEventPayload struct {
	ConversationID int64   `json:"conversationId"`
	MemberIDs      []int64 `json:"memberIds"`
	UserID         int64   `json:"userId"`
	Pinned         bool    `json:"pinned"`
	PinnedAt       int64   `json:"pinnedAt"`
}

// DeletedEventPayload is the im.event.conversation conv.deleted payload.
type DeletedEventPayload struct {
	ConversationID int64   `json:"conversationId"`
	MemberIDs      []int64 `json:"memberIds"`
	UserID         int64   `json:"userId"`
}

// MarkRead clamps read_seq to [0, last_seq] and keeps it monotonic (spec2-1 1.4).
func (s *Service) MarkRead(ctx context.Context, req *pb.MarkReadReq) (*pb.MarkReadResp, error) {
	if req == nil || req.UserID <= 0 || req.ConversationID <= 0 {
		return nil, errno.New(errno.InvalidParam, "已读参数无效")
	}
	var resp *pb.MarkReadResp
	err := s.o.Store.Transaction(ctx, func(tx model.Store) error {
		var txErr error
		resp, txErr = s.markReadInTx(ctx, tx, req)
		return txErr
	})
	if err != nil {
		s.o.Logger.Error("mark read failed", slog.Int64("conversationId", req.ConversationID), slog.Any("error", err))
		return nil, mapSendErr(err)
	}
	s.notifyOutbox()
	return resp, nil
}

func (s *Service) markReadInTx(ctx context.Context, tx model.Store, req *pb.MarkReadReq) (*pb.MarkReadResp, error) {
	convID, uid := uint64(req.ConversationID), uint64(req.UserID)
	// Read receipts do not allocate seq, so keep the hot conversation row out of
	// the lock chain. A slightly stale last_seq only clamps conservatively.
	conv, err := tx.GetConversation(ctx, convID)
	if err != nil {
		return nil, s.storeErr("get conversation", err, errno.ConversationNotFound)
	}
	if conv.Status != model.ConversationNormal {
		return nil, errno.New(errno.ConversationNotFound, "会话已解散")
	}
	if err := checkMember(ctx, tx, convID, uid); err != nil {
		return nil, s.storeErr("check member", err, 0)
	}
	clamped := clampReadSeq(req.ReadSeq, conv.LastSeq)
	effective, changed, err := tx.UpdateReadSeq(ctx, convID, uid, clamped, s.o.Now())
	if err != nil {
		return nil, s.storeErr("update read seq", err, errno.NotConversationMember)
	}
	if changed {
		members, err := tx.ActiveMemberIDs(ctx, convID)
		if err != nil {
			return nil, s.storeErr("list members", err, 0)
		}
		payload := ReadEventPayload{
			ConversationID: int64(convID), MemberIDs: fanoutMemberIDs(members),
			UserID: int64(uid), ReadSeq: effective, LastSeq: conv.LastSeq,
		}
		if err := s.enqueue(ctx, tx, TopicIMEvent, "conv.read", strconv.FormatInt(int64(convID), 10), payload); err != nil {
			return nil, s.storeErr("enqueue read", err, 0)
		}
	}
	return &pb.MarkReadResp{ConversationID: int64(convID), UserID: int64(uid), ReadSeq: effective}, nil
}

func clampReadSeq(readSeq, lastSeq int64) int64 {
	if readSeq < 0 {
		return 0
	}
	if readSeq > lastSeq {
		return lastSeq
	}
	return readSeq
}

// PinConversation pins/unpins a conversation for the caller (spec2-1 1.5).
func (s *Service) PinConversation(ctx context.Context, req *pb.PinConversationReq) (*pb.PinConversationResp, error) {
	if req == nil || req.UserID <= 0 || req.ConversationID <= 0 {
		return nil, errno.New(errno.InvalidParam, "置顶参数无效")
	}
	convID, uid := uint64(req.ConversationID), uint64(req.UserID)
	var resp *pb.PinConversationResp
	err := s.o.Store.Transaction(ctx, func(tx model.Store) error {
		var txErr error
		resp, txErr = s.pinInTx(ctx, tx, convID, uid, req.Pinned)
		return txErr
	})
	if err != nil {
		s.o.Logger.Error("pin failed", slog.Int64("conversationId", req.ConversationID), slog.Any("error", err))
		return nil, mapSendErr(err)
	}
	s.notifyOutbox()
	return resp, nil
}

func (s *Service) pinInTx(ctx context.Context, tx model.Store, convID, uid uint64, pinned bool) (*pb.PinConversationResp, error) {
	// Pin state is member-scoped and never changes seq; avoid the conversation
	// row lock so pin bursts do not serialize with sends.
	if _, err := tx.GetConversation(ctx, convID); err != nil {
		return nil, s.storeErr("get conversation", err, errno.ConversationNotFound)
	}
	if err := checkMember(ctx, tx, convID, uid); err != nil {
		return nil, s.storeErr("check member", err, 0)
	}
	current, _ := tx.GetMember(ctx, convID, uid)
	if current != nil && (current.Pinned == 1) == pinned {
		return &pb.PinConversationResp{
			ConversationID: int64(convID), Pinned: pinned, PinnedAt: millisPtr(current.PinnedAt),
		}, nil
	}
	m, err := tx.UpdatePin(ctx, convID, uid, pinned, s.o.Now())
	if err != nil {
		return nil, s.storeErr("update pin", err, errno.NotConversationMember)
	}
	// Pin only affects the caller; other members must not receive conv.pin.
	payload := PinEventPayload{
		ConversationID: int64(convID), UserID: int64(uid), Pinned: pinned, PinnedAt: millisPtr(m.PinnedAt),
	}
	if err := s.enqueue(ctx, tx, TopicIMEvent, "conv.pin", strconv.FormatInt(int64(convID), 10), payload); err != nil {
		return nil, s.storeErr("enqueue pin", err, 0)
	}
	return &pb.PinConversationResp{
		ConversationID: int64(convID), Pinned: pinned, PinnedAt: millisPtr(m.PinnedAt),
	}, nil
}

// DeleteConversation hides a single chat for the caller only (spec2-1 1.6).
// Group conversations validate membership in the DB first, then call the group
// service outside any transaction so no row lock is held across RPC.
func (s *Service) DeleteConversation(ctx context.Context, req *pb.DeleteConversationReq) (*pb.DeleteConversationResp, error) {
	if req == nil || req.UserID <= 0 || req.ConversationID <= 0 {
		return nil, errno.New(errno.InvalidParam, "删除参数无效")
	}
	convID, uid := uint64(req.ConversationID), uint64(req.UserID)
	var groupConv *model.Conversation
	err := s.o.Store.Transaction(ctx, func(tx model.Store) error {
		conv, err := tx.LockConversation(ctx, convID)
		if err != nil {
			return s.storeErr("lock conversation", err, errno.ConversationNotFound)
		}
		if err := checkMember(ctx, tx, convID, uid); err != nil {
			return s.storeErr("check member", err, 0)
		}
		if conv.Type == model.TypeGroup {
			groupConv = conv
			return nil
		}
		return s.deleteSingleInTx(ctx, tx, conv, uid)
	})
	if err != nil {
		s.o.Logger.Error("delete conversation failed", slog.Int64("conversationId", req.ConversationID), slog.Any("error", err))
		return nil, mapSendErr(err)
	}
	if groupConv != nil {
		if err := s.leaveGroup(ctx, groupConv, uid); err != nil {
			s.o.Logger.Error("leave group failed", slog.Int64("conversationId", req.ConversationID), slog.Any("error", err))
			return nil, mapSendErr(err)
		}
	}
	s.notifyOutbox()
	return &pb.DeleteConversationResp{}, nil
}

func (s *Service) deleteSingleInTx(ctx context.Context, tx model.Store, conv *model.Conversation, uid uint64) error {
	if _, err := tx.SetMemberStatus(ctx, conv.ID, uid, model.MemberLeft, s.o.Now()); err != nil {
		return s.storeErr("set member status", err, errno.NotConversationMember)
	}
	// Deleting a single chat hides it for the caller only.
	payload := DeletedEventPayload{ConversationID: int64(conv.ID), UserID: int64(uid)}
	if err := s.enqueue(ctx, tx, TopicIMEvent, "conv.deleted", strconv.FormatInt(int64(conv.ID), 10), payload); err != nil {
		return s.storeErr("enqueue delete", err, 0)
	}
	return nil
}

func (s *Service) leaveGroup(ctx context.Context, conv *model.Conversation, uid uint64) error {
	if s.o.Leaver == nil {
		return errno.New(errno.NotGroupConversation, "群聊退群由群服务处理")
	}
	if err := s.o.Leaver.LeaveGroup(ctx, int64(conv.GroupID), int64(uid)); err != nil {
		var biz *errno.Error
		if errors.As(err, &biz) && biz != nil {
			return biz
		}
		return errno.New(errno.InternalError, "")
	}
	// Keep the local projection consistent even if the group event is delayed
	// or lost (review P2-7); the consumer treats this update idempotently.
	if err := s.updateLocalLeave(ctx, conv.ID, uid); err != nil {
		s.o.Logger.Warn("local member leave update failed", slog.Int64("conversationId", int64(conv.ID)),
			slog.Int64("userId", int64(uid)), slog.Any("error", err))
	}
	return nil
}

func (s *Service) updateLocalLeave(ctx context.Context, convID, uid uint64) error {
	return s.o.Store.Transaction(ctx, func(tx model.Store) error {
		_, err := tx.SetMemberStatus(ctx, convID, uid, model.MemberLeft, s.o.Now())
		if errors.Is(err, model.ErrNotFound) {
			return nil
		}
		return err
	})
}
