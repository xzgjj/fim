package gateway_test

import (
	"context"
	"testing"

	"fim/app/gateway/push"
	"fim/pkg/wsproto"
)

func TestTranslatorGroupJoinAppliedTargetsManagersOnly(t *testing.T) {
	called := false
	tr := &push.Translator{GroupMembers: func(context.Context, int64, int64) ([]int64, error) {
		called = true
		return []int64{1, 2, 3, 500}, nil
	}}
	env := mustEnvelope(t, "g1", "group.join.applied", map[string]any{
		"groupId": 42, "conversationId": 7, "operatorId": 99, "userId": 99,
		"requestId": 5, "message": "secret", "managerIds": []int64{1, 2},
	})
	actions, err := tr.Translate(context.Background(), push.TopicGroup, &env)
	mustNoErr(t, err, "join applied")
	mustTrue(t, !called, "join.applied must not load the full member list")
	mustTrue(t, len(actions) == 2, "actions=%+v", actions)
	got := map[int64]bool{}
	for _, a := range actions {
		got[a.UserID] = true
		cmd, data := frameCmd(t, a.Frame)
		mustTrue(t, cmd.Cmd == wsproto.CmdGroupNotify, "cmd=%s", cmd.Cmd)
		mustTrue(t, data["eventType"] == "group.join.applied", "event=%v", data["eventType"])
	}
	mustTrue(t, got[1] && got[2] && !got[99] && !got[3] && !got[500], "recipients=%v", got)
}

func TestTranslatorGroupJoinRejectedAndMemberFallback(t *testing.T) {
	calls := 0
	tr := &push.Translator{GroupMembers: func(context.Context, int64, int64) ([]int64, error) {
		calls++
		return []int64{1, 2, 3, 4}, nil
	}}
	rejected := mustEnvelope(t, "g2", "group.join.rejected", map[string]any{
		"groupId": 42, "conversationId": 7, "targetId": 99, "userId": 99,
	})
	actions, err := tr.Translate(context.Background(), push.TopicGroup, &rejected)
	mustNoErr(t, err, "join rejected")
	mustTrue(t, len(actions) == 1 && actions[0].UserID == 99, "rejected actions=%+v", actions)
	mustTrue(t, calls == 0, "rejected must not load members")
	muted := mustEnvelope(t, "g3", "group.muted", map[string]any{
		"groupId": 42, "conversationId": 7, "targetId": 5, "userId": 5,
	})
	actions, err = tr.Translate(context.Background(), push.TopicGroup, &muted)
	mustNoErr(t, err, "muted")
	mustTrue(t, calls == 1 && len(actions) == 5, "muted fallback calls=%d actions=%+v", calls, actions)
}
