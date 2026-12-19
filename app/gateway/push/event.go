package push

import (
	"context"
	"encoding/json"
	"errors"

	"fim/pkg/imdto"
	"fim/pkg/wsproto"
)

// Envelope mirrors outbox.Envelope for Kafka decoding.
type Envelope struct {
	EventID    string          `json:"eventId"`
	EventType  string          `json:"eventType"`
	TraceID    string          `json:"traceId"`
	OccurredAt int64           `json:"occurredAt"`
	Producer   string          `json:"producer"`
	Payload    json.RawMessage `json:"payload"`
}

// MessageCreatedPayload is the im.message message.created payload.
type MessageCreatedPayload struct {
	ConversationID   int64                     `json:"conversationId"`
	ConversationType int32                     `json:"conversationType"`
	MemberIDs        []int64                   `json:"memberIds"`
	Conversation     imdto.ConversationSummary `json:"conversation"`
	Message          imdto.MessageDTO          `json:"message"`
}

// RecallPayload is the message.recalled payload.
type RecallPayload struct {
	ConversationID int64   `json:"conversationId"`
	MemberIDs      []int64 `json:"memberIds"`
	MessageID      int64   `json:"messageId"`
	OperatorID     int64   `json:"operatorId"`
	RecalledAt     int64   `json:"recalledAt"`
	Seq            int64   `json:"seq"`
}

// EditPayload is the message.edited payload.
type EditPayload struct {
	ConversationID int64                     `json:"conversationId"`
	MemberIDs      []int64                   `json:"memberIds"`
	MessageID      int64                     `json:"messageId"`
	OperatorID     int64                     `json:"operatorId"`
	EditedAt       int64                     `json:"editedAt"`
	Conversation   imdto.ConversationSummary `json:"conversation"`
	Message        imdto.MessageDTO          `json:"message"`
}

// ReadPayload is the conv.read payload.
type ReadPayload struct {
	ConversationID int64   `json:"conversationId"`
	MemberIDs      []int64 `json:"memberIds"`
	UserID         int64   `json:"userId"`
	ReadSeq        int64   `json:"readSeq"`
	LastSeq        int64   `json:"lastSeq"`
}

// PinPayload is the conv.pin payload.
type PinPayload struct {
	ConversationID int64   `json:"conversationId"`
	MemberIDs      []int64 `json:"memberIds"`
	UserID         int64   `json:"userId"`
	Pinned         bool    `json:"pinned"`
	PinnedAt       int64   `json:"pinnedAt"`
}

// DeletedPayload is the conv.deleted payload.
type DeletedPayload struct {
	ConversationID int64   `json:"conversationId"`
	MemberIDs      []int64 `json:"memberIds"`
	UserID         int64   `json:"userId"`
}

// AuthPayload is the im.event.auth payload subset consumed by gateway.
type AuthPayload struct {
	UserID   int64  `json:"userId"`
	DeviceID string `json:"deviceId"`
	Reason   string `json:"reason"`
}

// PresenceDevice is one online device entry in presence events.
type PresenceDevice struct {
	DeviceID  string `json:"deviceId"`
	GatewayID string `json:"gatewayId"`
}

// PresenceEventPayload is the im.event.presence payload.
type PresenceEventPayload struct {
	UserID       int64            `json:"userId"`
	Online       bool             `json:"online"`
	Devices      []PresenceDevice `json:"devices,omitempty"`
	TS           int64            `json:"ts,omitempty"`
	LastActiveAt int64            `json:"lastActiveAt,omitempty"`
}

// Action is one routing decision for an event.
type Action struct {
	UserID     int64
	DeviceID   string // empty means all devices of UserID
	Frame      []byte // pre-encoded outbound WS frame
	KickReason string // non-empty means send kick then close
}

// FriendResolver lists friend ids for presence fan-out / presence query.
type FriendResolver interface {
	ListFriendIDs(ctx context.Context, userID int64) ([]int64, error)
}

// GroupMemberLister resolves member ids of a large group when the event
// payload omits memberIds (spec3-2 R-06).
type GroupMemberLister func(ctx context.Context, groupID, conversationID int64) ([]int64, error)

