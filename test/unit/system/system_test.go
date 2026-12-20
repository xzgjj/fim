package system_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	authpb "fim/app/auth/rpc/pb"
	grouppb "fim/app/group/rpc/pb"
	"fim/app/system/rpc/logic"
	"fim/app/system/rpc/model"
	syspb "fim/app/system/rpc/pb"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/adminauth"
	"fim/pkg/errno"
	"fim/pkg/jwtx"
	"fim/pkg/outbox"
)

type fakeStore struct {
	admins        map[string]*model.Admin
	configs       map[string]model.Config
	announcements []*model.Announcement
	nextID        uint64
	stats         map[string]*model.StatDaily
	inc           map[string]int64
	outbox        []outbox.Event
	statErr       error
	updateErr     error
}

func newStore() *fakeStore {
	return &fakeStore{admins: map[string]*model.Admin{}, configs: map[string]model.Config{}, stats: map[string]*model.StatDaily{}, inc: map[string]int64{}, nextID: 1}
}
func (s *fakeStore) AdminByUsername(_ context.Context, username string) (*model.Admin, error) {
	if a, ok := s.admins[username]; ok {
		return a, nil
	}
	return nil, model.ErrNotFound
}
func (s *fakeStore) AdminByID(_ context.Context, id uint64) (*model.Admin, error) {
	for _, a := range s.admins {
		if a.ID == id {
			return a, nil
		}
	}
	return nil, model.ErrNotFound
}
func (s *fakeStore) UpdateAdminLogin(_ context.Context, _ uint64, _ time.Time) error {
	return s.updateErr
}
func (s *fakeStore) UpdateAdminPassword(_ context.Context, id uint64, hash string) error {
	if s.updateErr != nil {
		return s.updateErr
	}
	a, err := s.AdminByID(context.Background(), id)
	if err != nil {
		return err
	}
	a.PasswordHash = hash
	a.MustChangePassword = false
	return nil
}
func (s *fakeStore) ListConfigs(context.Context) ([]model.Config, error) {
	out := make([]model.Config, 0, len(s.configs))
	for _, c := range s.configs {
		out = append(out, c)
	}
	return out, nil
}
func (s *fakeStore) GetConfigs(_ context.Context, keys []string) ([]model.Config, error) {
	out := make([]model.Config, 0, len(keys))
	for _, key := range keys {
		if c, ok := s.configs[key]; ok {
			out = append(out, c)
		}
	}
	return out, nil
}
func (s *fakeStore) SetConfig(_ context.Context, c model.Config) error {
	s.configs[c.Key] = c
	return nil
}
func (s *fakeStore) DeleteConfig(_ context.Context, key string) (bool, error) {
	if _, ok := s.configs[key]; !ok {
		return false, nil
	}
	delete(s.configs, key)
	return true, nil
}
func (s *fakeStore) ListAnnouncements(_ context.Context, offset, limit int) ([]model.Announcement, int64, error) {
	out := make([]model.Announcement, 0)
	for i := len(s.announcements) - 1 - offset; i >= 0 && len(out) < limit; i-- {
		out = append(out, *s.announcements[i])
	}
	return out, int64(len(s.announcements)), nil
}
func (s *fakeStore) GetAnnouncement(_ context.Context, id uint64) (*model.Announcement, error) {
	for _, a := range s.announcements {
		if a.ID == id {
			return a, nil
		}
	}
	return nil, model.ErrNotFound
}
func (s *fakeStore) CreateAnnouncement(_ context.Context, a *model.Announcement) error {
	a.ID = s.nextID
	s.nextID++
	cp := *a
	s.announcements = append(s.announcements, &cp)
	return nil
}
func (s *fakeStore) UpdateAnnouncement(_ context.Context, id uint64, title, content string, now time.Time) error {
	a, err := s.GetAnnouncement(context.Background(), id)
	if err != nil {
		return err
	}
	a.Title, a.Content, a.UpdatedAt = title, content, now
	return nil
}
func (s *fakeStore) SetAnnouncementStatus(_ context.Context, id uint64, status int8, now time.Time) error {
	a, err := s.GetAnnouncement(context.Background(), id)
	if err != nil {
		return err
	}
	a.Status, a.UpdatedAt = status, now
	if status == model.AnnouncementPublished {
		a.PublishedAt = &now
	}
	return nil
}
func (s *fakeStore) DeleteAnnouncement(_ context.Context, id uint64) error {
	for i, a := range s.announcements {
		if a.ID == id {
			s.announcements = append(s.announcements[:i], s.announcements[i+1:]...)
			return nil
		}
	}
	return model.ErrNotFound
}
func (s *fakeStore) ActiveAnnouncements(_ context.Context, limit int) ([]model.Announcement, error) {
	out := make([]model.Announcement, 0)
	for _, a := range s.announcements {
		if a.Status == model.AnnouncementPublished && len(out) < limit {
			out = append(out, *a)
		}
	}
	return out, nil
}
func (s *fakeStore) GetStat(_ context.Context, date string) (*model.StatDaily, error) {
	if r, ok := s.stats[date]; ok {
		return r, nil
	}
	return nil, model.ErrNotFound
}
func (s *fakeStore) StatRange(context.Context, string, string) ([]model.StatDaily, error) {
	return []model.StatDaily{{StatDate: time.Date(2023, 11, 14, 0, 0, 0, 0, time.UTC), NewUserCnt: 2}}, nil
}
func (s *fakeStore) IncrementStat(_ context.Context, _, column string, delta int64) error {
	if s.statErr != nil {
		return s.statErr
	}
	s.inc[column] += delta
	return nil
}
func (s *fakeStore) EnqueueOutbox(_ context.Context, ev outbox.Event) error {
	s.outbox = append(s.outbox, ev)
	return nil
}

