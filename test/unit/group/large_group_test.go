package group_test

import (
	"fmt"
	"testing"
	"time"

	"fim/app/group/rpc/logic"
	"fim/app/group/rpc/model"
	groupb "fim/app/group/rpc/pb"
)

func newLargeHarness(t *testing.T, userCount int) *harness {
	t.Helper()
	st := newMemStore()
	users := &fakeUsers{users: map[int64]logic.UserInfo{}, blocked: map[[2]int64]bool{}}
	for i := 1; i <= userCount; i++ {
		id := int64(i)
		users.users[id] = logic.UserInfo{UserID: id, Account: fmt.Sprintf("user%d", i), Nickname: fmt.Sprintf("用户%d", i)}
	}
	conv := &fakeConv{nextID: 700}
	h := &harness{store: st, users: users, conv: conv, now: time.Unix(1700000000, 0)}
	h.seq = 100
	svc, err := logic.New(logic.Options{
		Store: st, Users: users, Conv: conv, AdminToken: "test-admin-token",
		IDs: func() int64 { h.seq++; return h.seq },
		Now: func() time.Time { return h.now },
		Limits: logic.Limits{
			MaxMember: 500, MuteMaxMinutes: 60, BroadcastThreshold: 200,
			NoticeMaxLen: 500, NameMaxLen: 30, ApplyMessageMax: 200, SearchMax: 20, PageMax: 500,
		},
	})
	if err != nil {
		t.Fatalf("logic.New: %v", err)
	}
	h.svc = svc
	return h
}

func idRange(from, to int64) []int64 {
	out := make([]int64, 0, to-from+1)
	for id := from; id <= to; id++ {
		out = append(out, id)
	}
	return out
}

func assertBatchSizes(t *testing.T, got, want []int) {
	t.Helper()
	gAssert(t, len(got) == len(want), "batch sizes=%v want=%v", got, want)
	for i := range want {
		gAssert(t, got[i] == want[i], "batch sizes=%v want=%v", got, want)
	}
}

func TestCreateGroupLoadsMoreThan200Users(t *testing.T) {
	h := newLargeHarness(t, 201)
	resp, err := h.svc.CreateGroup(t.Context(), &groupb.CreateGroupReq{
		OwnerID: 1, Name: "201人大群", MemberIDs: idRange(2, 201),
	})
	gFine(t, err, "create 201-member group")
	gAssert(t, resp.Group.MemberCount == 201, "member count=%d", resp.Group.MemberCount)
	assertBatchSizes(t, h.users.batchSizes, []int{200, 1})
	listed, err := h.svc.ListMembers(t.Context(), &groupb.ListMembersReq{ViewerID: 1, GroupID: resp.Group.GroupID, Page: 1, PageSize: 201})
	gFine(t, err, "list 201 members")
	gAssert(t, len(listed.Items) == 201, "listed=%d", len(listed.Items))
}

func TestInviteAndList500MemberGroup(t *testing.T) {
	h := newLargeHarness(t, 500)
	created, err := h.svc.CreateGroup(t.Context(), &groupb.CreateGroupReq{OwnerID: 1, Name: "500人大群"})
	gFine(t, err, "create group")
	h.users.batchSizes = nil
	invited, err := h.svc.InviteMembers(t.Context(), &groupb.InviteMembersReq{
		OperatorID: 1, GroupID: created.Group.GroupID, UserIDs: idRange(2, 500),
	})
	gFine(t, err, "invite 499 members")
	gAssert(t, invited.Added == 499, "added=%d", invited.Added)
	assertBatchSizes(t, h.users.batchSizes, []int{200, 200, 99})
	h.users.batchSizes = nil
	listed, err := h.svc.ListMembers(t.Context(), &groupb.ListMembersReq{
		ViewerID: 1, GroupID: created.Group.GroupID, Page: 1, PageSize: 500,
	})
	gFine(t, err, "list 500 members")
	gAssert(t, len(listed.Items) == 500 && !listed.HasMore, "listed=%d hasMore=%v", len(listed.Items), listed.HasMore)
	assertBatchSizes(t, h.users.batchSizes, []int{200, 200, 100})
}

func TestLargeGroupJoinAppliedCarriesManagersOnly(t *testing.T) {
	h := newLargeHarness(t, 202)
	created, err := h.svc.CreateGroup(t.Context(), &groupb.CreateGroupReq{
		OwnerID: 1, Name: "大群申请", MemberIDs: idRange(2, 201),
	})
	gFine(t, err, "create large group")
	groupID := uint64(created.Group.GroupID)
	h.store.members[mkey(groupID, 2)].Role = model.RoleAdmin
	_, err = h.svc.ApplyJoin(t.Context(), &groupb.ApplyJoinReq{UserID: 202, GroupID: int64(groupID), Message: "申请附言"})
	gFine(t, err, "apply to large group")
	ev := h.store.events[len(h.store.events)-1]
	gAssert(t, ev.EventType == logic.EventJoinApplied, "eventType=%s", ev.EventType)
	payload, ok := ev.Payload.(map[string]any)
	gAssert(t, ok, "payload type=%T", ev.Payload)
	managers, ok := payload["managerIds"].([]int64)
	gAssert(t, ok && len(managers) == 2 && managers[0] == 1 && managers[1] == 2, "managerIds=%v", payload["managerIds"])
	_, leaked := payload["memberIds"]
	gAssert(t, !leaked, "large group event must omit memberIds")
}
