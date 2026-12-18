package group_test

import (
	"testing"

	"fim/app/group/rpc/model"
	groupb "fim/app/group/rpc/pb"
	"fim/pkg/errno"
)

// Regression for review P2-8: banned/disbanded groups reject LeaveGroup and
// keep member_count unchanged for both owner and normal members.
func TestLeaveGroupRejectedWhenGroupNotActive(t *testing.T) {
	h := newHarness(t)
	gid := h.createGroup(t, 1, []int64{2}, "封禁群")
	if err := h.store.SetGroupStatus(t.Context(), uint64(gid), model.GroupBanned, "违规", h.now); err != nil {
		t.Fatalf("SetGroupStatus: %v", err)
	}
	g, _ := h.store.GetGroup(t.Context(), uint64(gid))
	countBefore := g.MemberCount
	_, err := h.svc.LeaveGroup(t.Context(), &groupb.LeaveGroupReq{UserID: 1, GroupID: gid})
	gWantCode(t, err, errno.GroupDisbanded, "owner leave banned group")
	_, err = h.svc.LeaveGroup(t.Context(), &groupb.LeaveGroupReq{UserID: 2, GroupID: gid})
	gWantCode(t, err, errno.GroupDisbanded, "member leave banned group")
	g2, _ := h.store.GetGroup(t.Context(), uint64(gid))
	gAssert(t, g2.MemberCount == countBefore, "member count changed: %d -> %d", countBefore, g2.MemberCount)
}

// Disbanded groups also reject leave (owner included) after the fix.
func TestLeaveGroupRejectedAfterDisband(t *testing.T) {
	h := newHarness(t)
	gid := h.createGroup(t, 1, []int64{2}, "解散群")
	if _, err := h.svc.DisbandGroup(t.Context(), &groupb.DisbandGroupReq{OperatorID: 1, GroupID: gid}); err != nil {
		t.Fatalf("DisbandGroup: %v", err)
	}
	_, err := h.svc.LeaveGroup(t.Context(), &groupb.LeaveGroupReq{UserID: 1, GroupID: gid})
	gWantCode(t, err, errno.GroupDisbanded, "owner leave disbanded group")
}