// Translator turns Kafka envelopes into delivery actions.
type Translator struct {
	Friends      FriendResolver
	GroupMembers GroupMemberLister
}

// Translate decodes one event and returns its actions. Malformed payloads
// return an error so the consumer can retry and eventually DLQ them.
func (t *Translator) Translate(ctx context.Context, topic string, ev *Envelope) ([]Action, error) {
	switch topic {
	case TopicMessage:
		return t.translateMessage(ctx, ev)
	case TopicConversation:
		return t.translateConversation(ctx, ev)
	case TopicAuth:
		return t.translateAuth(ev)
	case TopicPresence:
		return t.translatePresence(ctx, ev)
	case TopicUser:
		return t.translateUser(ev)
	case TopicGroup:
		return t.translateGroup(ctx, ev)
	default:
		return nil, nil
	}
}

func (t *Translator) translateMessage(ctx context.Context, ev *Envelope) ([]Action, error) {
	if ev.EventType != "message.created" {
		return nil, nil
	}
	var p MessageCreatedPayload
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return nil, err
	}
	if len(p.MemberIDs) == 0 && t.GroupMembers != nil && p.ConversationID > 0 {
		ids, err := t.GroupMembers(ctx, 0, p.ConversationID)
		if err != nil {
			return nil, err
		}
		p.MemberIDs = ids
	}
	pushFrame, err := wsproto.Encode(wsproto.CmdMsgPush, "", map[string]any{"message": p.Message})
	if err != nil {
		return nil, errors.New("push: encode msg.push: " + err.Error())
	}
	conv := imdto.ConversationDTO{
		ID: p.Conversation.ID, Type: p.ConversationType, GroupID: p.Conversation.GroupID,
		LastSeq:       p.Conversation.LastSeq,
		LastMessageID: p.Conversation.LastMessageID, LastMessageAt: p.Conversation.LastMessageAt,
		LastMessage: &p.Message,
	}
	convFrame, err := wsproto.Encode(wsproto.CmdConvUpdate, "", map[string]any{"conversation": conv})
	if err != nil {
		return nil, errors.New("push: encode conv.update: " + err.Error())
	}
	return fanout(p.MemberIDs, pushFrame, convFrame), nil
}

func (t *Translator) translateConversation(ctx context.Context, ev *Envelope) ([]Action, error) {
	switch ev.EventType {
	case "message.recalled":
		return t.translateRecall(ctx, ev)
	case "message.edited":
		return t.translateEdit(ctx, ev)
	case "conv.read":
		return t.translateRead(ctx, ev)
	case "conv.pin":
		return t.translatePin(ev)
	case "conv.deleted":
		return t.translateDeleted(ev)
	default:
		return nil, nil
	}
}

func (t *Translator) translateRecall(ctx context.Context, ev *Envelope) ([]Action, error) {
	var p RecallPayload
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return nil, err
	}
	recipients, err := t.conversationRecipients(ctx, p.ConversationID, p.MemberIDs, p.OperatorID)
	if err != nil {
		return nil, err
	}
	recall := mustFrame(wsproto.CmdMsgRecall, map[string]any{
		"conversationId": p.ConversationID, "messageId": p.MessageID,
		"operatorId": p.OperatorID, "recalledAt": p.RecalledAt,
	})
	conv := mustFrame(wsproto.CmdConvUpdate, map[string]any{
		"conversation": map[string]any{"id": p.ConversationID, "lastSeq": p.Seq},
	})
	return fanout(recipients, recall, conv), nil
}

func (t *Translator) translateEdit(ctx context.Context, ev *Envelope) ([]Action, error) {
	var p EditPayload
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return nil, err
	}
	recipients, err := t.conversationRecipients(ctx, p.ConversationID, p.MemberIDs, p.OperatorID)
	if err != nil {
		return nil, err
	}
	edit := mustFrame(wsproto.CmdMsgEdit, map[string]any{
		"conversationId": p.ConversationID, "messageId": p.MessageID,
		"operatorId": p.OperatorID, "editedAt": p.EditedAt, "message": p.Message,
	})
	// Only the latest message changes the conversation list preview.
	if p.Conversation.LastMessageID != p.MessageID {
		return fanout(recipients, edit), nil
	}
	conv := mustFrame(wsproto.CmdConvUpdate, map[string]any{
		"conversation": map[string]any{
			"id": p.ConversationID, "lastSeq": p.Conversation.LastSeq,
			"lastMessageId": p.Conversation.LastMessageID, "lastMessageAt": p.Conversation.LastMessageAt,
			"lastMessage": p.Message,
		},
	})
	return fanout(recipients, edit, conv), nil
}

