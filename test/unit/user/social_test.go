package user_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"fim/app/user/rpc/logic"
	"fim/app/user/rpc/model"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/adminauth"
	"fim/pkg/errno"
	"fim/pkg/outbox"
	"fim/test/helpers/fakes"
)

type memSocial struct {
	users    map[uint64]*model.User
	requests map[uint64]*model.FriendRequest
	friends  map[[2]uint64]bool
	blocks   map[[2]uint64]bool
	events   []outbox.Event
	failOp   string
	failErr  error
}

func newMemSocial() *memSocial {
	return &memSocial{
		users: map[uint64]*model.User{}, requests: map[uint64]*model.FriendRequest{},
		friends: map[[2]uint64]bool{}, blocks: map[[2]uint64]bool{},
	}
}

func (m *memSocial) seed(uid uint64, account, nickname string) {
	m.users[uid] = &model.User{ID: uid, Account: account, Nickname: nickname, Status: model.StatusNormal}
}

func (m *memSocial) clone() *memSocial {
	c := newMemSocial()
	for k, v := range m.users {
		cp := *v
		c.users[k] = &cp
	}
	for k, v := range m.requests {
		cp := *v
		if v.ActiveKey != nil {
			key := *v.ActiveKey
			cp.ActiveKey = &key
		}
		if v.HandledAt != nil {
			t := *v.HandledAt
			cp.HandledAt = &t
		}
		c.requests[k] = &cp
	}
	for k, v := range m.friends {
		c.friends[k] = v
	}
	for k, v := range m.blocks {
		c.blocks[k] = v
	}
	c.events = append([]outbox.Event(nil), m.events...)
	c.failOp, c.failErr = m.failOp, m.failErr
	return c
}

func (m *memSocial) Transaction(_ context.Context, fn func(tx model.SocialStore) error) error {
	if m.failOp == "tx" {
		return m.failErr
	}
	next := m.clone()
	if err := fn(next); err != nil {
		return err
	}
	*m = *next
	return nil
}

func (m *memSocial) EnqueueOutbox(_ context.Context, ev outbox.Event) error {
	if m.failOp == "emit" {
		return m.failErr
	}
	m.events = append(m.events, ev)
	return nil
}

func (m *memSocial) GetUsers(_ context.Context, ids []uint64) ([]model.User, error) {
	if m.failOp == "GetUsers" {
		return nil, m.failErr
	}
	var out []model.User
	for _, id := range ids {
		if u, ok := m.users[id]; ok && !u.DeletedAt.Valid {
			out = append(out, *u)
		}
	}
	return out, nil
}

