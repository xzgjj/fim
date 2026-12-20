package auth_test

import (
	"crypto/rand"
	"crypto/rsa"
	"log/slog"
	"sync"
	"testing"
	"time"

	"fim/app/auth/rpc/logic"
	"fim/app/auth/rpc/model"
	authpb "fim/app/auth/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/jwtx"
	"fim/pkg/validate"
	"fim/test/helpers/fakes"
)

var (
	keyOnce      sync.Once
	sharedRSAKey *rsa.PrivateKey
)

func sharedKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	keyOnce.Do(func() {
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			panic(err)
		}
		sharedRSAKey = k
	})
	return sharedRSAKey
}

type harness struct {
	svc   *logic.Service
	store *fakes.AuthStore
	cache *fakes.MemoryCache
	users *fakes.UserClient
	now   *time.Time
	ids   func() int64
	key   *rsa.PrivateKey
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	key := sharedKey(t)
	now := time.Unix(1700000000, 0)
	validator, err := validate.New(validate.Rules{
		AccountPattern:        `^[a-zA-Z][a-zA-Z0-9_]{2,15}$`,
		AccountMin:            3,
		AccountMax:            16,
		PasswordMin:           8,
		PasswordMax:           32,
		PasswordRequireLetter: true,
		PasswordRequireDigit:  true,
		NicknameMin:           1,
		NicknameMax:           10,
	})
	if err != nil {
		t.Fatalf("validator: %v", err)
	}
	h := &harness{
		store: fakes.NewAuthStore(),
		cache: fakes.NewMemoryCache(),
		users: fakes.NewUserClient(),
		now:   &now,
		ids:   fakes.SeqIDs(1000),
		key:   key,
	}
	svc, err := logic.New(logic.Options{
		Store:           h.store,
		Cache:           h.cache,
		Users:           h.users,
		PrivateKey:      key,
		AccessTokenTTL:  15 * time.Minute,
		RefreshTokenTTL: 24 * time.Hour,
		WSTicketTTL:     30 * time.Second,
		PendingTTL:      10 * time.Minute,
		BcryptCost:      4,
		Producer:        "auth-test",
		SessionCacheTTL: 15 * time.Minute,
		Validator:       validator,
		IDs:             func() int64 { return h.ids() },
		Now:             func() time.Time { return *h.now },
		Logger:          slog.New(slog.NewTextHandler(discard{}, nil)),
	})
	if err != nil {
		t.Fatalf("logic.New: %v", err)
	}
	h.svc = svc
	return h
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

func (h *harness) registerAndLogin(t *testing.T, account, deviceID string) (*authpb.RegisterResp, *authpb.LoginResp) {
	t.Helper()
	reg, err := h.svc.Register(t.Context(), &authpb.RegisterReq{Account: account, Password: "pass1234", Nickname: "nick"})
	if err != nil {
		t.Fatalf("register %s: %v", account, err)
	}
	login, err := h.svc.Login(t.Context(), &authpb.LoginReq{Account: account, Password: "pass1234", DeviceID: deviceID, DeviceName: "phone", IP: "1.1.1.1"})
	if err != nil {
		t.Fatalf("login %s: %v", account, err)
	}
	return reg, login
}

func TestLogicNewRejectsMissingDeps(t *testing.T) {
	if _, err := logic.New(logic.Options{}); err == nil {
		t.Fatal("missing deps should fail")
	}
}

func TestRegisterLoginFlow(t *testing.T) {
	h := newHarness(t)
	reg, err := h.svc.Register(t.Context(), &authpb.RegisterReq{Account: "alice_01", Password: "pass1234", Nickname: "爱丽丝"})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if reg.UserID <= 0 || h.users.CreateCalls != 1 {
		t.Fatalf("unexpected register result: %+v calls=%d", reg, h.users.CreateCalls)
	}
	acc, err := h.store.AccountByUserID(t.Context(), uint64(reg.UserID))
	if err != nil || acc.Status != model.AccountStatusActive || acc.Account != "alice_01" {
		t.Fatalf("account=%+v err=%v", acc, err)
	}
	if acc.PasswordHash == "pass1234" {
		t.Fatal("password stored in plaintext")
	}
}

func TestLoginSuccess(t *testing.T) {
	h := newHarness(t)
	reg, login := h.registerAndLogin(t, "alice_01", "dev-1")
	if login.AccessToken == "" || login.RefreshToken == "" {
		t.Fatalf("tokens missing: %+v", login)
	}
	if login.ExpiresIn != 900 {
		t.Fatalf("expiresIn=%d want 900", login.ExpiresIn)
	}
	if login.User == nil {
		t.Fatal("profile missing on login")
	}
	if login.User.Nickname != "nick" || login.User.UserID != reg.UserID {
		t.Fatalf("unexpected profile: %+v", login.User)
	}
	verifyLoginArtifacts(t, h, login)
}

func verifyLoginArtifacts(t *testing.T, h *harness, login *authpb.LoginResp) {
	t.Helper()
	claims, err := jwtx.ParseAccessWithKey(login.AccessToken, &h.key.PublicKey)
	if err != nil {
		t.Fatalf("parse access: %v", err)
	}
	if claims.UserID != login.User.UserID || claims.DeviceID != "dev-1" || claims.SessionID <= 0 {
		t.Fatalf("claims=%+v", claims)
	}
	if _, ok := h.cache.Sessions[uint64(claims.SessionID)]; !ok {
		t.Fatal("session cache marker not set")
	}
	verifyLoginOutbox(t, h)
	sess, err := h.store.SessionByID(t.Context(), uint64(claims.SessionID))
	if err != nil {
		t.Fatalf("session lookup: %v", err)
	}
	if sess.RefreshTokenHash != jwtx.HashToken(login.RefreshToken) {
		t.Fatal("session refresh hash not stored as hash")
	}
}

func verifyLoginOutbox(t *testing.T, h *harness) {
	t.Helper()
	if len(h.store.Events) != 2 {
		t.Fatalf("outbox events=%d want register+login", len(h.store.Events))
	}
	if h.store.Events[0].EventType != logic.EventTypeUserRegister {
		t.Fatalf("register outbox event=%+v", h.store.Events[0])
	}
	ev := h.store.Events[1]
	if ev.EventType != logic.EventTypeUserLogin || ev.Topic != logic.AuthEventTopic {
		t.Fatalf("outbox event=%+v", ev)
	}
	if ev.Producer != "auth-test" {
		t.Fatalf("producer=%q", ev.Producer)
	}
}

func TestRegisterValidationAndDuplicate(t *testing.T) {
	h := newHarness(t)
	cases := []struct {
		name string
		req  *authpb.RegisterReq
		want int
	}{
		{"nil", nil, 10001},
		{"bad account", &authpb.RegisterReq{Account: "1bad", Password: "pass1234", Nickname: "n"}, 10001},
		{"weak password", &authpb.RegisterReq{Account: "bob_01", Password: "short", Nickname: "n"}, 10001},
		{"empty nickname", &authpb.RegisterReq{Account: "bob_01", Password: "pass1234", Nickname: ""}, 10001},
	}
	for _, c := range cases {
		_, err := h.svc.Register(t.Context(), c.req)
		if errcode(err) != c.want {
			t.Fatalf("%s: code=%d want %d err=%v", c.name, errcode(err), c.want, err)
		}
	}
	if _, err := h.svc.Register(t.Context(), &authpb.RegisterReq{Account: "bob_01", Password: "pass1234", Nickname: "bob"}); err != nil {
		t.Fatalf("register: %v", err)
	}
	_, err := h.svc.Register(t.Context(), &authpb.RegisterReq{Account: "bob_01", Password: "pass1234", Nickname: "bob2"})
	if errcode(err) != 30003 {
		t.Fatalf("duplicate account code=%d want 30003", errcode(err))
	}
}

func TestRegisterFailureCompensation(t *testing.T) {
	h := newHarness(t)
	h.users.CreateErr = fakes.ErrBoom
	_, err := h.svc.Register(t.Context(), &authpb.RegisterReq{Account: "carol", Password: "pass1234", Nickname: "c"})
	if errcode(err) != 80001 {
		t.Fatalf("user create failure code=%d want 80001", errcode(err))
	}
	if len(h.store.Accounts) != 0 {
		t.Fatalf("pending account not compensated: %+v", h.store.Accounts)
	}

	h2 := newHarness(t)
	h2.users.CreateErr = fakes.ErrBoom
	h2.store.SetError("RemovePendingAccount", fakes.ErrBoom)
	_, err = h2.svc.Register(t.Context(), &authpb.RegisterReq{Account: "carol2", Password: "pass1234", Nickname: "c"})
	if errcode(err) != 80001 || len(h2.store.Accounts) != 1 {
		t.Fatalf("compensation failure code=%d accounts=%d", errcode(err), len(h2.store.Accounts))
	}
	h3 := newHarness(t)
	h3.store.SetError("CreateAccount", fakes.ErrBoom)
	if _, err := h3.svc.Register(t.Context(), &authpb.RegisterReq{Account: "dave", Password: "pass1234", Nickname: "d"}); errcode(err) != 80001 {
		t.Fatalf("create account error code=%d", errcode(err))
	}
	h4 := newHarness(t)
	h4.store.SetError("ActivateAccount", fakes.ErrBoom)
	if _, err := h4.svc.Register(t.Context(), &authpb.RegisterReq{Account: "erin", Password: "pass1234", Nickname: "e"}); errcode(err) != 80001 {
		t.Fatalf("activate error code=%d", errcode(err))
	}
}

func TestCleanupPending(t *testing.T) {
	h := newHarness(t)
	old := *h.now
	oldAcc := &model.Account{ID: 1, UserID: 11, Account: "old", Status: model.AccountStatusPending, CreatedAt: old.Add(-20 * time.Minute)}
	newAcc := &model.Account{ID: 2, UserID: 12, Account: "new", Status: model.AccountStatusPending, CreatedAt: old.Add(-time.Minute)}
	activeAcc := &model.Account{ID: 3, UserID: 13, Account: "act", Status: model.AccountStatusActive, CreatedAt: old.Add(-time.Hour)}
	h.store.Accounts[1], h.store.Accounts[2], h.store.Accounts[3] = oldAcc, newAcc, activeAcc
	n, err := h.svc.CleanupPending(t.Context())
	if err != nil || n != 1 {
		t.Fatalf("cleanup n=%d err=%v", n, err)
	}
	if _, ok := h.store.Accounts[1]; ok {
		t.Fatal("stale pending account not deleted")
	}
	if _, ok := h.store.Accounts[2]; !ok {
		t.Fatal("fresh pending account deleted")
	}
	if _, ok := h.store.Accounts[3]; !ok {
		t.Fatal("active account deleted")
	}
	h.store.SetError("ListPendingAccounts", fakes.ErrBoom)
	if _, err := h.svc.CleanupPending(t.Context()); err == nil {
		t.Fatal("store error should propagate")
	}
	h.store.SetError("ListPendingAccounts", nil)
	h.store.Accounts[4] = &model.Account{ID: 4, UserID: 14, Account: "old2", Status: model.AccountStatusPending, CreatedAt: old.Add(-30 * time.Minute)}
	h.store.SetError("DeleteAccounts", fakes.ErrBoom)
	if _, err := h.svc.CleanupPending(t.Context()); err == nil {
		t.Fatal("delete error should propagate")
	}
	h.store.SetError("DeleteAccounts", nil)
	delete(h.store.Accounts, 4)
	if n, err := h.svc.CleanupPending(t.Context()); err != nil {
		t.Fatal(err)
	} else if n != 0 {
		t.Fatalf("nothing to cleanup, got %d", n)
	}
}

func TestCleanupSessions(t *testing.T) {
	h := newHarness(t)
	now := *h.now
	h.store.Sessions[1] = &model.Session{ID: 1, UserID: 1, DeviceID: "expired", Status: model.SessionStatusActive, ExpiresAt: now.Add(-time.Minute), CreatedAt: now}
	h.store.Sessions[2] = &model.Session{ID: 2, UserID: 1, DeviceID: "revoked", Status: model.SessionStatusRevoked, ExpiresAt: now.Add(time.Hour), CreatedAt: now}
	h.store.Sessions[3] = &model.Session{ID: 3, UserID: 1, DeviceID: "logout", Status: model.SessionStatusLogout, ExpiresAt: now.Add(time.Hour), CreatedAt: now}
	h.store.Sessions[4] = &model.Session{ID: 4, UserID: 1, DeviceID: "active", Status: model.SessionStatusActive, ExpiresAt: now.Add(time.Hour), CreatedAt: now}
	n, err := h.svc.CleanupSessions(t.Context())
	if err != nil || n != 3 {
		t.Fatalf("CleanupSessions n=%d err=%v want 3", n, err)
	}
	if _, ok := h.store.Sessions[4]; !ok {
		t.Fatal("active unexpired session deleted")
	}
	if _, ok := h.store.Sessions[1]; ok {
		t.Fatal("expired session kept")
	}
	h.store.SetError("CleanupSessions", fakes.ErrBoom)
	if _, err := h.svc.CleanupSessions(t.Context()); err == nil {
		t.Fatal("CleanupSessions store error should propagate")
	}
	h.store.SetError("CleanupSessions", nil)
	if n, err := h.svc.CleanupSessions(t.Context()); err != nil || n != 0 {
		t.Fatalf("nothing to cleanup n=%d err=%v", n, err)
	}
}

func errcode(err error) int {
	return int(errno.CodeOf(err))
}
