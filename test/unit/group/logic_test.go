package group_test

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"fim/app/group/rpc/logic"
	"fim/app/group/rpc/model"
	groupb "fim/app/group/rpc/pb"
	"fim/pkg/adminauth"
	"fim/pkg/errno"
	"fim/pkg/outbox"
)

type memStore struct {
	groups   map[uint64]*model.GroupInfo
	members  map[string]*model.GroupMember
	joins    map[uint64]*model.GroupJoinRequest
	notices  map[uint64]*model.GroupNotice
	events   []outbox.Event
	failOp   string
	failErr  error
	skipLock map[string]bool
}

func newMemStore() *memStore {
	return &memStore{
		groups: map[uint64]*model.GroupInfo{}, members: map[string]*model.GroupMember{},
		joins: map[uint64]*model.GroupJoinRequest{}, notices: map[uint64]*model.GroupNotice{},
		skipLock: map[string]bool{},
	}
}

func mkey(g, u uint64) string { return strconv.FormatUint(g, 10) + ":" + strconv.FormatUint(u, 10) }

func (s *memStore) clone() *memStore {
	c := newMemStore()
	for k, v := range s.groups {
		cp := *v
		c.groups[k] = &cp
	}
	for k, v := range s.members {
		cp := *v
		if v.MuteUntil != nil {
			t := *v.MuteUntil
			cp.MuteUntil = &t
		}
		c.members[k] = &cp
	}
	for k, v := range s.joins {
		cp := *v
		c.joins[k] = &cp
	}
	for k, v := range s.notices {
		cp := *v
		c.notices[k] = &cp
	}
	c.events = append([]outbox.Event(nil), s.events...)
	c.failOp, c.failErr = s.failOp, s.failErr
	for k, v := range s.skipLock {
		c.skipLock[k] = v
	}
	return c
}

func (s *memStore) boom(op string) error {
	if s.failOp == op {
		return s.failErr
	}
	return nil
}

func (s *memStore) Transaction(_ context.Context, fn func(tx model.Store) error) error {
	if err := s.boom("tx"); err != nil {
		return err
	}
	next := s.clone()
	if err := fn(next); err != nil {
		return err
	}
	*s = *next
	return nil
}

func (s *memStore) EnqueueOutbox(_ context.Context, ev outbox.Event) error {
	if err := s.boom("emit"); err != nil {
		return err
	}
	s.events = append(s.events, ev)
	return nil
}

func (s *memStore) InsertGroup(_ context.Context, g *model.GroupInfo) error {
	if err := s.boom("insertGroup"); err != nil {
		return err
	}
	for _, o := range s.groups {
		if o.GroupNo == g.GroupNo {
			return model.ErrDuplicate
		}
	}
	cp := *g
	s.groups[g.ID] = &cp
	return nil
}