func (m *memSocial) SearchUsers(_ context.Context, meID uint64, keyword string, limit int) ([]model.User, error) {
	if m.failOp == "SearchUsers" {
		return nil, m.failErr
	}
	var out []model.User
	for _, u := range m.users {
		if u.ID == meID || u.Status != model.StatusNormal || u.DeletedAt.Valid {
			continue
		}
		if m.blocks[[2]uint64{meID, u.ID}] || m.blocks[[2]uint64{u.ID, meID}] {
			continue
		}
		if u.Account != keyword && !strings.Contains(u.Nickname, keyword) {
			continue
		}
		out = append(out, *u)
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *memSocial) PendingRequest(_ context.Context, from, to uint64) (*model.FriendRequest, error) {
	for _, r := range m.requests {
		if r.FromUserID == from && r.ToUserID == to && r.Status == model.ReqPending {
			cp := *r
			return &cp, nil
		}
	}
	return nil, nil
}

func (m *memSocial) CreateFriendRequest(_ context.Context, req *model.FriendRequest) error {
	if m.failOp == "CreateFriendRequest" {
		return m.failErr
	}
	if req.ActiveKey != nil {
		for _, r := range m.requests {
			if r.ActiveKey != nil && *r.ActiveKey == *req.ActiveKey {
				return model.ErrDuplicate
			}
		}
	}
	cp := *req
	m.requests[req.ID] = &cp
	return nil
}

func (m *memSocial) LockRequest(_ context.Context, id uint64) (*model.FriendRequest, error) {
	if m.failOp == "LockRequest" {
		return nil, m.failErr
	}
	r, ok := m.requests[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	cp := *r
	return &cp, nil
}

func (m *memSocial) UpdateRequestStatus(_ context.Context, id uint64, status int8, handledAt time.Time) error {
	r, ok := m.requests[id]
	if !ok {
		return model.ErrNotFound
	}
	r.Status, r.HandledAt, r.ActiveKey = status, &handledAt, nil
	return nil
}

func (m *memSocial) InsertFriendPair(_ context.Context, a, b uint64, _ time.Time) error {
	if m.failOp == "InsertFriendPair" {
		return m.failErr
	}
	m.friends[[2]uint64{a, b}] = true
	m.friends[[2]uint64{b, a}] = true
	return nil
}

func (m *memSocial) IsFriend(_ context.Context, a, b uint64) (bool, error) {
	if m.failOp == "IsFriend" {
		return false, m.failErr
	}
	return m.friends[[2]uint64{a, b}], nil
}

func (m *memSocial) ListFriends(_ context.Context, uid uint64, offset, limit int) ([]model.FriendView, error) {
	if m.failOp == "ListFriends" {
		return nil, m.failErr
	}
	var out []model.FriendView
	for pair := range m.friends {
		if pair[0] != uid {
			continue
		}
		u, ok := m.users[pair[1]]
		if !ok || u.Status != model.StatusNormal || u.DeletedAt.Valid {
			continue
		}
		out = append(out, model.FriendView{
			UserID: u.ID, Account: u.Account, Nickname: u.Nickname,
			AvatarFileID: u.AvatarFileID, Signature: u.Signature,
			BlockedByMe: m.blocks[[2]uint64{uid, pair[1]}],
		})
	}
	if offset >= len(out) {
		return nil, nil
	}
	end := offset + limit
	if end > len(out) {
		end = len(out)
	}
	return out[offset:end], nil
}

func (m *memSocial) ListFriendIDs(_ context.Context, uid uint64) ([]int64, error) {
	if m.failOp == "ListFriendIDs" {
		return nil, m.failErr
	}
	var ids []int64
	for pair := range m.friends {
		if pair[0] == uid {
			ids = append(ids, int64(pair[1]))
		}
	}
	return ids, nil
}

func (m *memSocial) DeleteFriendPair(_ context.Context, a, b uint64) error {
	if m.failOp == "DeleteFriendPair" {
		return m.failErr
	}
	delete(m.friends, [2]uint64{a, b})
	delete(m.friends, [2]uint64{b, a})
	return nil
}

func (m *memSocial) HasBlockEither(_ context.Context, a, b uint64) (bool, error) {
	if m.failOp == "HasBlockEither" {
		return false, m.failErr
	}
	return m.blocks[[2]uint64{a, b}] || m.blocks[[2]uint64{b, a}], nil
}

func (m *memSocial) BlockedTargets(_ context.Context, a uint64, targets []uint64) ([]uint64, error) {
	if m.failOp == "BlockedTargets" {
		return nil, m.failErr
	}
	out := make([]uint64, 0, len(targets))
	for _, t := range targets {
		if m.blocks[[2]uint64{a, t}] || m.blocks[[2]uint64{t, a}] {
			out = append(out, t)
		}
	}
	return out, nil
}

func (m *memSocial) CreateBlock(_ context.Context, uid, target uint64, _ time.Time) (bool, error) {
	if m.failOp == "CreateBlock" {
		return false, m.failErr
	}
	key := [2]uint64{uid, target}
	if m.blocks[key] {
		return false, nil
	}
	m.blocks[key] = true
	return true, nil
}

func (m *memSocial) DeleteBlock(_ context.Context, uid, target uint64) (bool, error) {
	if m.failOp == "DeleteBlock" {
		return false, m.failErr
	}
	key := [2]uint64{uid, target}
	if !m.blocks[key] {
		return false, nil
	}
	delete(m.blocks, key)
	return true, nil
}

func (m *memSocial) ListRequests(_ context.Context, uid uint64, incoming bool, status *int8, offset, limit int) ([]model.RequestView, error) {
	if m.failOp == "ListRequests" {
		return nil, m.failErr
	}
	var out []model.RequestView
	for _, r := range m.requests {
		match := r.ToUserID == uid
		if !incoming {
			match = r.FromUserID == uid
		}
		if !match || (status != nil && r.Status != *status) {
			continue
		}
		v := model.RequestView{FriendRequest: *r}
		if u := m.users[r.FromUserID]; u != nil {
			v.FromNickname, v.FromAccount = u.Nickname, u.Account
		}
		if u := m.users[r.ToUserID]; u != nil {
			v.ToNickname, v.ToAccount = u.Nickname, u.Account
		}
		out = append(out, v)
	}
	if offset >= len(out) {
		return nil, nil
	}
	end := offset + limit
	if end > len(out) {
		end = len(out)
	}
	return out[offset:end], nil
}

func (m *memSocial) ExpireRequests(_ context.Context, before time.Time) (int64, error) {
	if m.failOp == "ExpireRequests" {
		return 0, m.failErr
	}
	var n int64
	for _, r := range m.requests {
		if r.Status == model.ReqPending && r.CreatedAt.Before(before) {
			r.Status, r.ActiveKey = model.ReqExpired, nil
			n++
		}
	}
	return n, nil
}

func (m *memSocial) SetStatus(_ context.Context, uid uint64, status int8, now time.Time) error {
	if m.failOp == "SetStatus" {
		return m.failErr
	}
	u, ok := m.users[uid]
	if !ok {
		return model.ErrNotFound
	}
	u.Status, u.UpdatedAt = status, now
	return nil
}

func (m *memSocial) ListUsers(_ context.Context, keyword string, status *int8, offset, limit int) ([]model.User, int64, error) {
	if m.failOp == "ListUsers" {
		return nil, 0, m.failErr
	}
	var all []model.User
	for _, u := range m.users {
		if keyword != "" && !strings.Contains(u.Account, keyword) && !strings.Contains(u.Nickname, keyword) {
			continue
		}
		if status != nil && u.Status != *status {
			continue
		}
		all = append(all, *u)
	}
	total := int64(len(all))
	if offset >= len(all) {
		return nil, total, nil
	}
	end := offset + limit
	if end > len(all) {
		end = len(all)
	}
	return all[offset:end], total, nil
}

type socialHarness struct {
	svc    *logic.Service
	store  *fakes.UserStore
	social *memSocial
	now    time.Time
	seq    int64
}

func newSocialHarness(t *testing.T) *socialHarness {
	t.Helper()
	h := &socialHarness{store: fakes.NewUserStore(), social: newMemSocial(), now: time.Unix(1700000000, 0), seq: 500}
	h.social.seed(1, "alice", "爱丽丝")
	h.social.seed(2, "bob", "鲍勃")
	h.social.seed(3, "carol", "卡罗尔")
	for id, account := range map[int64]string{1: "alice", 2: "bob", 3: "carol"} {
		_ = h.store.Create(context.Background(), &model.User{ID: uint64(id), Account: account, Nickname: account, Status: model.StatusNormal})
	}
	svc, err := logic.New(logic.Options{
		Store: h.store, Social: h.social, AdminToken: "test-admin-token", NicknameMin: 1, NicknameMax: 20, SignatureMax: 100,
		SearchMax: 2, PageMax: 2, FriendMessageMax: 5,
		Now:              func() time.Time { return h.now },
		IDs:              func() int64 { h.seq++; return h.seq },
		FriendRequestTTL: 24 * time.Hour,
	})
	if err != nil {
		t.Fatalf("logic.New: %v", err)
	}
	h.svc = svc
	return h
}

func uFine(t *testing.T, err error, msg string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", msg, err)
	}
}

func uWantCode(t *testing.T, err error, want errno.Code, msg string) {
	t.Helper()
	if code(err) != int(want) {
		t.Fatalf("%s: code=%d want=%d err=%v", msg, code(err), want, err)
	}
}

func uAssert(t *testing.T, ok bool, format string, args ...any) {
	t.Helper()
	if !ok {
		t.Fatalf(format, args...)
	}
}

func TestApplyFriendValidationAndIdempotency(t *testing.T) {
	h := newSocialHarness(t)
	bad := []*userpb.ApplyFriendReq{
		nil, {}, {FromUserID: 1}, {FromUserID: 1, ToUserID: 1},
		{FromUserID: 1, ToUserID: 2, Message: "超过五字附言x"},
	}
	for _, req := range bad {
		_, err := h.svc.ApplyFriend(t.Context(), req)
		uAssert(t, code(err) == int(errno.InvalidParam) || code(err) == int(errno.CannotAddSelf), "req=%+v code=%d", req, code(err))
	}
	_, err := h.svc.ApplyFriend(t.Context(), &userpb.ApplyFriendReq{FromUserID: 1, ToUserID: 1})
	uWantCode(t, err, errno.CannotAddSelf, "self add")
	_, err = h.svc.ApplyFriend(t.Context(), &userpb.ApplyFriendReq{FromUserID: 1, ToUserID: 99})
	uWantCode(t, err, errno.UserNotFound, "unknown target")
	h.social.users[2].Status = model.StatusBanned
	_, err = h.svc.ApplyFriend(t.Context(), &userpb.ApplyFriendReq{FromUserID: 1, ToUserID: 2})
	uWantCode(t, err, errno.UserBanned, "banned target")
	h.social.users[2].Status = model.StatusNormal
	h.social.friends[[2]uint64{1, 2}] = true
	_, err = h.svc.ApplyFriend(t.Context(), &userpb.ApplyFriendReq{FromUserID: 1, ToUserID: 2})
	uWantCode(t, err, errno.AlreadyFriends, "existing friend")
	delete(h.social.friends, [2]uint64{1, 2})
	h.social.blocks[[2]uint64{2, 1}] = true
	_, err = h.svc.ApplyFriend(t.Context(), &userpb.ApplyFriendReq{FromUserID: 1, ToUserID: 2})
	uWantCode(t, err, errno.BlockedRelation, "blocked either direction")
	delete(h.social.blocks, [2]uint64{2, 1})
	first, err := h.svc.ApplyFriend(t.Context(), &userpb.ApplyFriendReq{FromUserID: 1, ToUserID: 2, Message: "你好"})
	uFine(t, err, "apply")
	uAssert(t, first.RequestID != 0, "apply=%+v", first)
	dup, err := h.svc.ApplyFriend(t.Context(), &userpb.ApplyFriendReq{FromUserID: 1, ToUserID: 2})
	uFine(t, err, "idempotent apply")
	uAssert(t, dup.RequestID == first.RequestID, "idempotent apply=%+v first=%+v", dup, first)
	uAssert(t, len(h.social.events) == 1, "events=%+v", h.social.events)
	uAssert(t, h.social.events[0].EventType == logic.EventFriendApply, "events=%+v", h.social.events)
	uAssert(t, h.social.events[0].Topic == logic.TopicUserEvent, "events=%+v", h.social.events)
}

func TestFriendRequestAcceptRejectCancel(t *testing.T) {
	h := newSocialHarness(t)
	r1, err := h.svc.ApplyFriend(t.Context(), &userpb.ApplyFriendReq{FromUserID: 1, ToUserID: 2})
	uFine(t, err, "apply r1")
	r3, err := h.svc.ApplyFriend(t.Context(), &userpb.ApplyFriendReq{FromUserID: 3, ToUserID: 2})
	uFine(t, err, "apply r3")
	_, err = h.svc.HandleFriendRequest(t.Context(), &userpb.HandleFriendRequestReq{UserID: 2, RequestID: r1.RequestID, Action: "bad"})
	uWantCode(t, err, errno.InvalidParam, "bad action")
	_, err = h.svc.HandleFriendRequest(t.Context(), &userpb.HandleFriendRequestReq{UserID: 3, RequestID: r1.RequestID, Action: "accept"})
	uWantCode(t, err, errno.FriendRequestNotFound, "non-recipient")
	resp, err := h.svc.HandleFriendRequest(t.Context(), &userpb.HandleFriendRequestReq{UserID: 2, RequestID: r1.RequestID, Action: "accept"})
	uFine(t, err, "accept")
	uAssert(t, resp.Status == int32(model.ReqAccepted), "accept=%+v", resp)
	ok, _ := h.social.IsFriend(t.Context(), 1, 2)
	uAssert(t, ok, "friendship not created")
	_, err = h.svc.HandleFriendRequest(t.Context(), &userpb.HandleFriendRequestReq{UserID: 2, RequestID: r1.RequestID, Action: "accept"})
	uWantCode(t, err, errno.FriendRequestNotFound, "double handle")
	_, err = h.svc.HandleFriendRequest(t.Context(), &userpb.HandleFriendRequestReq{UserID: 2, RequestID: r3.RequestID, Action: "reject"})
	uFine(t, err, "reject")
	ok, _ = h.social.IsFriend(t.Context(), 3, 2)
	uAssert(t, !ok, "reject must not create friendship")
	uAssert(t, h.social.events[len(h.social.events)-1].EventType == logic.EventFriendAccept, "accept event missing")
	rc, err := h.svc.ApplyFriend(t.Context(), &userpb.ApplyFriendReq{FromUserID: 1, ToUserID: 3})
	uFine(t, err, "apply rc")
	_, err = h.svc.CancelFriendRequest(t.Context(), &userpb.CancelFriendRequestReq{UserID: 3, RequestID: rc.RequestID})
	uWantCode(t, err, errno.FriendRequestNotFound, "non-sender cancel")
	_, err = h.svc.CancelFriendRequest(t.Context(), &userpb.CancelFriendRequestReq{UserID: 1, RequestID: rc.RequestID})
	uFine(t, err, "cancel")
	_, err = h.svc.CancelFriendRequest(t.Context(), &userpb.CancelFriendRequestReq{UserID: 1, RequestID: rc.RequestID})
	uWantCode(t, err, errno.FriendRequestNotFound, "double cancel")
}

func TestListFriendsRequestsAndMasking(t *testing.T) {
	h := newSocialHarness(t)
	for _, pair := range [][2]uint64{{1, 2}, {1, 3}} {
		uFine(t, h.social.InsertFriendPair(t.Context(), pair[0], pair[1], h.now), "seed friend")
	}
	resp, err := h.svc.ListFriends(t.Context(), &userpb.ListFriendsReq{UserID: 1, Page: 1, PageSize: 1})
	uFine(t, err, "friends page1")
	uAssert(t, len(resp.Items) == 1, "friends page1=%+v", resp)
	uAssert(t, resp.HasMore, "friends page1=%+v", resp)
	f := resp.Items[0]
	uAssert(t, f.UserID != 0, "friend dto=%+v", f)
	uAssert(t, strings.Contains(f.Account, "***"), "friend dto=%+v", f)
	page2, err := h.svc.ListFriends(t.Context(), &userpb.ListFriendsReq{UserID: 1, Page: 2, PageSize: 1})
	uFine(t, err, "friends page2")
	uAssert(t, len(page2.Items) == 1, "friends page2=%+v", page2)
	uAssert(t, !page2.HasMore, "friends page2=%+v", page2)
	_, err = h.social.CreateBlock(t.Context(), 1, 2, h.now)
	uFine(t, err, "seed block")
	marked, err := h.svc.ListFriends(t.Context(), &userpb.ListFriendsReq{UserID: 1, Page: 1, PageSize: 10})
	uFine(t, err, "friends with block flag")
	blockedSeen, normalSeen := false, false
	for _, item := range marked.Items {
		if item.UserID == 2 {
			blockedSeen = item.BlockedByMe
		}
		if item.UserID == 3 {
			normalSeen = !item.BlockedByMe
		}
	}
	uAssert(t, blockedSeen && normalSeen, "block flags=%+v", marked.Items)
	ids, err := h.svc.ListFriendIDs(t.Context(), &userpb.ListFriendIDsReq{UserID: 1})
	uFine(t, err, "friend ids")
	uAssert(t, len(ids.UserIDs) == 2, "friend ids=%+v", ids)
	_, err = h.svc.ListFriendIDs(t.Context(), &userpb.ListFriendIDsReq{UserID: 99})
	uWantCode(t, err, errno.UserNotFound, "missing user friend ids")
	_, err = h.svc.ListFriends(t.Context(), &userpb.ListFriendsReq{})
	uWantCode(t, err, errno.InvalidParam, "invalid friends list")
	fr, err := h.svc.IsFriend(t.Context(), &userpb.IsFriendReq{UserID: 1, FriendID: 2})
	uFine(t, err, "is friend")
	uAssert(t, fr.IsFriend, "expected friend 1->2")
	nf, err := h.svc.IsFriend(t.Context(), &userpb.IsFriendReq{UserID: 1, FriendID: 99})
	uFine(t, err, "is friend false")
	uAssert(t, !nf.IsFriend, "unexpected friend 1->99")
	for _, bad := range []*userpb.IsFriendReq{nil, {UserID: 0, FriendID: 2}, {UserID: 1, FriendID: 0}} {
		_, err = h.svc.IsFriend(t.Context(), bad)
		uWantCode(t, err, errno.InvalidParam, "invalid is friend")
	}
	h.social.failOp, h.social.failErr = "IsFriend", errors.New("boom")
	_, err = h.svc.IsFriend(t.Context(), &userpb.IsFriendReq{UserID: 1, FriendID: 2})
	uWantCode(t, err, errno.InternalError, "is friend error")
	h.social.failOp = ""
	_, err = h.svc.ApplyFriend(t.Context(), &userpb.ApplyFriendReq{FromUserID: 2, ToUserID: 3})
	uFine(t, err, "apply 2->3")
	reqs, err := h.svc.ListFriendRequests(t.Context(), &userpb.ListFriendRequestsReq{UserID: 3, Type: "received"})
	uFine(t, err, "requests")
	uAssert(t, len(reqs.Items) == 1, "requests=%+v", reqs)
	uAssert(t, reqs.Items[0].FromUserID == 2, "requests=%+v", reqs)
	uAssert(t, reqs.Items[0].FromNickname == "鲍勃", "requests=%+v", reqs)
	sent, err := h.svc.ListFriendRequests(t.Context(), &userpb.ListFriendRequestsReq{UserID: 2, Type: "sent", Status: ptr(int32(0))})
	uFine(t, err, "sent")
	uAssert(t, len(sent.Items) == 1, "sent=%+v", sent)
	uAssert(t, sent.Items[0].ToAccount == "c***l", "sent=%+v", sent)
	_, err = h.svc.ListFriendRequests(t.Context(), &userpb.ListFriendRequestsReq{UserID: 1, Type: "bad"})
	uWantCode(t, err, errno.InvalidParam, "bad type")
	_, err = h.svc.ListFriendRequests(t.Context(), &userpb.ListFriendRequestsReq{UserID: 1, Type: "received", Status: ptr(int32(9))})
	uWantCode(t, err, errno.InvalidParam, "bad status")
}

func TestDeleteBlockSearchAndAdmin(t *testing.T) {
	h := newSocialHarness(t)
	_ = h.social.InsertFriendPair(t.Context(), 1, 2, h.now)
	_, err := h.svc.DeleteFriend(t.Context(), &userpb.DeleteFriendReq{UserID: 1, FriendID: 2})
	uFine(t, err, "delete friend")
	ok, _ := h.social.IsFriend(t.Context(), 2, 1)
	uAssert(t, !ok, "delete must remove both directions")
	uAssert(t, h.social.events[len(h.social.events)-1].EventType == logic.EventFriendDelete, "delete event missing")
	_, err = h.svc.DeleteFriend(t.Context(), &userpb.DeleteFriendReq{UserID: 1})
	uWantCode(t, err, errno.InvalidParam, "invalid delete")
	_, err = h.svc.BlockUser(t.Context(), &userpb.BlockUserReq{UserID: 1, TargetID: 1})
	uWantCode(t, err, errno.InvalidParam, "self block")
	_, err = h.svc.BlockUser(t.Context(), &userpb.BlockUserReq{UserID: 1, TargetID: 99})
	uWantCode(t, err, errno.UserNotFound, "block unknown user")
	_, err = h.svc.BlockUser(t.Context(), &userpb.BlockUserReq{UserID: 1, TargetID: 2})
	uFine(t, err, "block")
	before := len(h.social.events)
	_, err = h.svc.BlockUser(t.Context(), &userpb.BlockUserReq{UserID: 1, TargetID: 2})
	uFine(t, err, "duplicate block")
	uAssert(t, len(h.social.events) == before, "duplicate block should be idempotent")
	blocked, err := h.svc.IsBlocked(t.Context(), &userpb.IsBlockedReq{UserID: 2, OtherID: 1})
	uFine(t, err, "reverse IsBlocked")
	uAssert(t, blocked.Blocked, "reverse IsBlocked=%+v", blocked)
	_, err = h.svc.IsBlocked(t.Context(), &userpb.IsBlockedReq{UserID: 2})
	uWantCode(t, err, errno.InvalidParam, "invalid IsBlocked")
	bb, err := h.svc.IsBlockedBatch(t.Context(), &userpb.IsBlockedBatchReq{UserID: 2, OtherIDs: []int64{1, 99, 1}})
	uFine(t, err, "IsBlockedBatch")
	uAssert(t, len(bb.BlockedIDs) == 1 && bb.BlockedIDs[0] == 1, "batch blocked=%v", bb.BlockedIDs)
	bbEmpty, err := h.svc.IsBlockedBatch(t.Context(), &userpb.IsBlockedBatchReq{UserID: 2})
	uFine(t, err, "empty IsBlockedBatch")
	uAssert(t, len(bbEmpty.BlockedIDs) == 0, "empty batch=%v", bbEmpty.BlockedIDs)
	_, err = h.svc.IsBlockedBatch(t.Context(), &userpb.IsBlockedBatchReq{UserID: 2, OtherIDs: []int64{0}})
	uWantCode(t, err, errno.InvalidParam, "invalid batch target")
	_, err = h.svc.IsBlocked(t.Context(), &userpb.IsBlockedReq{UserID: 2})
	_, err = h.svc.UnblockUser(t.Context(), &userpb.UnblockUserReq{UserID: 1, TargetID: 2})
	uFine(t, err, "unblock")
	_, err = h.svc.UnblockUser(t.Context(), &userpb.UnblockUserReq{UserID: 1, TargetID: 2})
	uFine(t, err, "idempotent unblock")
	_, err = h.svc.SearchUsers(t.Context(), &userpb.SearchUsersReq{ViewerID: 1, Keyword: " "})
	uWantCode(t, err, errno.InvalidParam, "blank keyword")
	_, err = h.svc.SearchUsers(t.Context(), &userpb.SearchUsersReq{})
	uWantCode(t, err, errno.InvalidParam, "missing viewer")
	found, err := h.svc.SearchUsers(t.Context(), &userpb.SearchUsersReq{ViewerID: 1, Keyword: "bob"})
	uFine(t, err, "search")
	uAssert(t, len(found.Users) == 1, "search=%+v", found)
	uAssert(t, found.Users[0].UserID == 2, "search=%+v", found)
	uAssert(t, found.Users[0].Account == "b***b", "search=%+v", found)
	_, err = h.svc.GetUsers(t.Context(), &userpb.GetUsersReq{UserIDs: []int64{0}})
	uWantCode(t, err, errno.InvalidParam, "bad batch id")
	_, err = h.svc.GetUsers(t.Context(), &userpb.GetUsersReq{UserIDs: make([]int64, 201)})
	uWantCode(t, err, errno.InvalidParam, "oversized batch")
	batch, err := h.svc.GetUsers(t.Context(), &userpb.GetUsersReq{UserIDs: []int64{1, 2}})
	uFine(t, err, "batch")
	uAssert(t, len(batch.Users) == 2, "batch=%+v", batch)
	adminCtx := adminauth.WithIncoming(t.Context(), "test-admin-token", 11, adminauth.RoleAdmin)
	_, err = h.svc.AdminSetUserStatus(adminCtx, &userpb.AdminSetUserStatusReq{UserID: 3, Status: 9})
	uWantCode(t, err, errno.InvalidParam, "bad status")
	upd, err := h.svc.AdminSetUserStatus(adminCtx, &userpb.AdminSetUserStatusReq{UserID: 3, Status: int32(model.StatusBanned)})
	uFine(t, err, "ban")
	uAssert(t, upd.User != nil, "ban=%+v", upd)
	_, err = h.svc.AdminSetUserStatus(adminCtx, &userpb.AdminSetUserStatusReq{UserID: 99, Status: 0})
	uWantCode(t, err, errno.UserNotFound, "ban unknown")
	_, err = h.svc.AdminListUsers(adminCtx, &userpb.AdminListUsersReq{Status: ptr(int32(9))})
	uWantCode(t, err, errno.InvalidParam, "bad list filter")
	list, err := h.svc.AdminListUsers(adminCtx, &userpb.AdminListUsersReq{Status: ptr(int32(model.StatusBanned))})
	uFine(t, err, "admin list")
	uAssert(t, len(list.Items) == 1, "admin list=%+v", list)
	uAssert(t, list.Total == 1, "admin list=%+v", list)
	uAssert(t, !list.HasMore, "admin list=%+v", list)
	_, err = h.svc.AdminListUsers(t.Context(), &userpb.AdminListUsersReq{})
	uWantCode(t, err, errno.Unauthorized, "missing admin identity")
	_, err = h.svc.AdminSetUserStatus(t.Context(), &userpb.AdminSetUserStatusReq{UserID: 3, Status: int32(model.StatusBanned)})
	uWantCode(t, err, errno.Unauthorized, "missing identity mutation")
	_, err = h.svc.AdminSetUserStatus(adminauth.WithIncoming(t.Context(), "test-admin-token", 11, "user"), &userpb.AdminSetUserStatusReq{UserID: 3, Status: int32(model.StatusBanned)})
	uWantCode(t, err, errno.Forbidden, "non-admin role")
	_, err = h.svc.AdminListUsers(adminauth.WithIncoming(t.Context(), "wrong-token", 11, adminauth.RoleAdmin), &userpb.AdminListUsersReq{})
	uWantCode(t, err, errno.Unauthorized, "bad token")
	_, err = h.svc.ExpireFriendRequests(t.Context())
	uFine(t, err, "expire")
}

func TestConsumeAuthEventAndExpire(t *testing.T) {
	h := newSocialHarness(t)
	err := h.svc.ConsumeAuthEvent(t.Context(), []byte("not-json"))
	uWantCode(t, err, errno.InvalidParam, "bad json")
	uFine(t, h.svc.ConsumeAuthEvent(t.Context(), []byte(`{"eventType":"other"}`)), "other event")
	uFine(t, h.svc.ConsumeAuthEvent(t.Context(), []byte(`{"eventType":"user.banned","payload":{"userId":2}}`)), "ban event")
	uAssert(t, h.social.users[2].Status == model.StatusBanned, "status=%d", h.social.users[2].Status)
	uFine(t, h.svc.ConsumeAuthEvent(t.Context(), []byte(`{"eventType":"user.banned","payload":{"userId":0}}`)), "zero user")
	uFine(t, h.svc.ConsumeAuthEvent(t.Context(), []byte(`{"eventType":"user.banned","payload":{"userId":99}}`)), "unknown user")
	h.social.failOp, h.social.failErr = "SetStatus", errors.New("db down")
	err = h.svc.ConsumeAuthEvent(t.Context(), []byte(`{"eventType":"user.banned","payload":{"userId":2}}`))
	uAssert(t, err != nil, "store error must surface")
	h.social.failOp = ""
	r, err := h.svc.ApplyFriend(t.Context(), &userpb.ApplyFriendReq{FromUserID: 1, ToUserID: 3})
	uFine(t, err, "apply")
	h.social.requests[uint64(r.RequestID)].CreatedAt = h.now.Add(-48 * time.Hour)
	n, err := h.svc.ExpireFriendRequests(t.Context())
	uFine(t, err, "expire")
	uAssert(t, n == 1, "expire n=%d", n)
	uAssert(t, h.social.requests[uint64(r.RequestID)].Status == model.ReqExpired, "request not expired")
	h.social.failOp, h.social.failErr = "SearchUsers", errors.New("boom")
	_, err = h.svc.SearchUsers(t.Context(), &userpb.SearchUsersReq{ViewerID: 1, Keyword: "x"})
	uWantCode(t, err, errno.InternalError, "search error")
	h.social.failOp, h.social.failErr = "ListFriends", errors.New("boom")
	_, err = h.svc.ListFriends(t.Context(), &userpb.ListFriendsReq{UserID: 1})
	uWantCode(t, err, errno.InternalError, "list friends error")
	h.social.failOp, h.social.failErr = "ListFriendIDs", errors.New("boom")
	_, err = h.svc.ListFriendIDs(t.Context(), &userpb.ListFriendIDsReq{UserID: 1})
	uWantCode(t, err, errno.InternalError, "list ids error")
	h.social.failOp, h.social.failErr = "ListRequests", errors.New("boom")
	_, err = h.svc.ListFriendRequests(t.Context(), &userpb.ListFriendRequestsReq{UserID: 1, Type: "sent"})
	uWantCode(t, err, errno.InternalError, "list requests error")
	h.social.failOp, h.social.failErr = "tx", errors.New("boom")
	_, err = h.svc.DeleteFriend(t.Context(), &userpb.DeleteFriendReq{UserID: 1, FriendID: 2})
	uWantCode(t, err, errno.InternalError, "delete tx error")
	_ = strconv.Itoa(1)
}

// Regression: a concurrent ApplyFriend loses the uk_pending unique index race
// and must resolve to the winner's pending request instead of surfacing 80001.
func TestApplyFriendDuplicateRaceResolvesPending(t *testing.T) {
	h := newSocialHarness(t)
	first, err := h.svc.ApplyFriend(t.Context(), &userpb.ApplyFriendReq{FromUserID: 1, ToUserID: 2})
	uFine(t, err, "first apply")
	h.social.failOp, h.social.failErr = "tx", model.ErrDuplicate
	again, err := h.svc.ApplyFriend(t.Context(), &userpb.ApplyFriendReq{FromUserID: 1, ToUserID: 2})
	uFine(t, err, "duplicate race apply")
	uAssert(t, again.RequestID == first.RequestID, "again=%+v first=%+v", again, first)
	empty := newSocialHarness(t)
	empty.social.failOp, empty.social.failErr = "tx", model.ErrDuplicate
	_, err = empty.svc.ApplyFriend(t.Context(), &userpb.ApplyFriendReq{FromUserID: 1, ToUserID: 2})
	uWantCode(t, err, errno.InternalError, "unresolved duplicate race")
}
