package reconcile_test

import (
	"context"
	"errors"
	"testing"

	"fim/internal/reconcile"
)

type fakeConversations struct {
	orphans, mismatches int64
	orphanMsgs          int64
	orphanErr, tailErr  error
	msgErr              error
	deleteErr, syncErr  error
	msgDeleteErr        error
	refsErr             error
	deleted, synced     int64
	msgsDeleted         int64
	refIDs              []uint64
}

func (f *fakeConversations) OrphanMembers(context.Context) (int64, error) {
	return f.orphans, f.orphanErr
}
func (f *fakeConversations) DeleteOrphanMembers(context.Context) (int64, error) {
	f.deleted++
	return f.orphans, f.deleteErr
}
func (f *fakeConversations) OrphanMessages(context.Context) (int64, error) {
	return f.orphanMsgs, f.msgErr
}
func (f *fakeConversations) DeleteOrphanMessages(context.Context) (int64, error) {
	f.msgsDeleted++
	return f.orphanMsgs, f.msgDeleteErr
}
func (f *fakeConversations) TailMismatches(context.Context) (int64, error) {
	return f.mismatches, f.tailErr
}
func (f *fakeConversations) SyncMemberTails(context.Context) (int64, error) {
	f.synced++
	return f.mismatches, f.syncErr
}
func (f *fakeConversations) FileRefIDs(context.Context) ([]uint64, error) {
	return f.refIDs, f.refsErr
}

type fakeGroups struct {
	mismatches  int64
	err, fixErr error
	fixCalls    int
	fixedValue  int64
}

func (f *fakeGroups) MemberCountMismatches(context.Context) (int64, error) {
	return f.mismatches, f.err
}
func (f *fakeGroups) FixMemberCounts(context.Context) (int64, error) {
	f.fixCalls++
	if f.fixErr != nil {
		return 0, f.fixErr
	}
	return f.fixedValue, nil
}

type fakeUsers struct {
	asym int64
	err  error
}

func (f *fakeUsers) AsymmetricFriendPairs(context.Context) (int64, error) {
	return f.asym, f.err
}

type fakeFiles struct {
	existing, deleted int64
	err               error
}

func (f *fakeFiles) CountStatus(context.Context, []uint64) (int64, int64, error) {
	return f.existing, f.deleted, f.err
}

func TestAuditReportAndFix(t *testing.T) {
	conv := &fakeConversations{orphans: 3, orphanMsgs: 1, mismatches: 2, refIDs: []uint64{1, 2, 3, 4}}
	group := &fakeGroups{mismatches: 1, fixedValue: 1}
	svc := &reconcile.Service{Conversations: conv, Groups: group, Users: &fakeUsers{asym: 5}, Files: &fakeFiles{existing: 2, deleted: 1}}
	rep, err := svc.Audit(context.Background(), false)
	if err != nil {
		t.Fatalf("Audit: %v", err)
	}
	if rep.Remaining != 14 {
		t.Fatalf("remaining=%d want 14", rep.Remaining)
	}
	if conv.deleted != 0 || conv.msgsDeleted != 0 || group.fixCalls != 0 {
		t.Fatal("audit without fix must not mutate")
	}
	rep, err = svc.Audit(context.Background(), true)
	if err != nil {
		t.Fatalf("Audit fix: %v", err)
	}
	if conv.deleted != 1 || conv.msgsDeleted != 1 || conv.synced != 1 || group.fixCalls != 1 {
		t.Fatalf("fix calls deleted=%d msgs=%d synced=%d group=%d", conv.deleted, conv.msgsDeleted, conv.synced, group.fixCalls)
	}
	if rep.Remaining != 7 {
		t.Fatalf("remaining after fix=%d want 7", rep.Remaining)
	}
	assertFixedFindings(t, rep)
}

func assertFixedFindings(t *testing.T, rep reconcile.Report) {
	t.Helper()
	got := make(map[string]reconcile.Finding, len(rep.Findings))
	for _, f := range rep.Findings {
		got[f.Check] = f
	}
	if f := got["conversation.orphan_members"]; f.Fixed != 3 || f.Remaining != 0 {
		t.Fatalf("orphan finding=%+v", f)
	}
	if f := got["conversation.orphan_messages"]; f.Fixed != 1 || f.Remaining != 0 {
		t.Fatalf("orphan message finding=%+v", f)
	}
	if f := got["conversation.tail_mismatch"]; f.Fixed != 2 || f.Remaining != 0 {
		t.Fatalf("tail finding=%+v", f)
	}
	if f := got["group.member_count_mismatch"]; f.Fixed != 1 || !f.Fixable || f.Remaining != 0 {
		t.Fatalf("group finding=%+v", f)
	}
}

func TestAuditClampsAndEmptyServices(t *testing.T) {
	rep, err := (&reconcile.Service{}).Audit(context.Background(), true)
	if err != nil || len(rep.Findings) != 0 || rep.Remaining != 0 {
		t.Fatalf("empty audit rep=%+v err=%v", rep, err)
	}
	group := &fakeGroups{mismatches: 1, fixedValue: 4}
	svc := &reconcile.Service{Groups: group}
	rep, err = svc.Audit(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if f := rep.Findings[0]; f.Fixed != 4 || f.Remaining != 0 {
		t.Fatalf("clamp finding=%+v", f)
	}
	conv := &fakeConversations{refIDs: []uint64{1, 2}, orphanErr: nil}
	svc = &reconcile.Service{Conversations: conv, Files: &fakeFiles{existing: 5, deleted: -1}}
	rep, err = svc.Audit(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range rep.Findings {
		if f.Remaining < 0 {
			t.Fatalf("negative remaining: %+v", f)
		}
	}
}

func TestAuditErrors(t *testing.T) {
	boom := errors.New("boom")
	cases := []struct {
		name string
		svc  *reconcile.Service
	}{
		{"orphan", &reconcile.Service{Conversations: &fakeConversations{orphanErr: boom}}},
		{"orphan-messages", &reconcile.Service{Conversations: &fakeConversations{msgErr: boom}}},
		{"tail", &reconcile.Service{Conversations: &fakeConversations{tailErr: boom}}},
		{"refs", &reconcile.Service{Conversations: &fakeConversations{refsErr: boom}, Files: &fakeFiles{}}},
		{"files", &reconcile.Service{Conversations: &fakeConversations{refIDs: []uint64{1}}, Files: &fakeFiles{err: boom}}},
		{"group", &reconcile.Service{Groups: &fakeGroups{err: boom}}},
		{"user", &reconcile.Service{Users: &fakeUsers{err: boom}}},
	}
	for _, tc := range cases {
		if _, err := tc.svc.Audit(context.Background(), false); err == nil {
			t.Fatalf("%s: expected error", tc.name)
		}
	}
	fixCases := []struct {
		name string
		svc  *reconcile.Service
	}{
		{"orphan-fix", &reconcile.Service{Conversations: &fakeConversations{orphans: 1, deleteErr: boom}}},
		{"orphan-messages-fix", &reconcile.Service{Conversations: &fakeConversations{orphanMsgs: 1, msgDeleteErr: boom}}},
		{"tail-fix", &reconcile.Service{Conversations: &fakeConversations{mismatches: 1, syncErr: boom}}},
		{"group-fix", &reconcile.Service{Groups: &fakeGroups{mismatches: 1, fixErr: boom}}},
	}
	for _, tc := range fixCases {
		if _, err := tc.svc.Audit(context.Background(), true); err == nil {
			t.Fatalf("%s: expected repair error", tc.name)
		}
	}
}
