package conversation_test

import (
	"testing"

	"fim/app/conversation/rpc/logic"
	"fim/app/conversation/rpc/model"
	convpb "fim/app/conversation/rpc/pb"
)

func TestGroupDeleteCallsLeaverOutsideTransaction(t *testing.T) {
	leaver := &fakeLeaver{}
	svc, st, _, _ := newService(t, func(o *logic.Options) { o.Leaver = leaver })
	seedGroup(st, 20, 1, 2)
	leaver.onLeave = func() {
		if st.inTx.Load() {
			t.Error("LeaveGroup must not run inside a database transaction")
		}
	}
	if _, err := svc.DeleteConversation(ctx, &convpb.DeleteConversationReq{UserID: 1, ConversationID: 20}); err != nil {
		t.Fatalf("DeleteConversation: %v", err)
	}
	if leaver.calls != 1 {
		t.Fatalf("leaver calls=%d want 1", leaver.calls)
	}
	if got := st.members[memberKey2(20, 1)].Status; got != model.MemberLeft {
		t.Fatalf("local member status=%d want left", got)
	}
}