type fakeAuth struct{ banCalls int }

func (f *fakeAuth) BanAccount(context.Context, *authpb.BanAccountReq) (*authpb.BanAccountResp, error) {
	f.banCalls++
	return &authpb.BanAccountResp{RevokedCount: 1}, nil
}

type fakeUsers struct {
	total int64
	last  *userpb.AdminSetUserStatusReq
	err   error
}

func (f *fakeUsers) AdminListUsers(context.Context, *userpb.AdminListUsersReq) (*userpb.AdminListUsersResp, error) {
	return &userpb.AdminListUsersResp{Total: f.total}, nil
}
func (f *fakeUsers) AdminSetUserStatus(_ context.Context, req *userpb.AdminSetUserStatusReq) (*userpb.AdminSetUserStatusResp, error) {
	f.last = req
	if f.err != nil {
		return nil, f.err
	}
	return &userpb.AdminSetUserStatusResp{User: &userpb.UserDTO{UserID: req.UserID}}, nil
}
func (f *fakeUsers) CountUsers(context.Context, *userpb.CountUsersReq) (*userpb.CountUsersResp, error) {
	return &userpb.CountUsersResp{Total: f.total}, nil
}

type fakeGroups struct {
	total int64
	err   error
}

func (f *fakeGroups) AdminListGroups(context.Context, *grouppb.AdminListGroupsReq) (*grouppb.AdminListGroupsResp, error) {
	return &grouppb.AdminListGroupsResp{Total: f.total}, nil
}
func (f *fakeGroups) AdminSetGroupStatus(context.Context, *grouppb.AdminSetGroupStatusReq) (*grouppb.AdminSetGroupStatusResp, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &grouppb.AdminSetGroupStatusResp{Group: &grouppb.GroupDTO{GroupID: 9}}, nil
}
func (f *fakeGroups) CountGroups(context.Context, *grouppb.CountGroupsReq) (*grouppb.CountGroupsResp, error) {
	return &grouppb.CountGroupsResp{Total: f.total}, nil
}

type fakeActive struct {
	once map[string]bool
	n    int64
}

