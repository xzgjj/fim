package user_test

import (
	"path/filepath"
	"testing"
	"time"

	usercfg "fim/app/user/rpc/config"
	"fim/app/user/rpc/logic"
	"fim/app/user/rpc/model"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/errno"
	"fim/test/helpers/fakes"
)

type harness struct {
	svc   *logic.Service
	store *fakes.UserStore
	now   *time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	store := fakes.NewUserStore()
	now := time.Unix(1700000000, 0)
	svc, err := logic.New(logic.Options{
		Store:        store,
		AdminToken:   "test-admin-token",
		NicknameMin:  1,
		NicknameMax:  20,
		SignatureMax: 100,
		Now:          func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("logic.New: %v", err)
	}
	return &harness{svc: svc, store: store, now: &now}
}

func code(err error) int {
	return int(errno.FromError(err).Code)
}

func ptr[T any](v T) *T { return &v }

func TestCreateUserSuccessAndIdempotent(t *testing.T) {
	h := newHarness(t)
	resp, err := h.svc.CreateUser(t.Context(), &userpb.CreateUserReq{UserID: 10, Account: "alice", Nickname: "爱丽丝"})
	if err != nil || resp == nil {
		t.Fatalf("create: resp=%+v err=%v", resp, err)
	}
	got, _ := h.store.Get(t.Context(), 10)
	if got.Nickname != "爱丽丝" || got.Status != model.StatusNormal || got.CreatedAt != *h.now {
		t.Fatalf("stored=%+v", got)
	}
	// Same userId again returns success without overwriting the profile.
	if _, err := h.svc.CreateUser(t.Context(), &userpb.CreateUserReq{UserID: 10, Account: "other", Nickname: "改名"}); err != nil {
		t.Fatalf("idempotent create failed: %v", err)
	}
	again, _ := h.store.Get(t.Context(), 10)
	if again.Nickname != "爱丽丝" {
		t.Fatalf("idempotent create modified profile: %+v", again)
	}
}

func TestCreateUserAccountExists(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.CreateUser(t.Context(), &userpb.CreateUserReq{UserID: 10, Account: "alice", Nickname: "a"}); err != nil {
		t.Fatal(err)
	}
	_, err := h.svc.CreateUser(t.Context(), &userpb.CreateUserReq{UserID: 11, Account: "alice", Nickname: "b"})
	if code(err) != int(errno.AccountExists) {
		t.Fatalf("duplicate account code=%d want 30003", code(err))
	}
}

func TestCreateUserValidation(t *testing.T) {
	h := newHarness(t)
	bad := []*userpb.CreateUserReq{
		nil,
		{UserID: 0, Account: "a", Nickname: "n"},
		{UserID: 1, Account: "  ", Nickname: "n"},
		{UserID: 1, Account: "a", Nickname: ""},
		{UserID: 1, Account: "a", Nickname: "这是一个超过二十个字符长度的非常非常非常长的昵称"},
	}
	for _, req := range bad {
		if _, err := h.svc.CreateUser(t.Context(), req); code(err) != int(errno.InvalidParam) {
			t.Fatalf("req=%+v code=%d want 10001", req, code(err))
		}
	}
}

func TestCreateUserStoreErrors(t *testing.T) {
	h := newHarness(t)
	h.store.SetError("Get", fakes.ErrBoom)
	if _, err := h.svc.CreateUser(t.Context(), &userpb.CreateUserReq{UserID: 1, Account: "a", Nickname: "n"}); code(err) != int(errno.InternalError) {
		t.Fatalf("lookup error code=%d", code(err))
	}
	h.store.SetError("Get", nil)
	h.store.SetError("Create", fakes.ErrBoom)
	if _, err := h.svc.CreateUser(t.Context(), &userpb.CreateUserReq{UserID: 1, Account: "a", Nickname: "n"}); code(err) != int(errno.InternalError) {
		t.Fatalf("insert error code=%d", code(err))
	}
	h.store.SetError("Create", nil)
	// Duplicate insert for the same userId is treated as idempotent success.
	if _, err := h.svc.CreateUser(t.Context(), &userpb.CreateUserReq{UserID: 5, Account: "race", Nickname: "n"}); err != nil {
		t.Fatal(err)
	}
	h.store.SetError("Create", model.ErrDuplicate)
	if _, err := h.svc.CreateUser(t.Context(), &userpb.CreateUserReq{UserID: 5, Account: "race", Nickname: "n"}); err != nil {
		t.Fatalf("same-id duplicate should be idempotent: %v", err)
	}
	if _, err := h.svc.CreateUser(t.Context(), &userpb.CreateUserReq{UserID: 6, Account: "race", Nickname: "n"}); code(err) != int(errno.AccountExists) {
		t.Fatalf("race duplicate code=%d want 30003", code(err))
	}
}

func TestGetUser(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.CreateUser(t.Context(), &userpb.CreateUserReq{UserID: 10, Account: "alice", Nickname: "爱丽丝"}); err != nil {
		t.Fatal(err)
	}
	resp, err := h.svc.GetUser(t.Context(), &userpb.GetUserReq{UserID: 10})
	if err != nil || resp.User == nil || resp.User.Account != "alice" || resp.User.CreatedAt != h.now.UnixMilli() {
		t.Fatalf("get resp=%+v err=%v", resp, err)
	}
	if _, err := h.svc.GetUser(t.Context(), &userpb.GetUserReq{UserID: 99}); code(err) != int(errno.UserNotFound) {
		t.Fatalf("missing user code=%d want 30001", code(err))
	}
	if _, err := h.svc.GetUser(t.Context(), &userpb.GetUserReq{}); code(err) != int(errno.InvalidParam) {
		t.Fatalf("invalid id code=%d", code(err))
	}
	h.store.SetError("Get", fakes.ErrBoom)
	if _, err := h.svc.GetUser(t.Context(), &userpb.GetUserReq{UserID: 10}); code(err) != int(errno.InternalError) {
		t.Fatalf("store error code=%d", code(err))
	}
}

func TestUpdateUser(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.CreateUser(t.Context(), &userpb.CreateUserReq{UserID: 10, Account: "alice", Nickname: "爱丽丝"}); err != nil {
		t.Fatal(err)
	}
	resp, err := h.svc.UpdateUser(t.Context(), &userpb.UpdateUserReq{
		UserID: 10, Nickname: ptr("新名字"), Signature: ptr("hello"), AvatarFileID: ptr(int64(7)), Gender: ptr(int32(2)),
	})
	if err != nil || resp.User == nil {
		t.Fatalf("update resp=%+v err=%v", resp, err)
	}
	u := resp.User
	if u.Nickname != "新名字" || u.Signature != "hello" || u.AvatarFileID != 7 || u.Gender != 2 {
		t.Fatalf("updated dto=%+v", u)
	}
	// Empty patch returns the current profile unchanged.
	empty, err := h.svc.UpdateUser(t.Context(), &userpb.UpdateUserReq{UserID: 10})
	if err != nil || empty.User == nil || empty.User.Nickname != "新名字" {
		t.Fatalf("empty patch resp=%+v err=%v", empty, err)
	}
}

func TestUpdateUserErrors(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.CreateUser(t.Context(), &userpb.CreateUserReq{UserID: 10, Account: "alice", Nickname: "爱丽丝"}); err != nil {
		t.Fatal(err)
	}
	badReqs := []*userpb.UpdateUserReq{
		nil,
		{UserID: 0},
		{UserID: 10, Nickname: ptr("")},
		{UserID: 10, Signature: ptr(repeatRunes("x", 101))},
		{UserID: 10, AvatarFileID: ptr(int64(-1))},
		{UserID: 10, Gender: ptr(int32(3))},
		{UserID: 10, Gender: ptr(int32(-1))},
	}
	for _, req := range badReqs {
		if _, err := h.svc.UpdateUser(t.Context(), req); code(err) != int(errno.InvalidParam) {
			t.Fatalf("req=%+v code=%d want 10001", req, code(err))
		}
	}
	if _, err := h.svc.UpdateUser(t.Context(), &userpb.UpdateUserReq{UserID: 99, Nickname: ptr("x")}); code(err) != int(errno.UserNotFound) {
		t.Fatalf("missing user code=%d want 30001", code(err))
	}
	h.store.SetError("Update", fakes.ErrBoom)
	if _, err := h.svc.UpdateUser(t.Context(), &userpb.UpdateUserReq{UserID: 10, Nickname: ptr("x")}); code(err) != int(errno.InternalError) {
		t.Fatalf("store error code=%d", code(err))
	}
}

func repeatRunes(s string, n int) string {
	out := make([]byte, 0, n*len(s))
	for i := 0; i < n; i++ {
		out = append(out, s...)
	}
	return string(out)
}

func TestNewRejectsBadOptions(t *testing.T) {
	if _, err := logic.New(logic.Options{}); err == nil {
		t.Fatal("nil store must fail")
	}
	store := fakes.NewUserStore()
	if _, err := logic.New(logic.Options{Store: store}); err == nil {
		t.Fatal("zero nickname bounds must fail")
	}
	base := logic.Options{Store: store, NicknameMin: 1, NicknameMax: 10, SignatureMax: 10}
	base.SignatureMax = 0
	if _, err := logic.New(base); err == nil {
		t.Fatal("zero signature max must fail")
	}
}

func TestUserConfig(t *testing.T) {
	path := filepath.Join("..", "..", "..", "configs", "user.yaml")
	cfg, err := usercfg.Load(path)
	if err != nil {
		t.Fatalf("load user.yaml: %v", err)
	}
	if err := cfg.Check(); err == nil {
		t.Fatal("config without env DSN must fail Check")
	}
	cfg.ApplyEnv(func(k string) string {
		if k == "FIM_DB_DSN" {
			return "u:p@tcp(127.0.0.1:3306)/fim_user"
		}
		return ""
	})
	if err := cfg.Check(); err != nil {
		t.Fatalf("check with env: %v", err)
	}
	bad := cfg
	bad.ListenOn = ""
	if err := bad.Check(); err == nil {
		t.Fatal("empty listenOn must fail")
	}
	noAdmin := cfg
	noAdmin.Admin.Token = ""
	if err := noAdmin.Check(); err == nil {
		t.Fatal("empty admin token must fail")
	}
}