func (s *memStore) GetGroup(_ context.Context, id uint64) (*model.GroupInfo, error) {
	if err := s.boom("getGroup"); err != nil {
		return nil, err
	}
	g, ok := s.groups[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	cp := *g
	return &cp, nil
}

func (s *memStore) LockGroup(ctx context.Context, id uint64) (*model.GroupInfo, error) {
	return s.GetGroup(ctx, id)
}

func (s *memStore) UpdateGroup(_ context.Context, id uint64, fields map[string]any, now time.Time) error {
	if err := s.boom("updateGroup"); err != nil {
		return err
	}
	g, ok := s.groups[id]
	if !ok {
		return model.ErrNotFound
	}
	for k, v := range fields {
		switch k {
		case "name":
			g.Name = v.(string)
		case "avatar_file_id":
			switch v := v.(type) {
			case uint64:
				g.AvatarFileID = v
			case int64:
				g.AvatarFileID = uint64(v)
			}
		case "member_count":
			g.MemberCount = v.(int32)
		case "mute_all":
			g.MuteAll = v.(int8)
		}
	}
	g.UpdatedAt = now
	return nil
}

func (s *memStore) SetGroupStatus(_ context.Context, id uint64, status int8, reason string, now time.Time) error {
	g, ok := s.groups[id]
	if !ok {
		return model.ErrNotFound
	}
	g.Status, g.BanReason, g.UpdatedAt = status, reason, now
	return nil
}

func (s *memStore) SearchGroups(_ context.Context, keyword string, limit int) ([]model.GroupInfo, error) {
	if err := s.boom("search"); err != nil {
		return nil, err
	}
	var out []model.GroupInfo
	for _, g := range s.groups {
		if g.Status == model.GroupActive && (g.GroupNo == keyword || strings.Contains(g.Name, keyword)) {
			out = append(out, *g)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		ei, ej := out[i].GroupNo == keyword, out[j].GroupNo == keyword
		if ei != ej {
			return ei
		}
		return out[i].ID > out[j].ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *memStore) ListMyCreated(_ context.Context, uid uint64, offset, limit int) ([]model.GroupInfo, error) {
	var out []model.GroupInfo
	for _, g := range s.groups {
		if g.OwnerID == uid {
			out = append(out, *g)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return pageGroups(out, offset, limit), nil
}

func (s *memStore) ListMyJoined(_ context.Context, uid uint64, offset, limit int) ([]model.GroupInfo, error) {
	var out []model.GroupInfo
	for k, m := range s.members {
		if m.UserID != uid || m.Status != model.MemberActive {
			continue
		}
		if g, ok := s.groups[m.GroupID]; ok && g.OwnerID != uid && g.Status != model.GroupDisbanded {
			_ = k
			out = append(out, *g)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return pageGroups(out, offset, limit), nil
}

func pageGroups(rows []model.GroupInfo, offset, limit int) []model.GroupInfo {
	if offset >= len(rows) {
		return nil
	}
	end := offset + limit
	if end > len(rows) {
		end = len(rows)
	}
	return rows[offset:end]
}

func (s *memStore) ListAdminGroups(_ context.Context, keyword string, status *int8, offset, limit int) ([]model.GroupInfo, int64, error) {
	var all []model.GroupInfo
	for _, g := range s.groups {
		if keyword != "" && !strings.Contains(g.Name, keyword) && !strings.Contains(g.GroupNo, keyword) {
			continue
		}
		if status != nil && g.Status != *status {
			continue
		}
		all = append(all, *g)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].ID > all[j].ID })
	return pageGroups(all, offset, limit), int64(len(all)), nil
}

func (s *memStore) InsertMember(_ context.Context, m *model.GroupMember) error {
	if err := s.boom("insertMember"); err != nil {
		return err
	}
	key := mkey(m.GroupID, m.UserID)
	if _, ok := s.members[key]; ok {
		return model.ErrDuplicate
	}
	cp := *m
	s.members[key] = &cp
	return nil
}

func (s *memStore) GetMember(_ context.Context, gid, uid uint64) (*model.GroupMember, error) {
	m, ok := s.members[mkey(gid, uid)]
	if !ok {
		return nil, model.ErrNotFound
	}
	cp := *m
	return &cp, nil
}

func (s *memStore) MembersForViewer(_ context.Context, uid uint64, gids []uint64) (map[uint64]*model.GroupMember, error) {
	out := make(map[uint64]*model.GroupMember, len(gids))
	for _, gid := range gids {
		m, ok := s.members[mkey(gid, uid)]
		if !ok || m.Status != model.MemberActive {
			continue
		}
		cp := *m
		out[gid] = &cp
	}
	return out, nil
}

func (s *memStore) LockMembers(ctx context.Context, gid uint64, uids []uint64) (map[uint64]*model.GroupMember, error) {
	out := map[uint64]*model.GroupMember{}
	for _, uid := range uids {
		m, err := s.LockMember(ctx, gid, uid)
		if errors.Is(err, model.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[uid] = m
	}
	return out, nil
}

func (s *memStore) LockMember(ctx context.Context, gid, uid uint64) (*model.GroupMember, error) {
	key := mkey(gid, uid)
	if s.skipLock[key] {
		delete(s.skipLock, key)
		return nil, model.ErrNotFound
	}
	return s.GetMember(ctx, gid, uid)
}

func (s *memStore) UpdateMember(_ context.Context, gid, uid uint64, fields map[string]any) error {
	m, ok := s.members[mkey(gid, uid)]
	if !ok {
		return model.ErrNotFound
	}
	for k, v := range fields {
		switch k {
		case "status":
			m.Status = v.(int8)
		case "role":
			m.Role = v.(int8)
		case "mute_until":
			switch v := v.(type) {
			case nil:
				m.MuteUntil = nil
			case time.Time:
				t := v
				m.MuteUntil = &t
			case *time.Time:
				m.MuteUntil = v
			}
		case "joined_at":
			m.JoinedAt = v.(time.Time)
		case "updated_at":
			m.UpdatedAt = v.(time.Time)
		}
	}
	return nil
}

func (s *memStore) ListActiveMembers(_ context.Context, gid uint64) ([]model.GroupMember, error) {
	var out []model.GroupMember
	for _, m := range s.members {
		if m.GroupID == gid && m.Status == model.MemberActive {
			out = append(out, *m)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Role != out[j].Role {
			return out[i].Role < out[j].Role
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (s *memStore) GetGroupsByIDs(_ context.Context, ids []uint64) ([]model.GroupInfo, error) {
	var out []model.GroupInfo
	for _, id := range ids {
		if g, ok := s.groups[id]; ok {
			out = append(out, *g)
		}
	}
	return out, nil
}

func (s *memStore) ListActiveMembersPage(_ context.Context, gid uint64, offset, limit int) ([]model.GroupMember, error) {
	rows, err := s.ListActiveMembers(context.Background(), gid)
	if err != nil {
		return nil, err
	}
	if offset >= len(rows) {
		return nil, nil
	}
	end := offset + limit
	if end > len(rows) {
		end = len(rows)
	}
	return rows[offset:end], nil
}

func (s *memStore) ListManagerIDs(_ context.Context, gid uint64) ([]int64, error) {
	rows, err := s.ListActiveMembers(context.Background(), gid)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for i := range rows {
		if rows[i].Role == model.RoleOwner || rows[i].Role == model.RoleAdmin {
			ids = append(ids, int64(rows[i].UserID))
		}
	}
	return ids, nil
}

func (s *memStore) ListMemberIDs(_ context.Context, gid uint64) ([]int64, error) {
	var ids []int64
	for _, m := range s.members {
		if m.GroupID == gid && m.Status == model.MemberActive {
			ids = append(ids, int64(m.UserID))
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids, nil
}

func (s *memStore) PendingJoinRequest(_ context.Context, gid, uid uint64) (*model.GroupJoinRequest, error) {
	for _, r := range s.joins {
		if r.GroupID == gid && r.UserID == uid && r.Status == model.JoinPending {
			cp := *r
			return &cp, nil
		}
	}
	return nil, nil
}

func (s *memStore) CreateJoinRequest(_ context.Context, r *model.GroupJoinRequest) error {
	if err := s.boom("createJoin"); err != nil {
		return err
	}
	for _, o := range s.joins {
		if o.ActiveKey != nil && r.ActiveKey != nil && *o.ActiveKey == *r.ActiveKey {
			return model.ErrDuplicate
		}
	}
	cp := *r
	s.joins[r.ID] = &cp
	return nil
}

func (s *memStore) LockJoinRequest(_ context.Context, id uint64) (*model.GroupJoinRequest, error) {
	r, ok := s.joins[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	cp := *r
	return &cp, nil
}

func (s *memStore) UpdateJoinRequest(_ context.Context, id uint64, status int8, handledBy uint64, now time.Time) error {
	r, ok := s.joins[id]
	if !ok {
		return model.ErrNotFound
	}
	r.Status, r.HandledBy, r.HandledAt, r.ActiveKey = status, handledBy, &now, nil
	return nil
}

func (s *memStore) ListJoinRequestsReceived(_ context.Context, managerID uint64, status *int8, offset, limit int) ([]model.JoinRequestRow, error) {
	var out []model.JoinRequestRow
	for _, r := range s.joins {
		m, ok := s.members[mkey(r.GroupID, managerID)]
		if !ok || m.Status != model.MemberActive || (m.Role != model.RoleOwner && m.Role != model.RoleAdmin) {
			continue
		}
		if status != nil && r.Status != *status {
			continue
		}
		g := s.groups[r.GroupID]
		out = append(out, model.JoinRequestRow{GroupJoinRequest: *r, GroupName: g.Name})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	if offset >= len(out) {
		return nil, nil
	}
	end := offset + limit
	if end > len(out) {
		end = len(out)
	}
	return out[offset:end], nil
}

func (s *memStore) ListJoinRequestsSent(_ context.Context, userID uint64, status *int8, offset, limit int) ([]model.JoinRequestRow, error) {
	var out []model.JoinRequestRow
	for _, r := range s.joins {
		if r.UserID != userID || (status != nil && r.Status != *status) {
			continue
		}
		out = append(out, model.JoinRequestRow{GroupJoinRequest: *r, GroupName: s.groups[r.GroupID].Name})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	if offset >= len(out) {
		return nil, nil
	}
	end := offset + limit
	if end > len(out) {
		end = len(out)
	}
	return out[offset:end], nil
}

func (s *memStore) InsertNotice(_ context.Context, n *model.GroupNotice) error {
	cp := *n
	s.notices[n.ID] = &cp
	return nil
}

func (s *memStore) CountNotices(_ context.Context, gid uint64) (int64, error) {
	var count int64
	for _, n := range s.notices {
		if n.GroupID == gid {
			count++
		}
	}
	return count, nil
}

func (s *memStore) GetNotice(_ context.Context, gid, noticeID uint64) (*model.GroupNotice, error) {
	n, ok := s.notices[noticeID]
	if !ok || n.GroupID != gid {
		return nil, model.ErrNotFound
	}
	cp := *n
	return &cp, nil
}

func (s *memStore) UpdateNotice(_ context.Context, gid, noticeID uint64, content string) error {
	n, ok := s.notices[noticeID]
	if !ok || n.GroupID != gid {
		return model.ErrNotFound
	}
	n.Content = content
	return nil
}

func (s *memStore) DeleteNotice(_ context.Context, gid, noticeID uint64) error {
	n, ok := s.notices[noticeID]
	if !ok || n.GroupID != gid {
		return model.ErrNotFound
	}
	delete(s.notices, noticeID)
	return nil
}

func (s *memStore) ListNotices(_ context.Context, gid uint64, offset, limit int) ([]model.GroupNotice, error) {
	var out []model.GroupNotice
	for _, n := range s.notices {
		if n.GroupID == gid {
			out = append(out, *n)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	if offset >= len(out) {
		return nil, nil
	}
	end := offset + limit
	if end > len(out) {
		end = len(out)
	}
	return out[offset:end], nil
}

type fakeUsers struct {
	users      map[int64]logic.UserInfo
	blocked    map[[2]int64]bool
	err        error
	batchSizes []int
}

func (f *fakeUsers) GetUsers(_ context.Context, ids []int64) ([]logic.UserInfo, error) {
	if f.err != nil {
		return nil, f.err
	}
	if len(ids) > 200 {
		return nil, errno.New(errno.InvalidParam, "单次批量查询用户数量超过上限")
	}
	f.batchSizes = append(f.batchSizes, len(ids))
	var out []logic.UserInfo
	for _, id := range ids {
		if u, ok := f.users[id]; ok {
			out = append(out, u)
		}
	}
	return out, nil
}

func (f *fakeUsers) IsBlockedBatch(_ context.Context, a int64, others []int64) (map[int64]bool, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := map[int64]bool{}
	for _, b := range others {
		if f.blocked[[2]int64{a, b}] || f.blocked[[2]int64{b, a}] {
			out[b] = true
		}
	}
	return out, nil
}

func (f *fakeUsers) IsBlocked(_ context.Context, a, b int64) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	return f.blocked[[2]int64{a, b}], nil
}

type fakeConv struct {
	nextID      int64
	created     []int64
	disbanded   []int64
	createErr   error
	disbandErr  error
	disbandCall int
}

func (f *fakeConv) CreateGroupConversation(_ context.Context, groupID int64, _ []int64) (int64, error) {
	if f.createErr != nil {
		return 0, f.createErr
	}
	f.created = append(f.created, groupID)
	f.nextID++
	return f.nextID, nil
}

func (f *fakeConv) DisbandGroupConversation(_ context.Context, groupID int64) error {
	f.disbandCall++
	f.disbanded = append(f.disbanded, groupID)
	return f.disbandErr
}

type harness struct {
	svc   *logic.Service
	store *memStore
	users *fakeUsers
	conv  *fakeConv
	now   time.Time
	seq   int64
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	st := newMemStore()
	users := &fakeUsers{users: map[int64]logic.UserInfo{}, blocked: map[[2]int64]bool{}}
	for i := int64(1); i <= 8; i++ {
		users.users[i] = logic.UserInfo{
			UserID: i, Account: fmt.Sprintf("user%d", i), Nickname: fmt.Sprintf("用户%d", i),
		}
	}
	conv := &fakeConv{nextID: 700}
	h := &harness{store: st, users: users, conv: conv, now: time.Unix(1700000000, 0)}
	h.seq = 100
	svc, err := logic.New(logic.Options{
		Store: st, Users: users, Conv: conv, AdminToken: "test-admin-token",
		IDs: func() int64 { h.seq++; return h.seq },
		Now: func() time.Time { return h.now },
		Limits: logic.Limits{
			MaxMember: 5, MuteMaxMinutes: 60, BroadcastThreshold: 3,
			NoticeMaxLen: 50, NameMaxLen: 20, ApplyMessageMax: 30, SearchMax: 10, PageMax: 10,
		},
	})
	if err != nil {
		t.Fatalf("logic.New: %v", err)
	}
	h.svc = svc
	return h
}

func code(err error) int { return int(errno.FromError(err).Code) }

func (h *harness) createGroup(t *testing.T, owner int64, members []int64, name string) int64 {
	t.Helper()
	resp, err := h.svc.CreateGroup(t.Context(), &groupb.CreateGroupReq{
		OwnerID: owner, Name: name, MemberIDs: members,
	})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	return resp.Group.GroupID
}

func (h *harness) lastEvent() outbox.Event {
	return h.store.events[len(h.store.events)-1]
}

func TestNewAndCreateGroup(t *testing.T) {
	if _, err := logic.New(logic.Options{}); err == nil {
		t.Fatal("nil store must fail")
	}
	base := logic.Options{Store: newMemStore(), IDs: func() int64 { return 1 }}
	if _, err := logic.New(base); err == nil {
		t.Fatal("zero limits must fail")
	}
	h := newHarness(t)
	gid := h.createGroup(t, 1, []int64{2, 3, 2, 1}, "")
	if gid <= 0 {
		t.Fatalf("bad gid=%d", gid)
	}
	g, _ := h.store.GetGroup(t.Context(), uint64(gid))
	if g.Name != "用户1等3人" || g.MemberCount != 3 || g.ConversationID == 0 {
		t.Fatalf("group=%+v", g)
	}
	ids, _ := h.store.ListMemberIDs(t.Context(), uint64(gid))
	if len(ids) != 3 || ids[0] != 1 {
		t.Fatalf("member ids=%v", ids)
	}
	if len(h.store.events) != 2 || h.store.events[0].EventType != logic.EventGroupCreated ||
		h.store.events[1].EventType != logic.EventMemberJoined {
		t.Fatalf("events=%+v", h.store.events)
	}
	if ev := h.store.events[0]; ev.Topic != logic.TopicGroupEvent || ev.MsgKey != strconv.FormatInt(gid, 10) {
		t.Fatalf("event envelope=%+v", ev)
	}
}

func TestCreateGroupValidationAndCompensation(t *testing.T) {
	h := newHarness(t)
	cases := []struct {
		req  *groupb.CreateGroupReq
		want int
	}{
		{nil, int(errno.InvalidParam)},
		{&groupb.CreateGroupReq{OwnerID: 0, MemberIDs: []int64{2}}, int(errno.InvalidParam)},
		{&groupb.CreateGroupReq{OwnerID: 1, MemberIDs: []int64{0}}, int(errno.InvalidParam)},
		{&groupb.CreateGroupReq{OwnerID: 1, MemberIDs: []int64{2, 3, 4, 5, 6}}, int(errno.GroupMemberFull)},
		{&groupb.CreateGroupReq{OwnerID: 1, MemberIDs: []int64{99}}, int(errno.UserNotFound)},
		{&groupb.CreateGroupReq{OwnerID: 1, Name: strings.Repeat("长", 21)}, int(errno.InvalidParam)},
		{&groupb.CreateGroupReq{OwnerID: 1, Avatar: -1}, int(errno.InvalidParam)},
	}
	for _, tc := range cases {
		if _, err := h.svc.CreateGroup(t.Context(), tc.req); code(err) != tc.want {
			t.Fatalf("req=%+v code=%d want %d", tc.req, code(err), tc.want)
		}
	}
	h.users.blocked[[2]int64{1, 2}] = true
	if _, err := h.svc.CreateGroup(t.Context(), &groupb.CreateGroupReq{OwnerID: 1, MemberIDs: []int64{2}}); code(err) != int(errno.BlockedRelation) {
		t.Fatalf("blocked code=%d", code(err))
	}
	delete(h.users.blocked, [2]int64{1, 2})
	h.conv.createErr = errors.New("conversation down")
	if _, err := h.svc.CreateGroup(t.Context(), &groupb.CreateGroupReq{OwnerID: 1, MemberIDs: []int64{2}}); code(err) != int(errno.InternalError) {
		t.Fatalf("conv failure code=%d", code(err))
	}
	h.conv.createErr = nil
	h.store.failOp, h.store.failErr = "insertMember", errors.New("db down")
	if _, err := h.svc.CreateGroup(t.Context(), &groupb.CreateGroupReq{OwnerID: 1, MemberIDs: []int64{2}}); code(err) != int(errno.InternalError) {
		t.Fatalf("store failure code=%d", code(err))
	}
	if h.conv.disbandCall != 1 || len(h.store.groups) != 0 {
		t.Fatalf("compensation calls=%d groups=%d", h.conv.disbandCall, len(h.store.groups))
	}
	h.store.failOp = ""
	h.conv.disbandErr = errors.New("also down")
	h.store.failOp, h.store.failErr = "insertMember", errors.New("db down")
	if _, err := h.svc.CreateGroup(t.Context(), &groupb.CreateGroupReq{OwnerID: 1, MemberIDs: []int64{2}}); code(err) != int(errno.InternalError) {
		t.Fatal("compensation failure should still surface original error")
	}
}

func gFine(t *testing.T, err error, msg string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", msg, err)
	}
}

func gWantCode(t *testing.T, err error, want errno.Code, msg string) {
	t.Helper()
	if code(err) != int(want) {
		t.Fatalf("%s: code=%d want=%d err=%v", msg, code(err), want, err)
	}
}

func gAssert(t *testing.T, ok bool, format string, args ...any) {
	t.Helper()
	if !ok {
		t.Fatalf(format, args...)
	}
}

func TestGroupProfileSearchAndMine(t *testing.T) {
	h := newHarness(t)
	gid := h.createGroup(t, 1, []int64{2}, "开发组")
	g, _ := h.store.GetGroup(t.Context(), uint64(gid))
	grpNum := g.GroupNo
	_, err := h.svc.GetGroup(t.Context(), &groupb.GetGroupReq{})
	gWantCode(t, err, errno.InvalidParam, "invalid get")
	_, err = h.svc.GetGroup(t.Context(), &groupb.GetGroupReq{GroupID: 999})
	gWantCode(t, err, errno.GroupNotFound, "missing get")
	det, err := h.svc.GetGroup(t.Context(), &groupb.GetGroupReq{ViewerID: 2, GroupID: gid})
	gFine(t, err, "detail")
	gAssert(t, det.Group.MyRole == int32(model.RoleUser), "detail=%+v", det)
	all, err := h.svc.GetGroups(t.Context(), &groupb.GetGroupsReq{GroupIDs: []int64{gid, 0, 999}})
	gFine(t, err, "GetGroups")
	gAssert(t, len(all.Groups) == 1, "GetGroups=%+v", all)
	_, err = h.svc.GetGroups(t.Context(), &groupb.GetGroupsReq{GroupIDs: make([]int64, 201)})
	gWantCode(t, err, errno.InvalidParam, "too many ids")
	res, err := h.svc.SearchGroups(t.Context(), &groupb.SearchGroupsReq{ViewerID: 2, Keyword: grpNum})
	gFine(t, err, "search by number")
	gAssert(t, len(res.Items) == 1, "search=%+v", res)
	gAssert(t, res.Items[0].GroupID == gid, "search=%+v", res)
	res, err = h.svc.SearchGroups(t.Context(), &groupb.SearchGroupsReq{Keyword: "开发", Limit: 50})
	gFine(t, err, "search name")
	gAssert(t, len(res.Items) == 1, "search name=%+v", res)
	_, err = h.svc.SearchGroups(t.Context(), &groupb.SearchGroupsReq{Keyword: " "})
	gWantCode(t, err, errno.InvalidParam, "empty keyword")
	mine, err := h.svc.ListMyGroups(t.Context(), &groupb.ListMyGroupsReq{UserID: 2, Type: "joined"})
	gFine(t, err, "mine joined")
	gAssert(t, len(mine.Items) == 1, "mine joined=%+v", mine)
	gAssert(t, mine.Items[0].MyRole == int32(model.RoleUser), "mine joined=%+v", mine)
	mine, err = h.svc.ListMyGroups(t.Context(), &groupb.ListMyGroupsReq{UserID: 1, Type: "created", Page: 1, PageSize: 1})
	gFine(t, err, "mine created")
	gAssert(t, len(mine.Items) == 1, "mine created=%+v", mine)
	gAssert(t, !mine.HasMore, "mine created=%+v", mine)
	_, err = h.svc.ListMyGroups(t.Context(), &groupb.ListMyGroupsReq{UserID: 1, Type: "bad"})
	gWantCode(t, err, errno.InvalidParam, "bad type")
	_ = h.store.SetGroupStatus(t.Context(), uint64(gid), model.GroupBanned, "bad", h.now)
	res, _ = h.svc.SearchGroups(t.Context(), &groupb.SearchGroupsReq{Keyword: "开发"})
	gAssert(t, len(res.Items) == 0, "banned group searchable: %+v", res.Items)
}

func TestUpdateGroupPermissions(t *testing.T) {
	h := newHarness(t)
	gid := h.createGroup(t, 1, []int64{2, 3}, "旧名")
	name := "新名"
	avatar := int64(9)
	if _, err := h.svc.UpdateGroup(t.Context(), &groupb.UpdateGroupReq{}); code(err) != int(errno.InvalidParam) {
		t.Fatal("empty update must fail")
	}
	empty := " "
	if _, err := h.svc.UpdateGroup(t.Context(), &groupb.UpdateGroupReq{OperatorID: 1, GroupID: gid, Name: &empty}); code(err) != int(errno.InvalidParam) {
		t.Fatal("blank name must fail")
	}
	neg := int64(-1)
	if _, err := h.svc.UpdateGroup(t.Context(), &groupb.UpdateGroupReq{OperatorID: 1, GroupID: gid, Avatar: &neg}); code(err) != int(errno.InvalidParam) {
		t.Fatal("negative avatar must fail")
	}
	if _, err := h.svc.UpdateGroup(t.Context(), &groupb.UpdateGroupReq{OperatorID: 2, GroupID: gid, Name: &name}); code(err) != int(errno.GroupPermissionDenied) {
		t.Fatal("member update must be denied")
	}
	resp, err := h.svc.UpdateGroup(t.Context(), &groupb.UpdateGroupReq{OperatorID: 1, GroupID: gid, Name: &name, Avatar: &avatar})
	if err != nil || resp.Group.Name != "新名" || resp.Group.AvatarFileID != 9 {
		t.Fatalf("update=%+v err=%v", resp, err)
	}
}

func TestInviteMembers(t *testing.T) {
	h := newHarness(t)
	gid := h.createGroup(t, 1, []int64{2}, "群")
	if _, err := h.svc.InviteMembers(t.Context(), &groupb.InviteMembersReq{}); code(err) != int(errno.InvalidParam) {
		t.Fatal("empty invite must fail")
	}
	resp, err := h.svc.InviteMembers(t.Context(), &groupb.InviteMembersReq{OperatorID: 2, GroupID: gid, UserIDs: []int64{2, 3, 4}})
	if err != nil || resp.Added != 2 {
		t.Fatalf("invite=%+v err=%v", resp, err)
	}
	// Idempotent: inviting existing active members adds nobody.
	resp, err = h.svc.InviteMembers(t.Context(), &groupb.InviteMembersReq{OperatorID: 1, GroupID: gid, UserIDs: []int64{2, 3}})
	if err != nil || resp.Added != 0 {
		t.Fatalf("idempotent invite=%+v err=%v", resp, err)
	}
	if _, err := h.svc.InviteMembers(t.Context(), &groupb.InviteMembersReq{OperatorID: 1, GroupID: gid, UserIDs: []int64{5, 6, 7}}); code(err) != int(errno.GroupMemberFull) {
		t.Fatal("invite over limit must fail")
	}
	if _, err := h.svc.InviteMembers(t.Context(), &groupb.InviteMembersReq{OperatorID: 1, GroupID: gid, UserIDs: []int64{99}}); code(err) != int(errno.UserNotFound) {
		t.Fatal("unknown user must fail")
	}
	if _, err := h.svc.InviteMembers(t.Context(), &groupb.InviteMembersReq{OperatorID: 1, GroupID: 999, UserIDs: []int64{5}}); code(err) != int(errno.GroupNotFound) {
		t.Fatal("unknown group must fail")
	}
	g, _ := h.store.GetGroup(t.Context(), uint64(gid))
	if g.MemberCount != 4 {
		t.Fatalf("member count=%d", g.MemberCount)
	}
	h.users.blocked[[2]int64{1, 5}] = true
	if _, err := h.svc.InviteMembers(t.Context(), &groupb.InviteMembersReq{OperatorID: 1, GroupID: gid, UserIDs: []int64{5}}); code(err) != int(errno.BlockedRelation) {
		t.Fatal("blocked invite must fail")
	}
}

func TestKickLeaveRoleAndDisband(t *testing.T) {
	h := newHarness(t)
	gid := h.createGroup(t, 1, []int64{2, 3, 4}, "群")
	_, err := h.svc.SetMemberRole(t.Context(), &groupb.SetMemberRoleReq{OperatorID: 1, GroupID: gid, TargetID: 2, Role: int32(model.RoleAdmin)})
	gFine(t, err, "promote 2")
	_, err = h.svc.SetMemberRole(t.Context(), &groupb.SetMemberRoleReq{OperatorID: 2, GroupID: gid, TargetID: 3, Role: int32(model.RoleAdmin)})
	gWantCode(t, err, errno.GroupPermissionDenied, "admin cannot promote")
	_, err = h.svc.SetMemberRole(t.Context(), &groupb.SetMemberRoleReq{OperatorID: 1, GroupID: gid, TargetID: 1, Role: int32(model.RoleUser)})
	gWantCode(t, err, errno.CannotOperateOwner, "owner cannot be demoted")
	_, err = h.svc.SetMemberRole(t.Context(), &groupb.SetMemberRoleReq{OperatorID: 1, GroupID: gid, TargetID: 3, Role: 9})
	gWantCode(t, err, errno.InvalidParam, "invalid role")
	before := len(h.store.events)
	_, err = h.svc.SetMemberRole(t.Context(), &groupb.SetMemberRoleReq{OperatorID: 1, GroupID: gid, TargetID: 2, Role: int32(model.RoleAdmin)})
	gFine(t, err, "idempotent promote")
	gAssert(t, len(h.store.events) == before, "idempotent promote events=%d before=%d", len(h.store.events), before)
	_, err = h.svc.KickMember(t.Context(), &groupb.KickMemberReq{OperatorID: 2, GroupID: gid, TargetID: 1})
	gWantCode(t, err, errno.CannotOperateOwner, "owner kick")
	_, err = h.svc.SetMemberRole(t.Context(), &groupb.SetMemberRoleReq{OperatorID: 1, GroupID: gid, TargetID: 4, Role: int32(model.RoleAdmin)})
	gFine(t, err, "promote 4")
	_, err = h.svc.KickMember(t.Context(), &groupb.KickMemberReq{OperatorID: 2, GroupID: gid, TargetID: 4})
	gWantCode(t, err, errno.GroupPermissionDenied, "admin kicking admin")
	_, _ = h.svc.SetMemberRole(t.Context(), &groupb.SetMemberRoleReq{OperatorID: 1, GroupID: gid, TargetID: 4, Role: int32(model.RoleUser)})
	_, err = h.svc.KickMember(t.Context(), &groupb.KickMemberReq{OperatorID: 4, GroupID: gid, TargetID: 3})
	gWantCode(t, err, errno.GroupPermissionDenied, "normal member kick")
	_, err = h.svc.KickMember(t.Context(), &groupb.KickMemberReq{OperatorID: 2, GroupID: gid, TargetID: 3})
	gFine(t, err, "admin kick")
	_, err = h.svc.KickMember(t.Context(), &groupb.KickMemberReq{OperatorID: 2, GroupID: gid, TargetID: 3})
	gFine(t, err, "idempotent kick")
	g, _ := h.store.GetGroup(t.Context(), uint64(gid))
	gAssert(t, g.MemberCount == 3, "count after kick=%d", g.MemberCount)
	_, err = h.svc.KickMember(t.Context(), &groupb.KickMemberReq{OperatorID: 2, GroupID: gid, TargetID: 99})
	gWantCode(t, err, errno.NotGroupMember, "kick non-member")
	_, err = h.svc.LeaveGroup(t.Context(), &groupb.LeaveGroupReq{UserID: 1, GroupID: gid})
	gWantCode(t, err, errno.OwnerCannotLeave, "owner leave")
	_, err = h.svc.LeaveGroup(t.Context(), &groupb.LeaveGroupReq{UserID: 2, GroupID: gid})
	gFine(t, err, "member leave")
	_, err = h.svc.LeaveGroup(t.Context(), &groupb.LeaveGroupReq{UserID: 2, GroupID: gid})
	gFine(t, err, "idempotent leave")
	_, err = h.svc.LeaveGroup(t.Context(), &groupb.LeaveGroupReq{UserID: 99, GroupID: gid})
	gWantCode(t, err, errno.NotGroupMember, "non-member leave")
	_, err = h.svc.DisbandGroup(t.Context(), &groupb.DisbandGroupReq{OperatorID: 4, GroupID: gid})
	gWantCode(t, err, errno.GroupPermissionDenied, "non-owner disband")
	_, err = h.svc.DisbandGroup(t.Context(), &groupb.DisbandGroupReq{OperatorID: 1, GroupID: gid})
	gFine(t, err, "disband")
	gAssert(t, h.lastEvent().EventType == logic.EventDisbanded, "last event=%+v", h.lastEvent())
	_, err = h.svc.DisbandGroup(t.Context(), &groupb.DisbandGroupReq{OperatorID: 1, GroupID: gid})
	gWantCode(t, err, errno.GroupDisbanded, "double disband")
}

func TestJoinRequestFlow(t *testing.T) {
	h := newHarness(t)
	gid := h.createGroup(t, 1, []int64{2}, "群")
	_, err := h.svc.ApplyJoin(t.Context(), &groupb.ApplyJoinReq{})
	gWantCode(t, err, errno.InvalidParam, "invalid apply")
	_, err = h.svc.ApplyJoin(t.Context(), &groupb.ApplyJoinReq{UserID: 3, GroupID: gid, Message: strings.Repeat("长", 31)})
	gWantCode(t, err, errno.InvalidParam, "long message")
	_, err = h.svc.ApplyJoin(t.Context(), &groupb.ApplyJoinReq{UserID: 2, GroupID: gid})
	gWantCode(t, err, errno.InvalidParam, "member apply")
	_, err = h.svc.ApplyJoin(t.Context(), &groupb.ApplyJoinReq{UserID: 3, GroupID: 999})
	gWantCode(t, err, errno.GroupNotFound, "missing group apply")
	first, err := h.svc.ApplyJoin(t.Context(), &groupb.ApplyJoinReq{UserID: 3, GroupID: gid, Message: "让我进"})
	gFine(t, err, "apply")
	dup, err := h.svc.ApplyJoin(t.Context(), &groupb.ApplyJoinReq{UserID: 3, GroupID: gid})
	gFine(t, err, "idempotent apply")
	gAssert(t, dup.RequestID == first.RequestID, "dup=%+v first=%+v", dup, first)
	received, err := h.svc.ListJoinRequests(t.Context(), &groupb.ListJoinRequestsReq{UserID: 1, Type: "received"})
	gFine(t, err, "received")
	gAssert(t, len(received.Items) == 1, "received=%+v", received)
	gAssert(t, received.Items[0].Nickname == "用户3", "received=%+v", received)
	sent, err := h.svc.ListJoinRequests(t.Context(), &groupb.ListJoinRequestsReq{UserID: 3, Type: "sent"})
	gFine(t, err, "sent")
	gAssert(t, len(sent.Items) == 1, "sent=%+v", sent)
	_, err = h.svc.ListJoinRequests(t.Context(), &groupb.ListJoinRequestsReq{UserID: 1, Type: "bad"})
	gWantCode(t, err, errno.InvalidParam, "bad type")
	badStatus := int32(9)
	_, err = h.svc.ListJoinRequests(t.Context(), &groupb.ListJoinRequestsReq{UserID: 1, Type: "received", Status: &badStatus})
	gWantCode(t, err, errno.InvalidParam, "bad status")
	_, err = h.svc.HandleJoinRequest(t.Context(), &groupb.HandleJoinRequestReq{OperatorID: 2, RequestID: first.RequestID, Action: "accept"})
	gWantCode(t, err, errno.GroupPermissionDenied, "member handle")
	_, err = h.svc.HandleJoinRequest(t.Context(), &groupb.HandleJoinRequestReq{OperatorID: 1, RequestID: first.RequestID, Action: "reject"})
	gFine(t, err, "reject")
	rejected := h.lastEvent()
	gAssert(t, rejected.EventType == logic.EventJoinRejected, "reject event=%s", rejected.EventType)
	rejPayload, _ := rejected.Payload.(map[string]any)
	gAssert(t, rejPayload["targetId"] == int64(3), "reject payload=%+v", rejPayload)
	_, err = h.svc.HandleJoinRequest(t.Context(), &groupb.HandleJoinRequestReq{OperatorID: 1, RequestID: first.RequestID, Action: "reject"})
	gWantCode(t, err, errno.JoinRequestNotFound, "double handle")
	again, err := h.svc.ApplyJoin(t.Context(), &groupb.ApplyJoinReq{UserID: 3, GroupID: gid})
	gFine(t, err, "re-apply")
	gAssert(t, again.RequestID != first.RequestID, "again=%+v first=%+v", again, first)
	resp, err := h.svc.HandleJoinRequest(t.Context(), &groupb.HandleJoinRequestReq{OperatorID: 1, RequestID: again.RequestID, Action: "accept"})
	gFine(t, err, "accept")
	gAssert(t, resp.Status == int32(model.JoinAccepted), "accept=%+v", resp)
	g, _ := h.store.GetGroup(t.Context(), uint64(gid))
	gAssert(t, g.MemberCount == 3, "count=%d", g.MemberCount)
	_, err = h.svc.HandleJoinRequest(t.Context(), &groupb.HandleJoinRequestReq{OperatorID: 1, RequestID: 999, Action: "accept"})
	gWantCode(t, err, errno.JoinRequestNotFound, "missing request")
}

func TestMuteAndCheckSendPermission(t *testing.T) {
	h := newHarness(t)
	gid := h.createGroup(t, 1, []int64{2, 3}, "群")
	_, err := h.svc.MuteMember(t.Context(), &groupb.MuteMemberReq{OperatorID: 1, GroupID: gid, TargetID: 2, Muted: true, Minutes: 61})
	gWantCode(t, err, errno.InvalidParam, "over mute max")
	_, err = h.svc.MuteMember(t.Context(), &groupb.MuteMemberReq{OperatorID: 1, GroupID: gid, TargetID: 1, Muted: true, Minutes: 5})
	gWantCode(t, err, errno.CannotOperateOwner, "mute owner")
	_, err = h.svc.MuteMember(t.Context(), &groupb.MuteMemberReq{OperatorID: 3, GroupID: gid, TargetID: 2, Muted: true, Minutes: 5})
	gWantCode(t, err, errno.GroupPermissionDenied, "member mute")
	_, err = h.svc.SetMemberRole(t.Context(), &groupb.SetMemberRoleReq{OperatorID: 1, GroupID: gid, TargetID: 2, Role: int32(model.RoleAdmin)})
	gFine(t, err, "promote 2")
	_, err = h.svc.MuteMember(t.Context(), &groupb.MuteMemberReq{OperatorID: 1, GroupID: gid, TargetID: 2, Muted: true, Minutes: 5})
	gFine(t, err, "admin muting allowed")
	_, err = h.svc.MuteMember(t.Context(), &groupb.MuteMemberReq{OperatorID: 2, GroupID: gid, TargetID: 3, Muted: true, Minutes: 10})
	gFine(t, err, "mute member")
	nowMs := h.now.UnixMilli()
	_, err = h.svc.CheckSendPermission(t.Context(), &groupb.CheckSendPermissionReq{GroupID: gid, UserID: 3, NowMs: nowMs})
	gWantCode(t, err, errno.MemberMuted, "muted send")
	_, err = h.svc.CheckSendPermission(t.Context(), &groupb.CheckSendPermissionReq{GroupID: gid, UserID: 3, NowMs: nowMs + 11*60_000})
	gFine(t, err, "expired mute should allow")
	_, err = h.svc.MuteMember(t.Context(), &groupb.MuteMemberReq{OperatorID: 2, GroupID: gid, TargetID: 3, Muted: false})
	gFine(t, err, "unmute")
	_, err = h.svc.CheckSendPermission(t.Context(), &groupb.CheckSendPermissionReq{GroupID: gid, UserID: 3, NowMs: nowMs})
	gFine(t, err, "unmuted should allow")
	_, err = h.svc.SetMuteAll(t.Context(), &groupb.SetMuteAllReq{OperatorID: 3, GroupID: gid, Enabled: true})
	gWantCode(t, err, errno.GroupPermissionDenied, "member mute-all")
	_, err = h.svc.SetMuteAll(t.Context(), &groupb.SetMuteAllReq{OperatorID: 2, GroupID: gid, Enabled: true})
	gFine(t, err, "mute-all")
	_, err = h.svc.CheckSendPermission(t.Context(), &groupb.CheckSendPermissionReq{GroupID: gid, UserID: 3})
	gWantCode(t, err, errno.GroupMuteAll, "mute-all should block member")
	ownerResp, err := h.svc.CheckSendPermission(t.Context(), &groupb.CheckSendPermissionReq{GroupID: gid, UserID: 1})
	gFine(t, err, "owner bypass")
	gAssert(t, ownerResp.Allowed, "owner resp=%+v", ownerResp)
	gAssert(t, ownerResp.Role == int32(model.RoleOwner), "owner resp=%+v", ownerResp)
	_, err = h.svc.CheckSendPermission(t.Context(), &groupb.CheckSendPermissionReq{GroupID: gid, UserID: 2})
	gWantCode(t, err, errno.MemberMuted, "personal mute still applies")
	_, err = h.svc.CheckSendPermission(t.Context(), &groupb.CheckSendPermissionReq{GroupID: gid, UserID: 4})
	gWantCode(t, err, errno.NotGroupMember, "non member")
	_, err = h.svc.CheckSendPermission(t.Context(), &groupb.CheckSendPermissionReq{GroupID: 999, UserID: 1})
	gWantCode(t, err, errno.GroupNotFound, "missing group")
	_, err = h.svc.CheckSendPermission(t.Context(), &groupb.CheckSendPermissionReq{})
	gWantCode(t, err, errno.InvalidParam, "invalid request")
	ids, err := h.svc.ListMemberIDs(t.Context(), &groupb.ListMemberIDsReq{GroupID: gid})
	gFine(t, err, "member ids")
	gAssert(t, len(ids.UserIDs) == 3, "member ids=%+v", ids)
}

func TestNoticeLimitEditDelete(t *testing.T) {
	h := newHarness(t)
	gid := h.createGroup(t, 1, []int64{2, 3, 4}, "群")
	resp1, err := h.svc.PublishNotice(t.Context(), &groupb.PublishNoticeReq{OperatorID: 1, GroupID: gid, Content: "第一条"})
	gFine(t, err, "publish first")
	resp2, err := h.svc.PublishNotice(t.Context(), &groupb.PublishNoticeReq{OperatorID: 1, GroupID: gid, Content: "第二条"})
	gFine(t, err, "publish second")
	_, err = h.svc.PublishNotice(t.Context(), &groupb.PublishNoticeReq{OperatorID: 1, GroupID: gid, Content: "第三条"})
	gWantCode(t, err, errno.NoticeLimitExceeded, "third notice should hit limit")

	_, err = h.svc.UpdateNotice(t.Context(), &groupb.UpdateNoticeReq{OperatorID: 2, GroupID: gid, NoticeID: resp1.Notice.NoticeID, Content: "x"})
	gWantCode(t, err, errno.GroupPermissionDenied, "member cannot edit notice")
	_, err = h.svc.UpdateNotice(t.Context(), &groupb.UpdateNoticeReq{OperatorID: 1, GroupID: gid, NoticeID: resp1.Notice.NoticeID, Content: " "})
	gWantCode(t, err, errno.InvalidParam, "blank edit")
	_, err = h.svc.UpdateNotice(t.Context(), &groupb.UpdateNoticeReq{OperatorID: 1, GroupID: gid, NoticeID: 999999, Content: "x"})
	gWantCode(t, err, errno.NoticeNotFound, "missing notice edit")
	_, err = h.svc.UpdateNotice(t.Context(), &groupb.UpdateNoticeReq{OperatorID: 1, GroupID: gid, NoticeID: 0, Content: "x"})
	gWantCode(t, err, errno.InvalidParam, "invalid notice id")

	updated, err := h.svc.UpdateNotice(t.Context(), &groupb.UpdateNoticeReq{OperatorID: 1, GroupID: gid, NoticeID: resp1.Notice.NoticeID, Content: "  修改后的第一条  "})
	gFine(t, err, "edit notice")
	gAssert(t, updated.Notice.Content == "修改后的第一条" && updated.Notice.NoticeID == resp1.Notice.NoticeID, "updated=%+v", updated.Notice)
	gAssert(t, h.lastEvent().EventType == logic.EventNoticeUpdated, "update event=%s", h.lastEvent().EventType)

	_, err = h.svc.DeleteNotice(t.Context(), &groupb.DeleteNoticeReq{OperatorID: 3, GroupID: gid, NoticeID: resp2.Notice.NoticeID})
	gWantCode(t, err, errno.GroupPermissionDenied, "member cannot delete")
	_, err = h.svc.DeleteNotice(t.Context(), &groupb.DeleteNoticeReq{OperatorID: 1, GroupID: gid, NoticeID: 999999})
	gWantCode(t, err, errno.NoticeNotFound, "missing notice delete")
	_, err = h.svc.DeleteNotice(t.Context(), &groupb.DeleteNoticeReq{OperatorID: 1, GroupID: gid, NoticeID: resp1.Notice.NoticeID})
	gFine(t, err, "delete notice")
	gAssert(t, h.lastEvent().EventType == logic.EventNoticeDeleted, "delete event=%s", h.lastEvent().EventType)
	_, err = h.svc.DeleteNotice(t.Context(), &groupb.DeleteNoticeReq{OperatorID: 1, GroupID: gid, NoticeID: resp1.Notice.NoticeID})
	gWantCode(t, err, errno.NoticeNotFound, "double delete")

	resp3, err := h.svc.PublishNotice(t.Context(), &groupb.PublishNoticeReq{OperatorID: 1, GroupID: gid, Content: "删除后可发布"})
	gFine(t, err, "publish after delete")
	gAssert(t, resp3.Notice.Content == "删除后可发布", "third=%+v", resp3.Notice)
	list, err := h.svc.ListNotices(t.Context(), &groupb.ListNoticesReq{ViewerID: 2, GroupID: gid})
	gFine(t, err, "list notices")
	gAssert(t, len(list.Items) == 2, "notices should keep two: %+v", list.Items)
}

func TestNoticesAdminAndEventThreshold(t *testing.T) {
	h := newHarness(t)
	gid := h.createGroup(t, 1, []int64{2, 3, 4}, "群")
	_, err := h.svc.PublishNotice(t.Context(), &groupb.PublishNoticeReq{OperatorID: 1, GroupID: gid, Content: " "})
	gWantCode(t, err, errno.InvalidParam, "blank notice")
	_, err = h.svc.PublishNotice(t.Context(), &groupb.PublishNoticeReq{OperatorID: 1, GroupID: gid, Content: strings.Repeat("a", 51)})
	gWantCode(t, err, errno.InvalidParam, "long notice")
	_, err = h.svc.PublishNotice(t.Context(), &groupb.PublishNoticeReq{OperatorID: 2, GroupID: gid, Content: "hi"})
	gWantCode(t, err, errno.GroupPermissionDenied, "member notice")
	resp, err := h.svc.PublishNotice(t.Context(), &groupb.PublishNoticeReq{OperatorID: 1, GroupID: gid, Content: "hello"})
	gFine(t, err, "publish notice")
	gAssert(t, resp.Notice.Content == "hello", "notice=%+v", resp)
	ev := h.lastEvent()
	gAssert(t, ev.EventType == logic.EventNoticePublished, "notice event=%s", ev.EventType)
	payload, _ := ev.Payload.(map[string]any)
	_, has := payload["memberIds"]
	gAssert(t, !has, "memberIds should be omitted above broadcast threshold: %+v", payload)
	list, err := h.svc.ListNotices(t.Context(), &groupb.ListNoticesReq{ViewerID: 2, GroupID: gid})
	gFine(t, err, "list notices")
	gAssert(t, len(list.Items) == 1, "notices=%+v", list)
	_, err = h.svc.ListNotices(t.Context(), &groupb.ListNoticesReq{ViewerID: 5, GroupID: gid})
	gWantCode(t, err, errno.NotGroupMember, "outsider notice list")
	adminCtx := adminauth.WithIncoming(t.Context(), "test-admin-token", 7, adminauth.RoleAdmin)
	_, err = h.svc.AdminSetGroupStatus(adminCtx, &groupb.AdminSetGroupStatusReq{GroupID: gid, Status: 9})
	gWantCode(t, err, errno.InvalidParam, "bad status")
	_, err = h.svc.AdminSetGroupStatus(adminCtx, &groupb.AdminSetGroupStatusReq{GroupID: gid, Status: int32(model.GroupBanned), Reason: "spam"})
	gFine(t, err, "ban")
	gAssert(t, h.lastEvent().EventType == logic.EventBanned, "ban event=%s", h.lastEvent().EventType)
	_, err = h.svc.CheckSendPermission(t.Context(), &groupb.CheckSendPermissionReq{GroupID: gid, UserID: 1})
	gWantCode(t, err, errno.GroupDisbanded, "banned group send")
	_, err = h.svc.AdminSetGroupStatus(adminCtx, &groupb.AdminSetGroupStatusReq{GroupID: gid, Status: int32(model.GroupActive)})
	gFine(t, err, "unban")
	gAssert(t, h.lastEvent().EventType == logic.EventUnbanned, "unban event missing")
	ban := int32(model.GroupBanned)
	adminList, err := h.svc.AdminListGroups(adminCtx, &groupb.AdminListGroupsReq{Keyword: "群", Status: &ban})
	gFine(t, err, "admin list banned")
	gAssert(t, len(adminList.Items) == 0, "admin list=%+v", adminList)
	gAssert(t, adminList.Total == 0, "admin list=%+v", adminList)
	all, err := h.svc.AdminListGroups(adminCtx, &groupb.AdminListGroupsReq{Page: 1, PageSize: 1})
	gFine(t, err, "admin all")
	gAssert(t, len(all.Items) == 1, "admin all=%+v", all)
	gAssert(t, all.Total == 1, "admin all=%+v", all)
	gAssert(t, !all.HasMore, "admin all=%+v", all)
	// Missing credentials must be rejected before handler logic runs.
	_, err = h.svc.AdminListGroups(t.Context(), &groupb.AdminListGroupsReq{})
	gWantCode(t, err, errno.Unauthorized, "missing admin identity")
	_, err = h.svc.AdminSetGroupStatus(t.Context(), &groupb.AdminSetGroupStatusReq{GroupID: gid, Status: int32(model.GroupBanned)})
	gWantCode(t, err, errno.Unauthorized, "missing admin identity on mutation")
	_, err = h.svc.AdminSetGroupStatus(adminauth.WithIncoming(t.Context(), "test-admin-token", 7, "user"), &groupb.AdminSetGroupStatusReq{GroupID: gid, Status: int32(model.GroupBanned)})
	gWantCode(t, err, errno.Forbidden, "non-admin role")
	_, err = h.svc.AdminSetGroupStatus(adminauth.WithIncoming(t.Context(), "wrong-token", 7, adminauth.RoleAdmin), &groupb.AdminSetGroupStatusReq{GroupID: gid, Status: int32(model.GroupBanned)})
	gWantCode(t, err, errno.Unauthorized, "bad admin token")
}

func TestPageDefaultsAndMemberKeywordFilter(t *testing.T) {
	h := newHarness(t)
	gid := h.createGroup(t, 1, []int64{2, 3}, "群")
	resp, err := h.svc.ListMembers(t.Context(), &groupb.ListMembersReq{ViewerID: 1, GroupID: gid, Keyword: "用户2"})
	if err != nil || len(resp.Items) != 1 || resp.Items[0].UserID != 2 {
		t.Fatalf("filtered members=%+v err=%v", resp, err)
	}
	if _, err := h.svc.ListMembers(t.Context(), &groupb.ListMembersReq{ViewerID: 5, GroupID: gid}); code(err) != int(errno.NotGroupMember) {
		t.Fatal("outsider member list must fail")
	}
	if _, err := h.svc.ListMembers(t.Context(), &groupb.ListMembersReq{}); code(err) != int(errno.InvalidParam) {
		t.Fatal("invalid list must fail")
	}
	// Page beyond the end returns empty page.
	empty, err := h.svc.ListMembers(t.Context(), &groupb.ListMembersReq{ViewerID: 1, GroupID: gid, Page: 9, PageSize: 2})
	if err != nil || len(empty.Items) != 0 {
		t.Fatalf("out of range page=%+v err=%v", empty, err)
	}
}

// Regression: when CreateJoinRequest loses the active_key race but the fresh
// pending row is not resolvable, ApplyJoin must fail rather than return id 0.
func TestApplyJoinDuplicateRaceWithoutPending(t *testing.T) {
	h := newHarness(t)
	gid := h.createGroup(t, 1, []int64{2}, "群")
	h.store.failOp, h.store.failErr = "createJoin", model.ErrDuplicate
	_, err := h.svc.ApplyJoin(t.Context(), &groupb.ApplyJoinReq{UserID: 3, GroupID: gid})
	gWantCode(t, err, errno.InternalError, "unresolved join duplicate")
}