func (a *fakeActive) Add(_ context.Context, key, member string) (bool, error) {
	if a.once == nil {
		a.once = map[string]bool{}
	}
	k := key + "|" + member
	if a.once[k] {
		return false, nil
	}
	a.once[k] = true
	return true, nil
}
func (a *fakeActive) Count(context.Context, string) (int64, error) { return a.n, nil }

type fixture struct {
	store  *fakeStore
	auth   *fakeAuth
	users  *fakeUsers
	groups *fakeGroups
	active *fakeActive
	key    *rsa.PrivateKey
	svc    *logic.Service
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{store: newStore(), auth: &fakeAuth{}, users: &fakeUsers{total: 3}, groups: &fakeGroups{total: 2}, active: &fakeActive{}, key: key}
	hash, _ := bcrypt.GenerateFromPassword([]byte("pass123"), bcrypt.MinCost)
	f.store.admins["root"] = &model.Admin{ID: 1, Username: "root", PasswordHash: string(hash), Role: jwtx.AdminRoleSuper}
	svc, err := logic.New(logic.Options{
		Store: f.store, Auth: f.auth, Users: f.users, Groups: f.groups,
		Active: f.active, PrivateKey: key, AdminToken: "tok", AdminTTL: time.Hour,
		Location: time.UTC, Now: func() time.Time { return time.Date(2023, 11, 14, 10, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatal(err)
	}
	f.svc = svc
	return f
}

func adminCtx() context.Context {
	return adminauth.WithIncoming(context.Background(), "tok", 7, adminauth.RoleAdmin)
}

func TestAdminLogin(t *testing.T) {
	f := newFixture(t)
	{
		_, err := f.svc.AdminLogin(context.Background(), &syspb.AdminLoginReq{Username: "root"})
		wantCode(t, err, errno.InvalidParam)
	}
	{
		_, err := f.svc.AdminLogin(context.Background(), &syspb.AdminLoginReq{Username: "nobody", Password: "x"})
		wantCode(t, err, errno.PasswordIncorrect)
	}
	{
		_, err := f.svc.AdminLogin(context.Background(), &syspb.AdminLoginReq{Username: "root", Password: "wrong"})
		wantCode(t, err, errno.PasswordIncorrect)
	}
	resp, err := f.svc.AdminLogin(context.Background(), &syspb.AdminLoginReq{Username: "root", Password: "pass123", IP: "1.2.3.4"})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	claims, err := jwtx.ParseAdminWithKey(resp.Token, &f.key.PublicKey)
	if err != nil || claims.AdminID != 1 || claims.Role != jwtx.AdminRoleSuper {
		t.Fatalf("claims=%+v err=%v", claims, err)
	}
	if len(f.store.outbox) != 1 || f.store.outbox[0].EventType != "admin.operation" || f.store.outbox[0].Topic != "im.log.service" {
		t.Fatalf("audit not enqueued: %+v", f.store.outbox)
	}
	f.store.admins["root"].Status = 1
	{
		_, err := f.svc.AdminLogin(context.Background(), &syspb.AdminLoginReq{Username: "root", Password: "pass123"})
		wantCode(t, err, errno.Forbidden)
	}
}

func TestAdminChangePasswordValidation(t *testing.T) {
	f := newFixture(t)
	f.store.admins["root"].MustChangePassword = true
	ctx := adminauth.WithIncoming(context.Background(), "tok", 1, adminauth.RoleAdmin)
	{
		_, err := f.svc.AdminChangePassword(context.Background(), &syspb.AdminChangePasswordReq{OldPassword: "pass123", NewPassword: "newpass123"})
		wantCode(t, err, errno.Unauthorized)
	}
	cases := []struct {
		name     string
		req      *syspb.AdminChangePasswordReq
		wantCode errno.Code
	}{
		{"nil", nil, errno.InvalidParam},
		{"empty-old", &syspb.AdminChangePasswordReq{NewPassword: "newpass123"}, errno.InvalidParam},
		{"short", &syspb.AdminChangePasswordReq{OldPassword: "pass123", NewPassword: "a1"}, errno.InvalidParam},
		{"no-digit", &syspb.AdminChangePasswordReq{OldPassword: "pass123", NewPassword: "abcdefgh"}, errno.InvalidParam},
		{"no-letter", &syspb.AdminChangePasswordReq{OldPassword: "pass123", NewPassword: "12345678"}, errno.InvalidParam},
		{"same", &syspb.AdminChangePasswordReq{OldPassword: "pass123", NewPassword: "pass123"}, errno.InvalidParam},
		{"wrong-old", &syspb.AdminChangePasswordReq{OldPassword: "bad", NewPassword: "newpass123"}, errno.PasswordIncorrect},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := f.svc.AdminChangePassword(ctx, tc.req)
			wantCode(t, err, tc.wantCode)
		})
	}
	ctxMissing := adminauth.WithIncoming(context.Background(), "tok", 99, adminauth.RoleAdmin)
	_, err := f.svc.AdminChangePassword(ctxMissing, &syspb.AdminChangePasswordReq{OldPassword: "pass123", NewPassword: "newpass123"})
	wantCode(t, err, errno.Unauthorized)
	f.store.admins["root"].Status = 1
	_, err = f.svc.AdminChangePassword(ctx, &syspb.AdminChangePasswordReq{OldPassword: "pass123", NewPassword: "newpass123"})
	wantCode(t, err, errno.Forbidden)
	f.store.admins["root"].Status = 0
	f.store.updateErr = errors.New("db down")
	_, err = f.svc.AdminChangePassword(ctx, &syspb.AdminChangePasswordReq{OldPassword: "pass123", NewPassword: "newpass123"})
	wantCode(t, err, errno.InternalError)
}

func TestAdminLoginMustChangeClaims(t *testing.T) {
	f := newFixture(t)
	f.store.admins["root"].MustChangePassword = true
	login, err := f.svc.AdminLogin(context.Background(), &syspb.AdminLoginReq{Username: "root", Password: "pass123"})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if login.Admin == nil || !login.Admin.MustChangePassword {
		t.Fatalf("login admin=%+v", login.Admin)
	}
	claims, err := jwtx.ParseAdminWithKey(login.Token, &f.key.PublicKey)
	if err != nil || !claims.MustChangePassword {
		t.Fatalf("initial claims=%+v err=%v", claims, err)
	}
}

func TestAdminChangePasswordSuccess(t *testing.T) {
	f := newFixture(t)
	f.store.admins["root"].MustChangePassword = true
	ctx := adminauth.WithIncoming(context.Background(), "tok", 1, adminauth.RoleAdmin)
	resp, err := f.svc.AdminChangePassword(ctx, &syspb.AdminChangePasswordReq{OldPassword: "pass123", NewPassword: "newpass123"})
	if err != nil {
		t.Fatalf("change password: %v", err)
	}
	claims, err := jwtx.ParseAdminWithKey(resp.Token, &f.key.PublicKey)
	if err != nil {
		t.Fatalf("parse token: %v", err)
	}
	if claims.MustChangePassword || claims.AdminID != 1 {
		t.Fatalf("refreshed claims=%+v", claims)
	}
	if resp.Admin == nil || resp.Admin.MustChangePassword || f.store.admins["root"].MustChangePassword {
		t.Fatalf("flag not cleared resp=%+v admin=%+v", resp.Admin, f.store.admins["root"])
	}
	if _, err := f.svc.AdminLogin(context.Background(), &syspb.AdminLoginReq{Username: "root", Password: "pass123"}); err == nil {
		t.Fatal("old password still accepted")
	}
	next, err := f.svc.AdminLogin(context.Background(), &syspb.AdminLoginReq{Username: "root", Password: "newpass123"})
	if err != nil || next.Admin.MustChangePassword {
		t.Fatalf("login with new password resp=%+v err=%v", next, err)
	}
	if !hasAuditAction(f.store.outbox, "admin.change_password") {
		t.Fatalf("change_password audit missing: %+v", f.store.outbox)
	}
}

func hasAuditAction(events []outbox.Event, action string) bool {
	for _, ev := range events {
		if payload, ok := ev.Payload.(map[string]any); ok && payload["action"] == action {
			return true
		}
	}
	return false
}

//nolint:gocyclo
func TestAuthorizationAndUserGroupStatus(t *testing.T) {
	f := newFixture(t)
	{
		_, err := f.svc.AdminListUsers(context.Background(), &syspb.AdminListUsersReq{})
		wantCode(t, err, errno.Unauthorized)
	}
	{
		_, err := f.svc.StatsOverview(adminauth.WithIncoming(context.Background(), "tok", 7, "operator"), &syspb.StatsOverviewReq{})
		wantCode(t, err, errno.Forbidden)
	}
	{
		_, err := f.svc.AdminSetUserStatus(adminCtx(), &syspb.AdminSetUserStatusReq{UserID: 0})
		wantCode(t, err, errno.InvalidParam)
	}
	resp, err := f.svc.AdminSetUserStatus(adminCtx(), &syspb.AdminSetUserStatusReq{UserID: 5, Status: 1, Reason: "spam"})
	if err != nil || resp.User == nil || f.auth.banCalls != 1 || f.users.last == nil || f.users.last.Status != 1 {
		t.Fatalf("set status resp=%+v err=%v", resp, err)
	}
	if len(f.store.outbox) != 1 || f.store.outbox[0].EventType != "admin.operation" {
		t.Fatalf("audit missing: %+v", f.store.outbox)
	}
	f.users.err = errors.New("down")
	if _, err := f.svc.AdminSetUserStatus(adminCtx(), &syspb.AdminSetUserStatusReq{UserID: 5, Status: 0}); err == nil {
		t.Fatal("want downstream error")
	}
	{
		_, err := f.svc.AdminSetGroupStatus(adminCtx(), &syspb.AdminSetGroupStatusReq{GroupID: 9, Status: 1})
		wantCode(t, err, errno.InvalidParam)
	}
	gresp, err := f.svc.AdminSetGroupStatus(adminCtx(), &syspb.AdminSetGroupStatusReq{GroupID: 9, Status: 2, Reason: "bad"})
	if err != nil || gresp.Group == nil {
		t.Fatalf("group status: %v", err)
	}
	f.groups.err = errors.New("down")
	if _, err := f.svc.AdminSetGroupStatus(adminCtx(), &syspb.AdminSetGroupStatusReq{GroupID: 9, Status: 0}); err == nil {
		t.Fatal("want group downstream error")
	}
}

//nolint:gocyclo
func TestStatsAndConsumeRaw(t *testing.T) {
	f := newFixture(t)
	f.store.stats["2023-11-14"] = &model.StatDaily{NewUserCnt: 1, MessageCnt: 10}
	f.active.n = 4
	ov, err := f.svc.StatsOverview(adminCtx(), &syspb.StatsOverviewReq{OnlineConnections: 8})
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if !reflect.DeepEqual(ov, &syspb.StatsOverviewResp{TotalUsers: 3, TotalGroups: 2, TodayNewUsers: 1, TodayMessages: 10, TodayActiveUsers: 4, OnlineConnections: 8}) {
		t.Fatalf("overview=%+v", ov)
	}
	{
		_, err := f.svc.StatsDaily(adminCtx(), &syspb.StatsDailyReq{From: "bad", To: "2023-11-14"})
		wantCode(t, err, errno.InvalidParam)
	}
	{
		_, err := f.svc.StatsDaily(adminCtx(), &syspb.StatsDailyReq{From: "2023-11-15", To: "2023-11-14"})
		wantCode(t, err, errno.InvalidParam)
	}
	daily, err := f.svc.StatsDaily(adminCtx(), &syspb.StatsDailyReq{From: "2023-11-13", To: "2023-11-14"})
	if err != nil || len(daily.Items) != 1 || daily.Items[0].NewUsers != 2 {
		t.Fatalf("daily=%+v err=%v", daily, err)
	}
	events := []string{
		`{"eventId":"e1","eventType":"user.register","occurredAt":1700000000000,"payload":{"userId":11}}`,
		`{"eventId":"e2","eventType":"message.created","occurredAt":1700000000000,"payload":{"senderId":11}}`,
		`{"eventId":"e3","eventType":"message.recalled","occurredAt":1700000000000,"payload":{"userId":12}}`,
		`{"eventId":"e4","eventType":"file.uploaded","occurredAt":1700000000000,"payload":{"userId":12}}`,
		`{"eventId":"e5","eventType":"group.created","occurredAt":1700000000000,"payload":{"userId":13}}`,
		`{"eventId":"e6","eventType":"message.edited","occurredAt":1700000000000,"payload":{"userId":13}}`,
	}
	for _, raw := range events {
		{
			err := f.svc.ConsumeRaw(context.Background(), []byte(raw))
			mustNoErr(t, err)
		}
	}
	wantCounters := map[string]int64{model.StatNewUser: 1, model.StatMessage: 1, model.StatRecall: 1, model.StatFile: 1, model.StatGroup: 1, model.StatActive: 3}
	if !reflect.DeepEqual(f.store.inc, wantCounters) {
		t.Fatalf("counters=%+v", f.store.inc)
	}
	{
		err := f.svc.ConsumeRaw(context.Background(), []byte(`{}`))
		wantCode(t, err, errno.InvalidParam)
	}
	{
		err := f.svc.ConsumeRaw(context.Background(), []byte(`xx`))
		wantCode(t, err, errno.InvalidParam)
	}
}

//nolint:gocyclo
func TestGetConfigsForHotRefresh(t *testing.T) {
	f := newFixture(t)
	ctx := adminauth.WithIncoming(context.Background(), "tok", 1, adminauth.RoleAdmin)
	{
		_, err := f.svc.GetConfigs(context.Background(), &syspb.GetConfigsReq{Keys: []string{"conv.recall_window"}})
		wantCode(t, err, errno.Unauthorized)
	}
	for _, tc := range []struct {
		key   string
		value string
		ok    bool
	}{
		{"conv.recall_window", "3600", true},
		{"conv.recall_window", "0", false},
		{"conv.recall_window", "604801", false},
		{"conv.recall_window", `"1h"`, false},
		{"search.max_results", "50", true},
		{"search.max_results", "101", false},
		{"group.max_member", "500", true},
		{"group.max_member", "10001", false},
		{"presence.hidden", "true", true},
		{"presence.hidden", `"true"`, false},
		{"file.auto_download_max_size", "1048576", true},
		{"file.auto_download_max_size", "-1", false},
	} {
		_, err := f.svc.SetConfig(ctx, &syspb.SetConfigReq{Key: tc.key, Value: json.RawMessage(tc.value)})
		if tc.ok && err != nil {
			t.Fatalf("%s=%s unexpected err=%v", tc.key, tc.value, err)
		}
		if !tc.ok && err == nil {
			t.Fatalf("%s=%s should be rejected", tc.key, tc.value)
		}
	}
	empty, err := f.svc.GetConfigs(ctx, nil)
	if err != nil || len(empty.Items) != 0 {
		t.Fatalf("empty resp=%+v err=%v", empty, err)
	}
	if _, err := f.svc.GetConfigs(ctx, &syspb.GetConfigsReq{Keys: make([]string, 65)}); err == nil {
		t.Fatal("too many keys should be rejected")
	}
	resp, err := f.svc.GetConfigs(ctx, &syspb.GetConfigsReq{Keys: []string{"conv.recall_window", "missing.key", "conv.recall_window"}})
	if err != nil || len(resp.Items) != 1 || resp.Items[0].Key != "conv.recall_window" || string(resp.Items[0].Value) != "3600" {
		t.Fatalf("get resp=%+v err=%v", resp, err)
	}
}

func TestConfigsAndAnnouncements(t *testing.T) {
	f := newFixture(t)
	{
		_, err := f.svc.SetConfig(adminCtx(), &syspb.SetConfigReq{Key: "unknown.key", Value: json.RawMessage(`1`)})
		wantCode(t, err, errno.InvalidParam)
	}
	{
		_, err := f.svc.SetConfig(adminCtx(), &syspb.SetConfigReq{Key: "conv.recall_window", Value: json.RawMessage(`null`)})
		wantCode(t, err, errno.InvalidParam)
	}
	{
		_, err := f.svc.SetConfig(adminCtx(), &syspb.SetConfigReq{Key: "conv.recall_window", Value: json.RawMessage(`7200`)})
		mustNoErr(t, err)
	}
	{
		// AUX-005: DeleteConfig only accepts whitelisted keys.
		_, err := f.svc.DeleteConfig(adminCtx(), &syspb.DeleteConfigReq{Key: "missing"})
		wantCode(t, err, errno.InvalidParam)
	}
	{
		_, err := f.svc.DeleteConfig(adminCtx(), &syspb.DeleteConfigReq{Key: "presence.hidden"})
		wantCode(t, err, errno.ConfigNotFound)
	}
	{
		_, err := f.svc.DeleteConfig(adminCtx(), &syspb.DeleteConfigReq{Key: "conv.recall_window"})
		mustNoErr(t, err)
	}
	{
		_, err := f.svc.CreateAnnouncement(adminCtx(), &syspb.CreateAnnouncementReq{Title: "", Content: "x"})
		wantCode(t, err, errno.InvalidParam)
	}
	created, err := f.svc.CreateAnnouncement(adminCtx(), &syspb.CreateAnnouncementReq{Title: "维护", Content: "今晚维护"})
	if err != nil || created.Item == nil || created.Item.Status != int32(model.AnnouncementDraft) {
		t.Fatalf("create=%+v err=%v", created, err)
	}
	{
		_, err := f.svc.UpdateAnnouncement(adminCtx(), &syspb.UpdateAnnouncementReq{ID: 99, Title: "t", Content: "c"})
		wantCode(t, err, errno.InvalidParam)
	}
	{
		_, err := f.svc.PublishAnnouncement(adminCtx(), &syspb.AnnouncementActionReq{ID: created.Item.ID})
		mustNoErr(t, err)
	}
	active, err := f.svc.ActiveAnnouncements(context.Background(), &syspb.ActiveAnnouncementsReq{})
	if err != nil || len(active.Items) != 1 || active.Items[0].Title != "维护" {
		t.Fatalf("active=%+v err=%v", active, err)
	}
	{
		_, err := f.svc.OfflineAnnouncement(adminCtx(), &syspb.AnnouncementActionReq{ID: created.Item.ID})
		mustNoErr(t, err)
	}
	active, _ = f.svc.ActiveAnnouncements(context.Background(), &syspb.ActiveAnnouncementsReq{})
	if len(active.Items) != 0 {
		t.Fatalf("offline still active: %+v", active.Items)
	}
	{
		_, err := f.svc.DeleteAnnouncement(adminCtx(), &syspb.AnnouncementActionReq{ID: created.Item.ID})
		mustNoErr(t, err)
	}
	{
		_, err := f.svc.ListAnnouncements(adminCtx(), &syspb.ListAnnouncementsReq{Page: 1, PageSize: 10})
		mustNoErr(t, err)
	}
}

func wantCode(t *testing.T, err error, code errno.Code) {
	t.Helper()
	if errno.CodeOf(err) != code {
		t.Fatalf("want code %d got %v", code, errno.CodeOf(err))
	}
}

func mustNoErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
