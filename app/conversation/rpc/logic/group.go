package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"fim/app/conversation/rpc/model"
	"fim/app/conversation/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/redisx"
)

const groupMsgTypeSystem int8 = 7

// Group event types consumed from im.event.group.
const (
	evGroupMemberJoined  = "group.member.joined"
	evGroupMemberLeft    = "group.member.left"
	evGroupMemberKicked  = "group.member.kicked"
	evGroupDisbanded     = "group.disbanded"
	evGroupNoticePublish = "group.notice.published"
)

func groupUniqueKey(groupID int64) string { return "g:" + strconv.FormatInt(groupID, 10) }

// CreateGroupConversation creates (idempotently) the conversation for a group.
func (s *Service) CreateGroupConversation(ctx context.Context, req *pb.CreateGroupConversationReq) (*pb.CreateGroupConversationResp, error) {
	if req == nil || req.GroupID <= 0 || len(req.MemberIDs) == 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	now := s.o.Now()
	conv := &model.Conversation{
		ID: uint64(s.o.IDs()), Type: model.TypeGroup, UniqueKey: groupUniqueKey(req.GroupID),
		GroupID: uint64(req.GroupID), LastMessageAt: now,
		Status: model.ConversationNormal, CreatedAt: now, UpdatedAt: now,
	}
	seen := make(map[int64]bool, len(req.MemberIDs))
	members := make([]*model.ConversationMember, 0, len(req.MemberIDs))
	for _, uid := range req.MemberIDs {
		if uid <= 0 || seen[uid] {
			continue
		}
		seen[uid] = true
		members = append(members, &model.ConversationMember{
			ID: uint64(s.o.IDs()), UserID: uint64(uid), Status: model.MemberActive,
			LastMessageAt: now, JoinedAt: now, UpdatedAt: now,
		})
	}
	if len(members) == 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	stored, err := s.o.Store.CreateGroupConversation(ctx, conv, members)
	if err != nil {
		return nil, s.storeErr("create group conversation", err, 0)
	}
	return &pb.CreateGroupConversationResp{ConversationID: int64(stored.ID)}, nil
}

// DisbandGroupConversation marks a group conversation dissolved (idempotent).
func (s *Service) DisbandGroupConversation(ctx context.Context, req *pb.DisbandGroupConversationReq) (*pb.DisbandGroupConversationResp, error) {
	if req == nil || req.GroupID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	if err := s.o.Store.DisbandGroupConversation(ctx, uint64(req.GroupID), s.o.Now()); err != nil {
		return nil, s.storeErr("disband group conversation", err, 0)
	}
	return &pb.DisbandGroupConversationResp{}, nil
}

// ListMemberIDs pages active member ids for internal fan-out (R-06).
func (s *Service) ListMemberIDs(ctx context.Context, req *pb.ListMemberIDsReq) (*pb.ListMemberIDsResp, error) {
	if req == nil || req.ConversationID <= 0 || req.Cursor < 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	limit := int(req.Limit)
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	rows, err := s.o.Store.ListMemberIDsPage(ctx, uint64(req.ConversationID), uint64(req.Cursor), limit)
	if err != nil {
		return nil, s.storeErr("list member ids", err, 0)
	}
	ids := make([]int64, 0, len(rows))
	for _, id := range rows {
		ids = append(ids, int64(id))
	}
	var next int64
	if len(rows) == limit {
		next = int64(rows[len(rows)-1])
	}
	return &pb.ListMemberIDsResp{UserIDs: ids, NextCursor: next}, nil
}

type groupEventEnvelope struct {
	EventID   string          `json:"eventId"`
	EventType string          `json:"eventType"`
	Payload   json.RawMessage `json:"payload"`
}

type groupEventPayload struct {
	GroupID        int64   `json:"groupId"`
	ConversationID int64   `json:"conversationId"`
	OperatorID     int64   `json:"operatorId"`
	UserID         int64   `json:"userId"`
	TargetID       int64   `json:"targetId"`
	UserIDs        []int64 `json:"userIds"`
	Content        string  `json:"content"`
}

// ConsumeGroupEvent consumes one im.event.group record idempotently and
// converges conversation state (members, system hints, dissolved status).
func (s *Service) ConsumeGroupEvent(ctx context.Context, raw []byte) error {
	var env groupEventEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return errno.New(errno.InvalidParam, "事件格式错误")
	}
	if s.o.Redis != nil && env.EventID != "" {
		done, err := redisx.IsConsumed(ctx, s.o.Redis, env.EventID)
		if err != nil {
			return err
		}
		if done {
			return nil
		}
	}
	if err := s.applyGroupEvent(ctx, env); err != nil {
		return err
	}
	if s.o.Redis != nil && env.EventID != "" {
		if err := redisx.MarkConsumed(ctx, s.o.Redis, env.EventID, s.o.DedupTTL); err != nil {
			s.o.Logger.Warn("mark group event consumed failed", slog.Any("error", err))
		}
	}
	return nil
}