func (t *Translator) translateRead(ctx context.Context, ev *Envelope) ([]Action, error) {
	var p ReadPayload
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return nil, err
	}
	recipients, err := t.conversationRecipients(ctx, p.ConversationID, p.MemberIDs, p.UserID)
	if err != nil {
		return nil, err
	}
	frame := mustFrame(wsproto.CmdMsgRead, map[string]any{
		"conversationId": p.ConversationID, "userId": p.UserID, "readSeq": p.ReadSeq,
	})
	return fanout(recipients, frame), nil
}

// conversationRecipients resolves members lazily for large conversations whose
// event payload omits memberIds to keep Kafka messages bounded.
func (t *Translator) conversationRecipients(ctx context.Context, convID int64, memberIDs []int64, fallback int64) ([]int64, error) {
	if len(memberIDs) > 0 {
		return memberIDs, nil
	}
	if t.GroupMembers != nil && convID > 0 {
		ids, err := t.GroupMembers(ctx, 0, convID)
		if err != nil {
			return nil, err
		}
		if len(ids) > 0 {
			return ids, nil
		}
	}
	if fallback > 0 {
		return []int64{fallback}, nil
	}
	return nil, nil
}

func (t *Translator) translatePin(ev *Envelope) ([]Action, error) {
	var p PinPayload
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return nil, err
	}
	frame := mustFrame(wsproto.CmdConvUpdate, map[string]any{
		"conversation": map[string]any{"id": p.ConversationID, "pinned": p.Pinned, "pinnedAt": p.PinnedAt},
	})
	return []Action{{UserID: p.UserID, Frame: frame}}, nil
}

func (t *Translator) translateDeleted(ev *Envelope) ([]Action, error) {
	var p DeletedPayload
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return nil, err
	}
	frame := mustFrame(wsproto.CmdConvUpdate, map[string]any{
		"conversation": map[string]any{"id": p.ConversationID, "status": 1},
	})
	return []Action{{UserID: p.UserID, Frame: frame}}, nil
}

func (t *Translator) translateAuth(ev *Envelope) ([]Action, error) {
	var reason string
	switch ev.EventType {
	case "user.banned":
		reason = "banned"
	case "session.revoked":
		reason = "revoked"
	default:
		return nil, nil
	}
	var p AuthPayload
	if len(ev.Payload) > 0 {
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, err
		}
	}
	if p.UserID <= 0 {
		return nil, errors.New("push: auth event missing userId")
	}
	if p.Reason != "" {
		reason = p.Reason
	}
	return []Action{{UserID: p.UserID, DeviceID: p.DeviceID, KickReason: reason}}, nil
}

func (t *Translator) translatePresence(ctx context.Context, ev *Envelope) ([]Action, error) {
	if ev.EventType != "presence.online" && ev.EventType != "presence.offline" && ev.EventType != "presence.update" {
		return nil, nil
	}
	var p PresenceEventPayload
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return nil, err
	}
	if p.UserID <= 0 || t.Friends == nil {
		return nil, nil
	}
	friends, err := t.Friends.ListFriendIDs(ctx, p.UserID)
	if err != nil {
		return nil, err
	}
	lastActive := p.LastActiveAt
	if lastActive == 0 {
		lastActive = p.TS
	}
	frame := mustFrame(wsproto.CmdPresenceUpdate, map[string]any{
		"userId": p.UserID, "online": p.Online, "devices": p.Devices, "lastActiveAt": lastActive,
	})
	out := make([]Action, 0, len(friends))
	for _, fid := range friends {
		if fid > 0 {
			out = append(out, Action{UserID: fid, Frame: frame})
		}
	}
	return out, nil
}

