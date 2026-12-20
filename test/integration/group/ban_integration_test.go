//go:build integration

package group_integration_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	"fim/app/gateway/push"
	"fim/app/group/rpc/logic"
	"fim/app/group/rpc/model"
	groupb "fim/app/group/rpc/pb"
	"fim/pkg/adminauth"
	"fim/pkg/errno"
	"fim/pkg/outbox"
	"fim/pkg/wsproto"
)

type banTestUsers struct{}

func (banTestUsers) GetUsers(context.Context, []int64) ([]logic.UserInfo, error) { return nil, nil }
func (banTestUsers) IsBlocked(context.Context, int64, int64) (bool, error)       { return false, nil }
func (banTestUsers) IsBlockedBatch(context.Context, int64, []int64) (map[int64]bool, error) {
	return nil, nil
}

type banTestConv struct{}

func (banTestConv) CreateGroupConversation(context.Context, int64, []int64) (int64, error) {
	return 0, nil
}
func (banTestConv) DisbandGroupConversation(context.Context, int64) error { return nil }

func TestGroupBanRejectsSendAndNotifiesMembers(t *testing.T) {
	db := openGroupTestDB(t)
	igNoErr(t, db.AutoMigrate(&outbox.Row{}), "migrate outbox")
	t.Cleanup(func() {
		_ = db.Where("topic = ?", "im.event.group").Delete(&outbox.Row{}).Error
	})
	store := model.NewGormStore(db)
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	const groupID, convID = 9301, 8341
	igNoErr(t, store.InsertGroup(ctx, &model.GroupInfo{
		ID: groupID, GroupNo: "BAN9301", ConversationID: convID, Name: "封禁测试群", OwnerID: 1,
		MemberCount: 2, MaxMember: 500, Status: model.GroupActive, CreatedAt: now, UpdatedAt: now,
	}), "insert group")
	igNoErr(t, store.InsertMember(ctx, &model.GroupMember{
		ID: 1, GroupID: groupID, UserID: 1, Role: model.RoleOwner, Status: model.MemberActive, JoinedAt: now, UpdatedAt: now,
	}), "insert owner")
	igNoErr(t, store.InsertMember(ctx, &model.GroupMember{
		ID: 2, GroupID: groupID, UserID: 2, Role: model.RoleUser, Status: model.MemberActive, JoinedAt: now, UpdatedAt: now,
	}), "insert member")

	svc, err := logic.New(logic.Options{
		Store: store, Users: banTestUsers{}, Conv: banTestConv{},
		IDs: func() int64 { return 1 }, Now: func() time.Time { return now },
		Limits: logic.Limits{
			MaxMember: 500, MuteMaxMinutes: 100, BroadcastThreshold: 200, NoticeMaxLen: 1000,
			NameMaxLen: 32, ApplyMessageMax: 200, SearchMax: 50, PageMax: 50, MaxGroupNoRetry: 5,
		},
		Producer: "group", AdminToken: "admin-internal",
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	igNoErr(t, err, "new group logic")
	adminCtx := adminauth.WithIncoming(ctx, "admin-internal", 9, adminauth.RoleAdmin)
	resp, err := svc.AdminSetGroupStatus(adminCtx, &groupb.AdminSetGroupStatusReq{
		GroupID: groupID, Status: int32(model.GroupBanned), Reason: "违规封禁",
	})
	igNoErr(t, err, "ban group")
	igTrue(t, resp.Group != nil && resp.Group.Status == int32(model.GroupBanned), "resp=%+v", resp.Group)

	_, sendErr := svc.CheckSendPermission(ctx, &groupb.CheckSendPermissionReq{GroupID: groupID, UserID: 1})
	code := int32(errno.CodeOf(sendErr))
	igTrue(t, code == 50003 && errno.Is(sendErr, errno.GroupDisbanded), "send after ban err=%v code=%d", sendErr, code)

	var row outbox.Row
	igNoErr(t, db.Where("topic = ?", "im.event.group").Order("id DESC").First(&row).Error, "read outbox")
	var envelope struct {
		EventType string          `json:"eventType"`
		Payload   json.RawMessage `json:"payload"`
	}
	igNoErr(t, json.Unmarshal(row.Payload, &envelope), "decode outbox envelope")
	igTrue(t, envelope.EventType == logic.EventBanned, "eventType=%q", envelope.EventType)
	var payload map[string]any
	igNoErr(t, json.Unmarshal(envelope.Payload, &payload), "decode event payload")
	igTrue(t, payload["reason"] == "违规封禁" && int64Field(payload["groupId"]) == groupID, "payload=%v", payload)
	_, hasMembers := payload["memberIds"]
	igTrue(t, !hasMembers, "admin ban event must let gateway resolve members: %v", payload)

	translator := &push.Translator{GroupMembers: func(ctx context.Context, gid, _ int64) ([]int64, error) {
		return store.ListMemberIDs(ctx, uint64(gid))
	}}
	actions, err := translator.Translate(ctx, push.TopicGroup, &push.Envelope{
		EventType: envelope.EventType, Payload: envelope.Payload,
	})
	igNoErr(t, err, "translate group.banned")
	igTrue(t, len(actions) == 2, "actions=%+v", actions)
	recipients := map[int64]bool{}
	for _, action := range actions {
		recipients[action.UserID] = true
		frame, decodeErr := wsproto.Decode(action.Frame, 0)
		igNoErr(t, decodeErr, "decode ws frame")
		igTrue(t, frame.Cmd == wsproto.CmdGroupNotify, "cmd=%s", frame.Cmd)
		var data map[string]any
		igNoErr(t, json.Unmarshal(frame.Data, &data), "decode frame data")
		igTrue(t, data["eventType"] == logic.EventBanned, "frame data=%v", data)
	}
	igTrue(t, recipients[1] && recipients[2], "recipients=%v", recipients)
}

func int64Field(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	default:
		return 0
	}
}
