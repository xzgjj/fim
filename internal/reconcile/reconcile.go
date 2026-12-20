// Package reconcile audits cross-table and cross-service database invariants.
// It reports every finding and only repairs checks explicitly marked fixable.
package reconcile

import (
	"context"
	"fmt"
)

// Conversations exposes conversation-domain checks. Implementations may be nil
// when the conversation database is not provided to the CLI.
type Conversations interface {
	OrphanMembers(ctx context.Context) (int64, error)
	DeleteOrphanMembers(ctx context.Context) (int64, error)
	OrphanMessages(ctx context.Context) (int64, error)
	DeleteOrphanMessages(ctx context.Context) (int64, error)
	TailMismatches(ctx context.Context) (int64, error)
	SyncMemberTails(ctx context.Context) (int64, error)
	FileRefIDs(ctx context.Context) ([]uint64, error)
}

// Groups exposes group-domain member count checks.
type Groups interface {
	MemberCountMismatches(ctx context.Context) (int64, error)
	FixMemberCounts(ctx context.Context) (int64, error)
}

// Users exposes friend graph symmetry checks.
type Users interface {
	AsymmetricFriendPairs(ctx context.Context) (int64, error)
}

// Files resolves file states for referenced file ids.
type Files interface {
	CountStatus(ctx context.Context, ids []uint64) (existing, deleted int64, err error)
}

// Finding is one audit result. Fixed is non-zero only when fix mode repaired
// rows; Remaining is the unresolved count after any repair.
type Finding struct {
	Check     string `json:"check"`
	Count     int64  `json:"count"`
	Fixed     int64  `json:"fixed"`
	Remaining int64  `json:"remaining"`
	Fixable   bool   `json:"fixable"`
	Detail    string `json:"detail"`
}

// Report is the outcome of one audit run.
type Report struct {
	Findings  []Finding `json:"findings"`
	Remaining int64     `json:"remaining"`
}

// Service coordinates the optional domain checks.
type Service struct {
	Conversations Conversations
	Groups        Groups
	Users         Users
	Files         Files
}

// Audit runs every configured check. When fix is true, fixable findings are
// repaired and the repaired count is recorded.
func (s *Service) Audit(ctx context.Context, fix bool) (Report, error) {
	rep := Report{Findings: []Finding{}}
	if err := s.auditConversations(ctx, fix, &rep); err != nil {
		return rep, err
	}
	if err := s.auditGroups(ctx, fix, &rep); err != nil {
		return rep, err
	}
	if err := s.auditUsers(ctx, &rep); err != nil {
		return rep, err
	}
	for i := range rep.Findings {
		rep.Remaining += rep.Findings[i].Remaining
	}
	return rep, nil
}

func (s *Service) auditConversations(ctx context.Context, fix bool, rep *Report) error {
	if s.Conversations == nil {
		return nil
	}
	c := s.Conversations
	if err := addFinding(ctx, rep, findingSpec{
		check: "conversation.orphan_members", fixable: true, fix: fix,
		detail: "conversation_member rows without a conversation row",
		count:  c.OrphanMembers, repair: c.DeleteOrphanMembers,
	}); err != nil {
		return err
	}
	if err := addFinding(ctx, rep, findingSpec{
		check: "conversation.orphan_messages", fixable: true, fix: fix,
		detail: "message rows without a conversation row",
		count:  c.OrphanMessages, repair: c.DeleteOrphanMessages,
	}); err != nil {
		return err
	}
	if err := addFinding(ctx, rep, findingSpec{
		check: "conversation.tail_mismatch", fixable: true, fix: fix,
		detail: "conversation_member.last_message_at differs from conversation.last_message_at",
		count:  c.TailMismatches, repair: c.SyncMemberTails,
	}); err != nil {
		return err
	}
	if s.Files == nil {
		return nil
	}
	return s.auditFileRefs(ctx, rep)
}

// fileRefBatchSize matches the files store CountStatus IN-clause batch size so
// audit queries stay bounded regardless of message volume (AUX-007).
const fileRefBatchSize = 500

func (s *Service) auditFileRefs(ctx context.Context, rep *Report) error {
	ids, err := s.Conversations.FileRefIDs(ctx)
	if err != nil {
		return fmt.Errorf("file_refs: %w", err)
	}
	if len(ids) == 0 {
		return nil
	}
	var existing, deleted int64
	for start := 0; start < len(ids); start += fileRefBatchSize {
		end := start + fileRefBatchSize
		if end > len(ids) {
			end = len(ids)
		}
		ex, del, err := s.Files.CountStatus(ctx, ids[start:end])
		if err != nil {
			return fmt.Errorf("file_refs: %w", err)
		}
		existing += ex
		deleted += del
	}
	if existing < 0 {
		existing = 0
	}
	if deleted < 0 {
		deleted = 0
	}
	missing := int64(len(ids)) - existing - deleted
	if missing < 0 {
		missing = 0
	}
	rep.Findings = append(rep.Findings,
		Finding{Check: "file_refs.deleted_referenced", Count: deleted, Remaining: deleted, Detail: "active messages still reference soft-deleted files"},
		Finding{Check: "file_refs.missing", Count: missing, Remaining: missing, Detail: "messages reference file ids absent from fim_file"},
	)
	return nil
}

func (s *Service) auditGroups(ctx context.Context, fix bool, rep *Report) error {
	if s.Groups == nil {
		return nil
	}
	return addFinding(ctx, rep, findingSpec{
		check: "group.member_count_mismatch", fixable: true, fix: fix,
		detail: "group_info.member_count differs from active group_member count",
		count:  s.Groups.MemberCountMismatches, repair: s.Groups.FixMemberCounts,
	})
}

func (s *Service) auditUsers(ctx context.Context, rep *Report) error {
	if s.Users == nil {
		return nil
	}
	n, err := s.Users.AsymmetricFriendPairs(ctx)
	if err != nil {
		return fmt.Errorf("user.friend_asymmetry: %w", err)
	}
	rep.Findings = append(rep.Findings, Finding{
		Check: "user.friend_asymmetry", Count: n, Remaining: n,
		Detail: "user_friend rows missing their reverse pair",
	})
	return nil
}

type findingSpec struct {
	check   string
	detail  string
	fixable bool
	fix     bool
	count   func(context.Context) (int64, error)
	repair  func(context.Context) (int64, error)
}

func addFinding(ctx context.Context, rep *Report, spec findingSpec) error {
	n, err := spec.count(ctx)
	if err != nil {
		return fmt.Errorf("%s: %w", spec.check, err)
	}
	f := Finding{Check: spec.check, Count: n, Remaining: n, Fixable: spec.fixable, Detail: spec.detail}
	if spec.fix && spec.fixable && n > 0 {
		fixed, err := spec.repair(ctx)
		if err != nil {
			return fmt.Errorf("%s repair: %w", spec.check, err)
		}
		f.Fixed = fixed
		f.Remaining = n - fixed
		if f.Remaining < 0 {
			f.Remaining = 0
		}
	}
	rep.Findings = append(rep.Findings, f)
	return nil
}