// UserEventPayload covers im.event.user payloads consumed as WS frames.
type UserEventPayload struct {
	RequestID  int64  `json:"requestId,omitempty"`
	FromUserID int64  `json:"fromUserId,omitempty"`
	ToUserID   int64  `json:"toUserId,omitempty"`
	Message    string `json:"message,omitempty"`
	Result     string `json:"result,omitempty"`
	OperatorID int64  `json:"operatorId,omitempty"`
	FriendID   int64  `json:"friendId,omitempty"`
}

func (t *Translator) translateUser(ev *Envelope) ([]Action, error) {
	if ev.EventType != "friend.apply" && ev.EventType != "friend.accept" && ev.EventType != "friend.delete" {
		return nil, nil
	}
	var p UserEventPayload
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return nil, err
	}
	switch ev.EventType {
	case "friend.apply":
		if p.ToUserID <= 0 {
			return nil, errors.New("push: friend.apply missing toUserId")
		}
		frame := mustFrame(wsproto.CmdFriendApply, map[string]any{
			"requestId": p.RequestID, "fromUserId": p.FromUserID, "toUserId": p.ToUserID, "message": p.Message,
		})
		return []Action{{UserID: p.ToUserID, Frame: frame}}, nil
	case "friend.accept":
		frame := mustFrame(wsproto.CmdFriendAccept, map[string]any{
			"requestId": p.RequestID, "fromUserId": p.FromUserID, "toUserId": p.ToUserID, "result": p.Result,
		})
		return fanout(dedupeIDs(p.FromUserID, p.ToUserID), frame), nil
	default:
		frame := mustFrame(wsproto.CmdFriendDelete, map[string]any{
			"operatorId": p.OperatorID, "friendId": p.FriendID,
		})
		return fanout(dedupeIDs(p.OperatorID, p.FriendID), frame), nil
	}
}

func (t *Translator) translateGroup(ctx context.Context, ev *Envelope) ([]Action, error) {
	var payload map[string]any
	if err := json.Unmarshal(ev.Payload, &payload); err != nil {
		return nil, err
	}
	groupID := int64Field(payload, "groupId")
	convID := int64Field(payload, "conversationId")
	var recipients []int64
	switch ev.EventType {
	case "group.join.applied":
		// Join applications carry the applicant's message, so only owners/admins
		// may receive them; never fall back to the full member list in large groups.
		recipients = int64Slice(payload["managerIds"])
	case "group.join.rejected":
		recipients = append(recipients, int64Field(payload, "targetId"), int64Field(payload, "userId"))
	default:
		recipients = int64Slice(payload["memberIds"])
		if len(recipients) == 0 && t.GroupMembers != nil && groupID > 0 {
			ids, err := t.GroupMembers(ctx, groupID, convID)
			if err != nil {
				return nil, err
			}
			recipients = ids
		}
		recipients = append(recipients, int64Field(payload, "targetId"), int64Field(payload, "userId"))
	}
	frame, err := wsproto.Encode(wsproto.CmdGroupNotify, "", map[string]any{
		"groupId": groupID, "eventType": ev.EventType, "data": payload,
	})
	if err != nil {
		return nil, err
	}
	return fanout(dedupeIDs(recipients...), frame), nil
}

func int64Field(m map[string]any, key string) int64 {
	if v, ok := m[key].(float64); ok {
		return int64(v)
	}
	return 0
}

func int64Slice(v any) []int64 {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]int64, 0, len(list))
	for _, item := range list {
		if f, ok := item.(float64); ok && f > 0 {
			out = append(out, int64(f))
		}
	}
	return out
}

func dedupeIDs(ids ...int64) []int64 {
	seen := make(map[int64]bool, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func fanout(userIDs []int64, frames ...[]byte) []Action {
	out := make([]Action, 0, len(userIDs)*len(frames))
	for _, uid := range userIDs {
		if uid <= 0 {
			continue
		}
		for _, f := range frames {
			out = append(out, Action{UserID: uid, Frame: f})
		}
	}
	return out
}

func mustFrame(cmd string, data any) []byte {
	raw, err := wsproto.Encode(cmd, "", data)
	if err != nil {
		panic("push: static frame encode failed: " + err.Error())
	}
	return raw
}
