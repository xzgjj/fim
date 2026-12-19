package group_test

import (
	"testing"

	"fim/app/group/rpc/model"
	groupb "fim/app/group/rpc/pb"
)

func TestInviteDuplicateInsertIsIdempotent(t *testing.T) {
	h := newHarness(t)
	gid := h.createGroup(t, 1, []int64{2, 3}, "dup-race")
	h.store.skipLock[mkey(uint64(gid), 3)] = true
	resp, err := h.svc.InviteMembers(t.Context(), &groupb.InviteMembersReq{
		OperatorID: 1, GroupID: gid, UserIDs: []int64{3},
	})
	if err != nil {
		t.Fatalf("InviteMembers active duplicate: %v", err)
	}
	if resp.Added != 0 {
		t.Fatalf("active duplicate added=%d want 0", resp.Added)
	}
	if got := h.store.groups[uint64(gid)].MemberCount; got != 3 {
		t.Fatalf("member_count after active duplicate=%d want 3", got)
	}
	h.store.members[mkey(uint64(gid), 4)] = &model.GroupMember{
		ID: 9001, GroupID: uint64(gid), UserID: 4, Role: model.RoleUser,
		Status: model.MemberLeft, JoinedAt: h.now, UpdatedAt: h.now,
	}
	h.store.skipLock[mkey(uint64(gid), 4)] = true
	resp, err = h.svc.InviteMembers(t.Context(), &groupb.InviteMembersReq{
		OperatorID: 1, GroupID: gid, UserIDs: []int64{4},
	})
	if err != nil {
		t.Fatalf("InviteMembers left duplicate: %v", err)
	}
	if resp.Added != 1 {
		t.Fatalf("reactivated duplicate added=%d want 1", resp.Added)
	}
	if got := h.store.groups[uint64(gid)].MemberCount; got != 4 {
		t.Fatalf("member_count after reactivation=%d want 4", got)
	}
}