func (s *Service) applyGroupEvent(ctx context.Context, env groupEventEnvelope) error {
	if env.EventType == evGroupDisbanded {
		var p groupEventPayload
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return errno.New(errno.InvalidParam, "事件载荷错误")
		}
		if p.GroupID <= 0 {
			return nil
		}
		if err := s.o.Store.DisbandGroupConversation(ctx, uint64(p.GroupID), s.o.Now()); err != nil {
			return s.storeErr("consume group disbanded", err, 0)
		}
		return nil
	}
	switch env.EventType {
	case evGroupMemberJoined, evGroupMemberLeft, evGroupMemberKicked, evGroupNoticePublish:
	default:
		return nil
	}
	var p groupEventPayload
	if err := json.Unmarshal(env.Payload, &p); err != nil {
		return errno.New(errno.InvalidParam, "事件载荷错误")
	}
	if p.ConversationID <= 0 {
		return nil
	}
	convID := uint64(p.ConversationID)
	err := s.o.Store.Transaction(ctx, func(tx model.Store) error {
		return s.applyGroupEventTx(ctx, tx, env.EventType, convID, &p)
	})
	if err != nil {
		var biz *errno.Error
		if errors.As(err, &biz) && biz != nil {
			return biz
		}
		return s.storeErr("consume group event", err, 0)
	}
	s.invalidate(ctx, convID)
	s.notifyOutbox()
	return nil
}

func (s *Service) applyGroupEventTx(ctx context.Context, tx model.Store, eventType string, convID uint64, p *groupEventPayload) error {
	conv, err := tx.LockConversation(ctx, convID)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil
		}
		return err
	}
	now := s.o.Now()
	tip := ""
	switch eventType {
	case evGroupMemberJoined:
		for _, uid := range memberJoinIDs(p) {
			if err := tx.UpsertMemberActive(ctx, conv.ID, uint64(uid), now); err != nil {
				return err
			}
		}
		tip = "新成员加入了群聊"
	case evGroupMemberLeft:
		if err := s.markMemberLeft(ctx, tx, conv.ID, memberLeaveID(p), now); err != nil {
			return err
		}
		tip = "有成员退出了群聊"
	case evGroupMemberKicked:
		if err := s.markMemberLeft(ctx, tx, conv.ID, memberLeaveID(p), now); err != nil {
			return err
		}
		tip = "有成员被移出群聊"
	case evGroupNoticePublish:
		tip = "群公告：" + p.Content
	}
	_, err = s.writeSystemMessage(ctx, tx, conv, tip, now)
	return err
}

func memberJoinIDs(p *groupEventPayload) []int64 {
	out := make([]int64, 0, len(p.UserIDs)+1)
	for _, id := range p.UserIDs {
		if id > 0 {
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		for _, id := range []int64{p.TargetID, p.UserID} {
			if id > 0 {
				out = append(out, id)
				break
			}
		}
	}
	return out
}

func memberLeaveID(p *groupEventPayload) int64 {
	if p.TargetID > 0 {
		return p.TargetID
	}
	if p.UserID > 0 {
		return p.UserID
	}
	return p.OperatorID
}

func (s *Service) markMemberLeft(ctx context.Context, tx model.Store, convID uint64, rawID int64, now time.Time) error {
	if rawID <= 0 {
		return nil
	}
	userID := uint64(rawID)
	if _, err := tx.LockMember(ctx, convID, userID); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil
		}
		return err
	}
	_, err := tx.SetMemberStatus(ctx, convID, userID, model.MemberLeft, now)
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		return err
	}
	return nil
}

// writeSystemMessage appends one msg_type=7 hint and enqueues message.created.
func (s *Service) writeSystemMessage(ctx context.Context, tx model.Store, conv *model.Conversation, text string,
	now time.Time) (*model.Message, error) {
	members, err := tx.ActiveMemberIDs(ctx, conv.ID)
	if err != nil {
		return nil, err
	}
	content, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		return nil, err
	}
	seq := conv.LastSeq + 1
	msg := &model.Message{
		ID: uint64(s.o.IDs()), ConversationID: conv.ID, Seq: seq, SenderID: 0,
		MsgType: groupMsgTypeSystem, Content: content,
		ClientMsgID: fmt.Sprintf("sys-%d-%d", conv.ID, seq), Status: model.MessageNormal,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := tx.InsertMessage(ctx, msg); err != nil {
		return nil, err
	}
	if err := tx.UpdateConversationTail(ctx, conv.ID, msg.Seq, msg.ID, msg.CreatedAt); err != nil {
		return nil, err
	}
	conv.LastSeq, conv.LastMessageID, conv.LastMessageAt = msg.Seq, msg.ID, msg.CreatedAt
	payload := MessageEventPayload{
		ConversationID: int64(conv.ID), ConversationType: int32(conv.Type),
		MemberIDs: fanoutMemberIDs(members), Conversation: convSummary(conv), Message: toMessageDTO(msg),
	}
	if err := s.enqueue(ctx, tx, TopicIMMessage, "message.created", strconv.FormatInt(int64(conv.ID), 10), payload); err != nil {
		return nil, err
	}
	s.o.Logger.Debug("group system message written", slog.Int64("conversationId", int64(conv.ID)), slog.Int64("seq", seq))
	return msg, nil
}
