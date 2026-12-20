package conversation_test

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"fim/app/conversation/rpc/logic"
	"fim/app/conversation/rpc/model"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/outbox"
)

// memStore is a mutex-serialized in-memory Store; Transaction snapshots state
// and restores it when fn fails.
type memStore struct {
	mu      sync.Mutex
	txCount atomic.Int32
	inTx    atomic.Bool
	convs   map[uint64]*model.Conversation
	members map[string]*model.ConversationMember
	msgs    map[uint64]*model.Message
	events  []outbox.Event
	favs    map[uint64]*model.Favorite
}

func newMemStore() *memStore {
	return &memStore{
		convs:   map[uint64]*model.Conversation{},
		members: map[string]*model.ConversationMember{},
		msgs:    map[uint64]*model.Message{},
		favs:    map[uint64]*model.Favorite{},
	}
}

func memberKey2(convID, userID uint64) string {
	return strconv.FormatUint(convID, 10) + ":" + strconv.FormatUint(userID, 10)
}

func (s *memStore) clone() *memStore {
	c := newMemStore()
	for k, v := range s.convs {
		cp := *v
		c.convs[k] = &cp
	}
	for k, v := range s.members {
		cp := *v
		if v.PinnedAt != nil {
			t := *v.PinnedAt
			cp.PinnedAt = &t
		}
		c.members[k] = &cp
	}
	for k, v := range s.msgs {
		cp := *v
		cp.Content = append([]byte(nil), v.Content...)
		if v.RecalledAt != nil {
			t := *v.RecalledAt
			cp.RecalledAt = &t
		}
		c.msgs[k] = &cp
	}
	c.events = append([]outbox.Event(nil), s.events...)
	return c
}

func (s *memStore) Transaction(ctx context.Context, fn func(tx model.Store) error) error {
	s.txCount.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inTx.Store(true)
	defer s.inTx.Store(false)
	next := s.clone()
	if err := fn(next); err != nil {
		return err
	}
	s.convs, s.members, s.msgs, s.events = next.convs, next.members, next.msgs, next.events
	return nil
}

func (s *memStore) LockConversation(_ context.Context, id uint64) (*model.Conversation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.convs[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	cp := *c
	return &cp, nil
}

func (s *memStore) GetConversation(ctx context.Context, id uint64) (*model.Conversation, error) {
	return s.LockConversation(ctx, id)
}

func (s *memStore) CreateSingleConversation(_ context.Context, conv *model.Conversation, members []*model.ConversationMember) (*model.Conversation, error) {
	for _, c := range s.convs {
		if c.UniqueKey == conv.UniqueKey && conv.UniqueKey != "" {
			return c, nil
		}
	}
	s.convs[conv.ID] = conv
	for _, m := range members {
		m.ConversationID = conv.ID
		s.members[memberKey2(conv.ID, m.UserID)] = m
	}
	return conv, nil
}

func (s *memStore) CreateGroupConversation(_ context.Context, conv *model.Conversation, members []*model.ConversationMember) (*model.Conversation, error) {
	var result *model.Conversation
	for _, c := range s.convs {
		if c.UniqueKey == conv.UniqueKey && conv.UniqueKey != "" {
			result = c
			break
		}
	}
	if result == nil {
		cp := *conv
		s.convs[conv.ID] = &cp
		result = &cp
	}
	for _, m := range members {
		m.ConversationID = result.ID
		key := memberKey2(result.ID, m.UserID)
		if _, ok := s.members[key]; !ok {
			s.members[key] = m
		}
	}
	return result, nil
}

func (s *memStore) DisbandGroupConversation(_ context.Context, groupID uint64, now time.Time) error {
	key := "g:" + strconv.FormatUint(groupID, 10)
	for _, c := range s.convs {
		if c.UniqueKey == key {
			c.Status = model.ConversationDissolved
			c.UpdatedAt = now
		}
	}
	return nil
}

func (s *memStore) UpsertMemberActive(_ context.Context, convID, userID uint64, now time.Time) error {
	tail := now
	if c, ok := s.convs[convID]; ok && !c.LastMessageAt.IsZero() {
		tail = c.LastMessageAt
	}
	key := memberKey2(convID, userID)
	if m, ok := s.members[key]; ok {
		if m.Status != model.MemberActive {
			m.Status = model.MemberActive
			m.LastMessageAt = tail
			m.UpdatedAt = now
		}
		return nil
	}
	s.members[key] = &model.ConversationMember{
		ID: uint64(now.UnixNano()) + userID, ConversationID: convID, UserID: userID,
		Status: model.MemberActive, LastMessageAt: tail, JoinedAt: now, UpdatedAt: now,
	}
	return nil
}

func (s *memStore) ListMemberIDsPage(_ context.Context, convID, cursor uint64, limit int) ([]uint64, error) {
	var ids []uint64
	for _, m := range s.members {
		if m.ConversationID == convID && m.Status == model.MemberActive && m.UserID > cursor {
			ids = append(ids, m.UserID)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	if limit > 0 && len(ids) > limit {
		ids = ids[:limit]
	}
	return ids, nil
}

func (s *memStore) GetMember(_ context.Context, convID, userID uint64) (*model.ConversationMember, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.members[memberKey2(convID, userID)]
	if !ok {
		return nil, model.ErrNotFound
	}
	cp := *m
	return &cp, nil
}

func (s *memStore) LockMember(ctx context.Context, convID, userID uint64) (*model.ConversationMember, error) {
	return s.GetMember(ctx, convID, userID)
}

func (s *memStore) ActiveMemberIDs(_ context.Context, convID uint64) ([]uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []uint64
	for _, m := range s.members {
		if m.ConversationID == convID && m.Status == model.MemberActive {
			ids = append(ids, m.UserID)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids, nil
}

func (s *memStore) UpdateReadSeq(_ context.Context, convID, userID uint64, readSeq int64, now time.Time) (int64, bool, error) {
	m, ok := s.members[memberKey2(convID, userID)]
	if !ok || m.Status != model.MemberActive {
		return 0, false, model.ErrNotFound
	}
	if readSeq <= m.ReadSeq {
		return m.ReadSeq, false, nil
	}
	m.ReadSeq = readSeq
	m.UpdatedAt = now
	return readSeq, true, nil
}

func (s *memStore) UpdatePin(_ context.Context, convID, userID uint64, pinned bool, now time.Time) (*model.ConversationMember, error) {
	m, ok := s.members[memberKey2(convID, userID)]
	if !ok || m.Status != model.MemberActive {
		return nil, model.ErrNotFound
	}
	if pinned {
		m.Pinned, m.PinnedAt = 1, &now
	} else {
		m.Pinned, m.PinnedAt = 0, nil
	}
	m.UpdatedAt = now
	cp := *m
	return &cp, nil
}

func (s *memStore) SetMemberStatus(_ context.Context, convID, userID uint64, status int8, now time.Time) (*model.ConversationMember, error) {
	m, ok := s.members[memberKey2(convID, userID)]
	if !ok {
		return nil, model.ErrNotFound
	}
	m.Status, m.UpdatedAt = status, now
	cp := *m
	return &cp, nil
}

func (s *memStore) ReactivateSingleMembers(_ context.Context, convID uint64, now time.Time) error {
	for _, m := range s.members {
		if m.ConversationID == convID && m.Status == model.MemberLeft {
			m.Status, m.UpdatedAt = model.MemberActive, now
		}
	}
	return nil
}

func (s *memStore) UpdateConversationTail(_ context.Context, id uint64, seq int64, msgID uint64, at time.Time) error {
	c, ok := s.convs[id]
	if !ok {
		return model.ErrNotFound
	}
	c.LastSeq, c.LastMessageID, c.LastMessageAt, c.UpdatedAt = seq, msgID, at, at
	return nil
}

func (s *memStore) InsertMessage(_ context.Context, m *model.Message) error {
	if _, exists := s.msgs[m.ID]; exists {
		return model.ErrDuplicate
	}
	for _, other := range s.msgs {
		if other.ConversationID == m.ConversationID && other.Seq == m.Seq {
			return model.ErrDuplicate
		}
		if other.ConversationID == m.ConversationID && other.SenderID == m.SenderID && other.ClientMsgID == m.ClientMsgID && m.ClientMsgID != "" {
			return model.ErrDuplicate
		}
	}
	cp := *m
	cp.Content = append([]byte(nil), m.Content...)
	s.msgs[m.ID] = &cp
	return nil
}

func (s *memStore) GetMessage(_ context.Context, id uint64) (*model.Message, error) {
	m, ok := s.msgs[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	cp := *m
	cp.Content = append([]byte(nil), m.Content...)
	return &cp, nil
}

func (s *memStore) LockMessage(ctx context.Context, id uint64) (*model.Message, error) {
	return s.GetMessage(ctx, id)
}

func (s *memStore) FindByClientMsgID(_ context.Context, conversationID, senderID uint64, clientMsgID string) (*model.Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.msgs {
		if m.ConversationID == conversationID && m.SenderID == senderID && m.ClientMsgID == clientMsgID {
			cp := *m
			cp.Content = append([]byte(nil), m.Content...)
			return &cp, nil
		}
	}
	return nil, model.ErrNotFound
}

func (s *memStore) MarkMessageRecalled(_ context.Context, id uint64, at time.Time) error {
	m, ok := s.msgs[id]
	if !ok {
		return model.ErrNotFound
	}
	t := at
	m.Status, m.RecalledAt, m.UpdatedAt = model.MessageRecalled, &t, at
	m.Content = []byte(model.RecalledContentJSON)
	return nil
}

func (s *memStore) MarkMessageEdited(_ context.Context, id uint64, content []byte, at time.Time) error {
	m, ok := s.msgs[id]
	if !ok {
		return model.ErrNotFound
	}
	t := at
	m.Content = append([]byte(nil), content...)
	m.EditedAt = &t
	m.UpdatedAt = at
	return nil
}

func (s *memStore) sortedMessages(convID uint64) []*model.Message {
	var out []*model.Message
	for _, m := range s.msgs {
		if m.ConversationID == convID {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out
}

func (s *memStore) ListMessagesBefore(_ context.Context, convID uint64, beforeSeq int64, limit int) ([]model.Message, error) {
	all := s.sortedMessages(convID)
	var out []model.Message
	for i := len(all) - 1; i >= 0 && len(out) < limit; i-- {
		if beforeSeq > 0 && all[i].Seq >= beforeSeq {
			continue
		}
		out = append(out, *all[i])
	}
	return out, nil
}

func (s *memStore) ListMessagesAfter(_ context.Context, convID uint64, afterSeq int64, limit int) ([]model.Message, error) {
	all := s.sortedMessages(convID)
	var out []model.Message
	for _, m := range all {
		if m.Seq > afterSeq && len(out) < limit {
			out = append(out, *m)
		}
	}
	return out, nil
}

func (s *memStore) SingleChatPeers(_ context.Context, userID uint64, convIDs []uint64) (map[uint64]uint64, error) {
	want := make(map[uint64]bool, len(convIDs))
	for _, id := range convIDs {
		want[id] = true
	}
	out := make(map[uint64]uint64, len(convIDs))
	for _, m := range s.members {
		if !want[m.ConversationID] || m.UserID == userID || m.Status != model.MemberActive {
			continue
		}
		if _, ok := out[m.ConversationID]; !ok {
			out[m.ConversationID] = m.UserID
		}
	}
	return out, nil
}

func (s *memStore) ListConversationRows(_ context.Context, userID uint64, offset, limit int) ([]model.ConversationRow, error) {
	var rows []model.ConversationRow
	for _, m := range s.members {
		if m.UserID != userID || m.Status != model.MemberActive {
			continue
		}
		c, ok := s.convs[m.ConversationID]
		if !ok || c.Status != model.ConversationNormal {
			continue
		}
		rows = append(rows, model.ConversationRow{Conversation: *c, ReadSeq: m.ReadSeq, Pinned: m.Pinned, PinnedAt: m.PinnedAt})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Pinned != rows[j].Pinned {
			return rows[i].Pinned > rows[j].Pinned
		}
		if rows[i].Pinned == 1 && !rows[i].PinnedAt.Equal(*rows[j].PinnedAt) {
			return rows[i].PinnedAt.After(*rows[j].PinnedAt)
		}
		if !rows[i].LastMessageAt.Equal(rows[j].LastMessageAt) {
			return rows[i].LastMessageAt.After(rows[j].LastMessageAt)
		}
		return rows[i].ID > rows[j].ID
	})
	if offset >= len(rows) {
		return nil, nil
	}
	end := offset + limit
	if end > len(rows) {
		end = len(rows)
	}
	return rows[offset:end], nil
}

func (s *memStore) EnqueueOutbox(_ context.Context, ev outbox.Event) error {
	s.events = append(s.events, ev)
	return nil
}

// fakeCache implements logic.Cache and records calls.
type fakeCache struct {
	mu      sync.Mutex
	lastSeq map[uint64]int64
	deleted []uint64
	failGet bool
	failSet bool
	failDel bool
}

func newFakeCache() *fakeCache { return &fakeCache{lastSeq: map[uint64]int64{}} }

func (c *fakeCache) GetLastSeq(_ context.Context, id uint64) (int64, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.failGet {
		return 0, false, errors.New("redis down")
	}
	v, ok := c.lastSeq[id]
	return v, ok, nil
}

func (c *fakeCache) SetLastSeq(_ context.Context, id, seq int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.failSet {
		return errors.New("redis set down")
	}
	c.lastSeq[uint64(id)] = seq
	return nil
}

func (c *fakeCache) DelLastSeq(_ context.Context, id uint64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.failDel {
		return errors.New("redis del down")
	}
	delete(c.lastSeq, id)
	c.deleted = append(c.deleted, id)
	return nil
}

func (c *fakeCache) setLastSeq(id, seq int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lastSeq[uint64(id)] = seq
}

type fakeIDs struct{ next int64 }

func (f *fakeIDs) Next() int64 { f.next++; return f.next }

type fakeGroups struct {
	err   error
	calls int
}

func (g *fakeGroups) CheckSendPermission(_ context.Context, _, _ int64) error {
	g.calls++
	return g.err
}

type fakeLeaver struct {
	calls   int
	err     error
	onLeave func()
}

func (l *fakeLeaver) LeaveGroup(_ context.Context, _, _ int64) error {
	l.calls++
	if l.onLeave != nil {
		l.onLeave()
	}
	return l.err
}

type fakeBlocks struct {
	blocked map[[2]int64]bool
	err     error
}

func (b *fakeBlocks) IsBlocked(_ context.Context, a, c int64) (bool, error) {
	if b.err != nil {
		return false, b.err
	}
	return b.blocked[[2]int64{a, c}], nil
}

// fakeUsers implements logic.UserClient backed by a nickname map.
type fakeUsers struct {
	users map[int64]string
	calls int
}

func (u *fakeUsers) GetUser(_ context.Context, req *userpb.GetUserReq) (*userpb.GetUserResp, error) {
	u.calls++
	name, ok := u.users[req.UserID]
	if !ok {
		return &userpb.GetUserResp{}, nil
	}
	return &userpb.GetUserResp{User: &userpb.UserDTO{UserID: req.UserID, Account: "u" + strconv.FormatInt(req.UserID, 10), Nickname: name}}, nil
}

func (u *fakeUsers) GetUsers(ctx context.Context, req *userpb.GetUsersReq) (*userpb.GetUsersResp, error) {
	out := &userpb.GetUsersResp{Users: make([]*userpb.UserDTO, 0, len(req.UserIDs))}
	for _, id := range req.UserIDs {
		resp, err := u.GetUser(ctx, &userpb.GetUserReq{UserID: id})
		if err != nil {
			return nil, err
		}
		if resp.User != nil {
			out.Users = append(out.Users, resp.User)
		}
	}
	return out, nil
}

func baseLimits() logic.Limits {
	return logic.Limits{
		TextMaxLen: 10, HistoryPageSize: 2, HistoryPageMax: 5,
		SyncMaxConvs: 2, SyncMaxPerConv: 2, RecallWindow: 2 * time.Minute, EditWindow: 2 * time.Minute, PageMaxSize: 3,
	}
}

type testClock struct{ t time.Time }

func (c *testClock) Now() time.Time { return c.t }

// IsFileReferenced mirrors the MySQL JSON content lookup (unit tests only).
func (s *memStore) IsFileReferenced(_ context.Context, fileID int64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.msgs {
		if messageRefsFile(m.Content, fileID) {
			return true, nil
		}
	}
	return false, nil
}

// CanAccessFile allows users with an active membership in a conversation that
// contains a message referencing fileID.
func (s *memStore) CanAccessFile(_ context.Context, userID, fileID int64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.msgs {
		if !messageRefsFile(m.Content, fileID) {
			continue
		}
		conv, ok := s.convs[m.ConversationID]
		if !ok || conv.Status != model.ConversationNormal {
			continue
		}
		if mem, ok := s.members[memberKey2(m.ConversationID, uint64(userID))]; ok && mem.Status == model.MemberActive {
			return true, nil
		}
	}
	return false, nil
}

func messageRefsFile(content []byte, fileID int64) bool {
	var obj map[string]json.RawMessage
	if json.Unmarshal(content, &obj) != nil {
		return false
	}
	for _, key := range []string{"fileId", "posterFileId"} {
		if raw, ok := obj[key]; ok {
			var id int64
			if json.Unmarshal(raw, &id) == nil && id == fileID {
				return true
			}
		}
	}
	return false
}

func newService(t *testing.T, mod func(*logic.Options)) (*logic.Service, *memStore, *fakeCache, *testClock) {
	t.Helper()
	st := newMemStore()
	cache := newFakeCache()
	clock := &testClock{t: time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)}
	ids := &fakeIDs{next: 1000}
	opts := logic.Options{
		Store: st, Cache: cache, IDs: ids.Next, Now: clock.Now,
		Limits: baseLimits(), Producer: "conversation",
	}
	if mod != nil {
		mod(&opts)
	}
	svc, err := logic.New(opts)
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	return svc, st, cache, clock
}

// ListChatFiles 返回该用户可读的富媒体消息（内存实现，供单测使用）。
func (s *memStore) ListChatFiles(_ context.Context, userID, conversationID int64, keyword string, beforeID uint64, limit int) ([]model.Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []model.Message
	for _, m := range s.msgs {
		if m.MsgType < model.MsgTypeImage || m.MsgType > model.MsgTypeVideo || m.Status != model.MessageNormal {
			continue
		}
		if conversationID > 0 && m.ConversationID != uint64(conversationID) {
			continue
		}
		if beforeID > 0 && m.ID >= beforeID {
			continue
		}
		mem, ok := s.members[memberKey2(m.ConversationID, uint64(userID))]
		if !ok || mem.Status != model.MemberActive {
			continue
		}
		if keyword != "" {
			var body struct {
				Name string `json:"name"`
			}
			if json.Unmarshal(m.Content, &body) != nil || !strings.Contains(body.Name, keyword) {
				continue
			}
		}
		out = append(out, *m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// InsertFavorite 幂等收藏。
func (s *memStore) InsertFavorite(_ context.Context, fav *model.Favorite) (*model.Favorite, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.favs {
		if existing.UserID == fav.UserID && existing.MessageID == fav.MessageID {
			return existing, nil
		}
	}
	cp := *fav
	cp.Content = append([]byte(nil), fav.Content...)
	s.favs[fav.ID] = &cp
	return &cp, nil
}

// ListFavorites 倒序分页。
func (s *memStore) ListFavorites(_ context.Context, userID uint64, beforeID uint64, limit int) ([]model.Favorite, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []model.Favorite
	for _, f := range s.favs {
		if f.UserID != userID || (beforeID > 0 && f.ID >= beforeID) {
			continue
		}
		out = append(out, *f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// DeleteFavorite 删除自己的收藏。
func (s *memStore) DeleteFavorite(_ context.Context, userID, favoriteID uint64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fav, ok := s.favs[favoriteID]
	if !ok || fav.UserID != userID {
		return false, nil
	}
	delete(s.favs, favoriteID)
	return true, nil
}
