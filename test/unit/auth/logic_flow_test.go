package auth_test

import (
	"strings"
	"testing"
	"time"

	"fim/app/auth/rpc/model"
	authpb "fim/app/auth/rpc/pb"
	"fim/pkg/jwtx"
	"fim/test/helpers/fakes"
)

func TestLoginErrorPaths(t *testing.T) {
	h := newHarness(t)
	h.registerAndLogin(t, "alice_01", "dev-a")
	cases := []struct {
		name string
		req  *authpb.LoginReq
		want int
	}{
		{"nil", nil, 10001},
		{"missing device", &authpb.LoginReq{Account: "alice_01", Password: "pass1234"}, 10001},
		{"overlong device", &authpb.LoginReq{Account: "alice_01", Password: "pass1234", DeviceID: strings.Repeat("d", 65)}, 10001},
		{"unknown account", &authpb.LoginReq{Account: "nobody_1", Password: "pass1234", DeviceID: "d"}, 30002},
		{"wrong password", &authpb.LoginReq{Account: "alice_01", Password: "wrong1234", DeviceID: "d"}, 30002},
	}
	for _, c := range cases {
		_, err := h.svc.Login(t.Context(), c.req)
		if errcode(err) != c.want {
			t.Fatalf("%s: code=%d want %d err=%v", c.name, errcode(err), c.want, err)
		}
	}
	acc, _ := h.store.AccountByAccount(t.Context(), "alice_01")
	acc.Status = model.AccountStatusDisabled
	h.store.Accounts[acc.ID] = acc
	if _, err := h.svc.Login(t.Context(), &authpb.LoginReq{Account: "alice_01", Password: "pass1234", DeviceID: "d"}); errcode(err) != 30004 {
		t.Fatalf("banned login code=%d want 30004", errcode(err))
	}
	acc.Status = model.AccountStatusPending
	h.store.Accounts[acc.ID] = acc
	if _, err := h.svc.Login(t.Context(), &authpb.LoginReq{Account: "alice_01", Password: "pass1234", DeviceID: "d"}); errcode(err) != 30002 {
		t.Fatalf("pending login code=%d want 30002", errcode(err))
	}
}

func TestLoginDependencyFailures(t *testing.T) {
	h := newHarness(t)
	h.store.SetError("AccountByAccount", fakes.ErrBoom)
	if _, err := h.svc.Login(t.Context(), &authpb.LoginReq{Account: "alice_01", Password: "pass1234", DeviceID: "d"}); errcode(err) != 80001 {
		t.Fatalf("store error code=%d", errcode(err))
	}
	h.store.SetError("AccountByAccount", nil)
	if _, err := h.svc.Register(t.Context(), &authpb.RegisterReq{Account: "alice_01", Password: "pass1234", Nickname: "a"}); err != nil {
		t.Fatal(err)
	}
	h.store.SetError("ListActiveSessions", fakes.ErrBoom)
	if _, err := h.svc.Login(t.Context(), &authpb.LoginReq{Account: "alice_01", Password: "pass1234", DeviceID: "d"}); errcode(err) != 80001 {
		t.Fatalf("session list error code=%d", errcode(err))
	}
	h.store.SetError("ListActiveSessions", nil)
	h.store.SetError("CreateSessionWithEvent", fakes.ErrBoom)
	if _, err := h.svc.Login(t.Context(), &authpb.LoginReq{Account: "alice_01", Password: "pass1234", DeviceID: "d"}); errcode(err) != 80001 {
		t.Fatalf("session create error code=%d", errcode(err))
	}
	h.store.SetError("CreateSessionWithEvent", nil)
	h.cache.SetErr = fakes.ErrBoom
	h.users.GetErr = fakes.ErrBoom
	resp, err := h.svc.Login(t.Context(), &authpb.LoginReq{Account: "alice_01", Password: "pass1234", DeviceID: "d"})
	if err != nil || resp.User != nil || resp.AccessToken == "" {
		t.Fatalf("cache/profile failure must not fail login: resp=%+v err=%v", resp, err)
	}
}

func TestLoginRejectsDuplicateOnSameDevice(t *testing.T) {
	h := newHarness(t)
	reg, _ := h.registerAndLogin(t, "alice_01", "dev-a")
	// 同账号同设备第二次登录必须被拒绝（30009），且不产生新会话。
	if _, err := h.svc.Login(t.Context(), &authpb.LoginReq{Account: "alice_01", Password: "pass1234", DeviceID: "dev-a"}); errcode(err) != 30009 {
		t.Fatalf("duplicate device login code=%d want 30009", errcode(err))
	}
	if active, _ := h.store.ListActiveSessions(t.Context(), uint64(reg.UserID), *h.now); len(active) != 1 {
		t.Fatalf("active sessions=%d want 1", len(active))
	}
	// 另一台设备允许同时在线（多端登录）。
	if _, err := h.svc.Login(t.Context(), &authpb.LoginReq{Account: "alice_01", Password: "pass1234", DeviceID: "dev-b"}); err != nil {
		t.Fatalf("second device login: %v", err)
	}
	// 退出登录后本设备可再次登录。
	if _, err := h.svc.Logout(t.Context(), &authpb.LogoutReq{UserID: reg.UserID, DeviceID: "dev-a"}); err != nil {
		t.Fatalf("logout: %v", err)
	}
	if _, err := h.svc.Login(t.Context(), &authpb.LoginReq{Account: "alice_01", Password: "pass1234", DeviceID: "dev-a"}); err != nil {
		t.Fatalf("re-login after logout: %v", err)
	}
	// 会话过期后同设备也允许重新登录。
	*h.now = h.now.Add(25 * time.Hour)
	if _, err := h.svc.Login(t.Context(), &authpb.LoginReq{Account: "alice_01", Password: "pass1234", DeviceID: "dev-a"}); err != nil {
		t.Fatalf("re-login after expiry: %v", err)
	}
}

func TestRefreshRotationAndReplayRevokesDevice(t *testing.T) {
	h := newHarness(t)
	_, login := h.registerAndLogin(t, "alice_01", "dev-a")
	rotated, err := h.svc.Refresh(t.Context(), &authpb.RefreshReq{RefreshToken: login.RefreshToken, DeviceID: "dev-a", IP: "2.2.2.2"})
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if rotated.RefreshToken == login.RefreshToken || rotated.AccessToken == "" {
		t.Fatalf("refresh token not rotated: %+v", rotated)
	}
	claims, err := jwtx.ParseAccessWithKey(rotated.AccessToken, &h.key.PublicKey)
	if err != nil || claims.DeviceID != "dev-a" {
		t.Fatalf("new access token invalid: %+v err=%v", claims, err)
	}
	_, err = h.svc.Refresh(t.Context(), &authpb.RefreshReq{RefreshToken: login.RefreshToken, DeviceID: "dev-a"})
	if errcode(err) != 20002 {
		t.Fatalf("replay code=%d want 20002 err=%v", errcode(err), err)
	}
	sessions, _ := h.store.ListActiveSessions(t.Context(), uint64(claims.UserID), *h.now)
	if len(sessions) != 0 {
		t.Fatalf("sessions should be revoked after replay: %+v", sessions)
	}
	if _, ok := h.cache.Sessions[uint64(claims.SessionID)]; ok {
		t.Fatal("cache marker should be deleted after replay")
	}
	last := h.store.Events[len(h.store.Events)-1]
	if last.EventType != "session.revoked" || last.Payload.(map[string]any)["reason"] != "refresh_replay" {
		t.Fatalf("replay event=%+v", last)
	}
	_, err = h.svc.Refresh(t.Context(), &authpb.RefreshReq{RefreshToken: rotated.RefreshToken, DeviceID: "dev-a"})
	if errcode(err) != 20002 {
		t.Fatalf("revoked token code=%d want 20002", errcode(err))
	}
}

func TestRefreshErrorPaths(t *testing.T) {
	h := newHarness(t)
	_, login := h.registerAndLogin(t, "alice_01", "dev-a")
	if _, err := h.svc.Refresh(t.Context(), &authpb.RefreshReq{RefreshToken: "", DeviceID: "dev-a"}); errcode(err) != 10001 {
		t.Fatalf("empty token code=%d", errcode(err))
	}
	if _, err := h.svc.Refresh(t.Context(), &authpb.RefreshReq{RefreshToken: "garbage", DeviceID: "dev-a"}); errcode(err) != 20001 {
		t.Fatalf("malformed token code=%d", errcode(err))
	}
	if _, err := h.svc.Refresh(t.Context(), &authpb.RefreshReq{RefreshToken: "999999.abc", DeviceID: "dev-a"}); errcode(err) != 20001 {
		t.Fatalf("unknown session code=%d", errcode(err))
	}
	if _, err := h.svc.Refresh(t.Context(), &authpb.RefreshReq{RefreshToken: login.RefreshToken, DeviceID: "other-dev"}); errcode(err) != 20001 {
		t.Fatalf("device mismatch code=%d", errcode(err))
	}
	if _, err := h.svc.Refresh(t.Context(), &authpb.RefreshReq{RefreshToken: login.RefreshToken, DeviceID: ""}); errcode(err) != 10001 {
		t.Fatalf("missing device code=%d", errcode(err))
	}
	h.store.SetError("SessionByID", fakes.ErrBoom)
	if _, err := h.svc.Refresh(t.Context(), &authpb.RefreshReq{RefreshToken: login.RefreshToken, DeviceID: "dev-a"}); errcode(err) != 80001 {
		t.Fatalf("store error code=%d", errcode(err))
	}
	h.store.SetError("SessionByID", nil)

	h.store.ForceRotateFail = true
	_, err := h.svc.Refresh(t.Context(), &authpb.RefreshReq{RefreshToken: login.RefreshToken, DeviceID: "dev-a"})
	if errcode(err) != 20002 {
		t.Fatalf("lost rotate race code=%d want 20002", errcode(err))
	}
	h.store.ForceRotateFail = false
	if active, _ := h.store.ListActiveSessions(t.Context(), 1000, *h.now); len(active) != 0 {
		t.Fatalf("lost race should revoke sessions, got %d active", len(active))
	}
}

func TestRefreshExpiredAndLoggedOut(t *testing.T) {
	h := newHarness(t)
	_, login := h.registerAndLogin(t, "alice_01", "dev-a")
	*h.now = h.now.Add(25 * time.Hour)
	if _, err := h.svc.Refresh(t.Context(), &authpb.RefreshReq{RefreshToken: login.RefreshToken, DeviceID: "dev-a"}); errcode(err) != 20001 {
		t.Fatalf("expired refresh code=%d want 20001", errcode(err))
	}
	h2 := newHarness(t)
	_, login2 := h2.registerAndLogin(t, "bob_01", "dev-b")
	if _, err := h2.svc.Logout(t.Context(), &authpb.LogoutReq{UserID: login2.User.UserID, DeviceID: "dev-b"}); err != nil {
		t.Fatalf("logout: %v", err)
	}
	if _, err := h2.svc.Refresh(t.Context(), &authpb.RefreshReq{RefreshToken: login2.RefreshToken, DeviceID: "dev-b"}); errcode(err) != 20001 {
		t.Fatalf("logged-out refresh code=%d want 20001", errcode(err))
	}
}

func TestRefreshRotateStoreError(t *testing.T) {
	h := newHarness(t)
	_, login := h.registerAndLogin(t, "alice_01", "dev-a")
	h.store.SetError("RotateSession", fakes.ErrBoom)
	if _, err := h.svc.Refresh(t.Context(), &authpb.RefreshReq{RefreshToken: login.RefreshToken, DeviceID: "dev-a"}); errcode(err) != 80001 {
		t.Fatalf("rotate error code=%d", errcode(err))
	}
	h.store.SetError("RotateSession", nil)
	h.store.SetError("UpdateSessionActivity", fakes.ErrBoom)
	if _, err := h.svc.Refresh(t.Context(), &authpb.RefreshReq{RefreshToken: login.RefreshToken, DeviceID: "dev-a"}); err != nil {
		t.Fatalf("activity update failure should not fail refresh: %v", err)
	}
}

func TestListSessions(t *testing.T) {
	h := newHarness(t)
	reg, _ := h.registerAndLogin(t, "alice_01", "dev-a")
	if _, err := h.svc.Login(t.Context(), &authpb.LoginReq{Account: "alice_01", Password: "pass1234", DeviceID: "dev-b", DeviceName: "pad"}); err != nil {
		t.Fatal(err)
	}
	list, err := h.svc.ListSessions(t.Context(), &authpb.ListSessionsReq{UserID: reg.UserID, CurrentDeviceID: "dev-a"})
	if err != nil || len(list.Items) != 2 {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	for _, item := range list.Items {
		if item.Current != (item.DeviceID == "dev-a") {
			t.Fatalf("current flag wrong: %+v", item)
		}
	}
	if _, err := h.svc.ListSessions(t.Context(), &authpb.ListSessionsReq{}); errcode(err) != 10001 {
		t.Fatalf("list invalid code=%d", errcode(err))
	}
}

func TestLoginSupersedesSameBrowserFamilySession(t *testing.T) {
	h := newHarness(t)
	ua := "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/120.0.0.0 Safari/537.36"
	if _, err := h.svc.Register(t.Context(), &authpb.RegisterReq{Account: "alice_01", Password: "pass1234", Nickname: "A"}); err != nil {
		t.Fatal(err)
	}
	old, err := h.svc.Login(t.Context(), &authpb.LoginReq{Account: "alice_01", Password: "pass1234", DeviceID: "dev-old", DeviceName: ua})
	if err != nil {
		t.Fatal(err)
	}
	// 新版前端发送稳定标签“Windows · Chrome”，必须与历史原始 UA 归为同一设备族。
	current, err := h.svc.Login(t.Context(), &authpb.LoginReq{Account: "alice_01", Password: "pass1234", DeviceID: "dev-new", DeviceName: "Windows · Chrome"})
	if err != nil {
		t.Fatal(err)
	}
	active, _ := h.store.ListActiveSessions(t.Context(), uint64(current.User.UserID), *h.now)
	if len(active) != 1 || active[0].DeviceID != "dev-new" {
		t.Fatalf("same browser family must keep one session: %+v", active)
	}
	if _, err := h.svc.Refresh(t.Context(), &authpb.RefreshReq{RefreshToken: old.RefreshToken, DeviceID: "dev-old"}); errcode(err) != 20002 {
		t.Fatalf("superseded session refresh code=%d want 20002", errcode(err))
	}
	// A distinct custom device label remains an independent multi-device session.
	if _, err := h.svc.Login(t.Context(), &authpb.LoginReq{Account: "alice_01", Password: "pass1234", DeviceID: "dev-pad", DeviceName: "pad"}); err != nil {
		t.Fatal(err)
	}
	list, err := h.svc.ListSessions(t.Context(), &authpb.ListSessionsReq{UserID: current.User.UserID, CurrentDeviceID: "dev-new"})
	if err != nil || len(list.Items) != 2 {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	for _, item := range list.Items {
		if item.DeviceID == "dev-new" && (item.DeviceName != "Windows · Chrome" || !item.Current) {
			t.Fatalf("browser session should use friendly label: %+v", item)
		}
	}
}

func TestListSessionsCollapsesLegacyDuplicates(t *testing.T) {
	h := newHarness(t)
	reg, _ := h.registerAndLogin(t, "alice_01", "dev-a")
	ua := "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/120.0.0.0 Safari/537.36"
	now := *h.now
	h.store.Sessions[9001] = &model.Session{
		ID: 9001, UserID: uint64(reg.UserID), DeviceID: "legacy-a", DeviceName: ua,
		Status: model.SessionStatusActive, ExpiresAt: now.Add(time.Hour), LastActiveAt: now, CreatedAt: now, UpdatedAt: now,
	}
	h.store.Sessions[9002] = &model.Session{
		ID: 9002, UserID: uint64(reg.UserID), DeviceID: "legacy-b", DeviceName: "Windows · Chrome",
		Status: model.SessionStatusActive, ExpiresAt: now.Add(time.Hour), LastActiveAt: now.Add(-time.Minute), CreatedAt: now, UpdatedAt: now,
	}
	list, err := h.svc.ListSessions(t.Context(), &authpb.ListSessionsReq{UserID: reg.UserID, CurrentDeviceID: "legacy-b"})
	if err != nil || len(list.Items) != 2 {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	var legacy *authpb.SessionItem
	for i := range list.Items {
		if list.Items[i].DeviceID == "legacy-a" || list.Items[i].DeviceID == "legacy-b" {
			legacy = &list.Items[i]
		}
	}
	if legacy == nil || legacy.DeviceID != "legacy-b" || !legacy.Current || legacy.DeviceName != "Windows · Chrome" {
		t.Fatalf("legacy duplicate should keep current session: %+v", legacy)
	}
	if _, ok := h.store.Sessions[9001]; !ok || h.store.Sessions[9001].Status != model.SessionStatusRevoked {
		t.Fatalf("older duplicate should be revoked: %+v", h.store.Sessions[9001])
	}
	active, _ := h.store.ListActiveSessions(t.Context(), uint64(reg.UserID), now)
	if len(active) != 2 { // dev-a (empty deviceName) + legacy-b
		t.Fatalf("active sessions=%d want 2: %+v", len(active), active)
	}
}

func TestLogoutRevokesSessionAndDeletesCache(t *testing.T) {
	h := newHarness(t)
	reg, login := h.registerAndLogin(t, "alice_01", "dev-a")
	claims, _ := jwtx.ParseAccessWithKey(login.AccessToken, &h.key.PublicKey)
	if _, err := h.svc.Logout(t.Context(), &authpb.LogoutReq{UserID: reg.UserID}); errcode(err) != 10001 {
		t.Fatalf("logout invalid code=%d", errcode(err))
	}
	if _, err := h.svc.Logout(t.Context(), &authpb.LogoutReq{UserID: reg.UserID, DeviceID: "dev-a"}); err != nil {
		t.Fatalf("logout: %v", err)
	}
	check, err := h.svc.CheckToken(t.Context(), &authpb.CheckTokenReq{SessionID: claims.SessionID})
	if err != nil || check.Valid {
		t.Fatalf("logged-out session still valid: %+v err=%v", check, err)
	}
	if _, ok := h.cache.Sessions[uint64(claims.SessionID)]; ok {
		t.Fatal("logout did not delete cache marker")
	}
	last := h.store.Events[len(h.store.Events)-1]
	if last.EventType != "user.logout" {
		t.Fatalf("logout event=%+v", last)
	}
}

func TestKickSessionRevokesAndEmitsEvent(t *testing.T) {
	h := newHarness(t)
	reg, _ := h.registerAndLogin(t, "alice_01", "dev-a")
	loginB, err := h.svc.Login(t.Context(), &authpb.LoginReq{Account: "alice_01", Password: "pass1234", DeviceID: "dev-b"})
	if err != nil {
		t.Fatal(err)
	}
	claimsB, _ := jwtx.ParseAccessWithKey(loginB.AccessToken, &h.key.PublicKey)
	if _, err := h.svc.KickSession(t.Context(), &authpb.KickSessionReq{UserID: reg.UserID, TargetDeviceID: "dev-b", Reason: "lost"}); err != nil {
		t.Fatalf("kick: %v", err)
	}
	checkB, _ := h.svc.CheckToken(t.Context(), &authpb.CheckTokenReq{SessionID: claimsB.SessionID})
	if checkB.Valid {
		t.Fatal("kicked session still valid")
	}
	if _, ok := h.cache.Sessions[uint64(claimsB.SessionID)]; ok {
		t.Fatal("kick did not delete cache marker")
	}
	last := h.store.Events[len(h.store.Events)-1]
	payload, _ := last.Payload.(map[string]any)
	if last.EventType != "session.revoked" || payload["reason"] != "lost" {
		t.Fatalf("kick event=%+v", last)
	}
	if _, err := h.svc.KickSession(t.Context(), &authpb.KickSessionReq{UserID: reg.UserID}); errcode(err) != 10001 {
		t.Fatalf("kick invalid code=%d", errcode(err))
	}
	h.store.SetError("RevokeSessionsWithEvent", fakes.ErrBoom)
	if _, err := h.svc.KickSession(t.Context(), &authpb.KickSessionReq{UserID: reg.UserID, TargetDeviceID: "dev-b"}); errcode(err) != 80001 {
		t.Fatalf("kick store error code=%d", errcode(err))
	}
}

func TestLogoutAndKickCacheDeleteFailure(t *testing.T) {
	h := newHarness(t)
	reg, _ := h.registerAndLogin(t, "alice_01", "dev-a")
	h.cache.DeleteErr = fakes.ErrBoom
	if _, err := h.svc.Logout(t.Context(), &authpb.LogoutReq{UserID: reg.UserID, DeviceID: "dev-a"}); errcode(err) != 80001 {
		t.Fatalf("logout cache failure code=%d want 80001", errcode(err))
	}
	h2 := newHarness(t)
	reg2, _ := h2.registerAndLogin(t, "bob_01", "dev-b")
	h2.cache.DeleteErr = fakes.ErrBoom
	if _, err := h2.svc.KickSession(t.Context(), &authpb.KickSessionReq{UserID: reg2.UserID, TargetDeviceID: "dev-b"}); errcode(err) != 80001 {
		t.Fatalf("kick cache failure code=%d want 80001", errcode(err))
	}
}

func TestCreateWsTicket(t *testing.T) {
	h := newHarness(t)
	reg, login := h.registerAndLogin(t, "alice_01", "dev-a")
	claims, _ := jwtx.ParseAccessWithKey(login.AccessToken, &h.key.PublicKey)
	ticket, err := h.svc.CreateWsTicket(t.Context(), &authpb.CreateWsTicketReq{UserID: reg.UserID, DeviceID: "dev-a", SessionID: claims.SessionID})
	if err != nil || ticket.Ticket == "" || ticket.ExpiresIn != 30 {
		t.Fatalf("ticket=%+v err=%v", ticket, err)
	}
	wantValue := "1000:dev-a:" + int64String(claims.SessionID)
	if got := h.cache.Tickets[ticket.Ticket]; got != wantValue {
		t.Fatalf("ticket value=%q want %q", got, wantValue)
	}
	badReqs := []*authpb.CreateWsTicketReq{
		nil,
		{UserID: reg.UserID, DeviceID: "dev-a"},
		{UserID: reg.UserID, SessionID: 1},
		{DeviceID: "dev-a", SessionID: 1},
	}
	for _, req := range badReqs {
		if _, err := h.svc.CreateWsTicket(t.Context(), req); errcode(err) != 10001 {
			t.Fatalf("invalid ticket req %+v code=%d", req, errcode(err))
		}
	}
	h.cache.TicketErr = fakes.ErrBoom
	if _, err := h.svc.CreateWsTicket(t.Context(), &authpb.CreateWsTicketReq{UserID: reg.UserID, DeviceID: "dev-a", SessionID: claims.SessionID}); errcode(err) != 80001 {
		t.Fatalf("ticket cache failure code=%d want 80001", errcode(err))
	}
}

func TestCheckToken(t *testing.T) {
	h := newHarness(t)
	reg, login := h.registerAndLogin(t, "alice_01", "dev-a")
	claims, _ := jwtx.ParseAccessWithKey(login.AccessToken, &h.key.PublicKey)
	check, err := h.svc.CheckToken(t.Context(), &authpb.CheckTokenReq{SessionID: claims.SessionID})
	if err != nil || !check.Valid || check.UserID != reg.UserID || check.DeviceID != "dev-a" || check.ExpiresAt == 0 {
		t.Fatalf("check=%+v err=%v", check, err)
	}
	unknown, err := h.svc.CheckToken(t.Context(), &authpb.CheckTokenReq{SessionID: 987654})
	if err != nil || unknown.Valid {
		t.Fatalf("unknown session valid=%v err=%v", unknown.Valid, err)
	}
	if _, err := h.svc.CheckToken(t.Context(), &authpb.CheckTokenReq{}); errcode(err) != 10001 {
		t.Fatalf("invalid check code=%d", errcode(err))
	}
	h.store.SetError("SessionByID", fakes.ErrBoom)
	if _, err := h.svc.CheckToken(t.Context(), &authpb.CheckTokenReq{SessionID: claims.SessionID}); errcode(err) != 80001 {
		t.Fatalf("check store error code=%d", errcode(err))
	}
	h.store.SetError("SessionByID", nil)
	*h.now = h.now.Add(25 * time.Hour)
	expired, err := h.svc.CheckToken(t.Context(), &authpb.CheckTokenReq{SessionID: claims.SessionID})
	if err != nil || expired.Valid {
		t.Fatalf("expired token still valid: %+v err=%v", expired, err)
	}
}

func TestBanAccount(t *testing.T) {
	h := newHarness(t)
	reg, login := h.registerAndLogin(t, "alice_01", "dev-a")
	claims, _ := jwtx.ParseAccessWithKey(login.AccessToken, &h.key.PublicKey)
	ban, err := h.svc.BanAccount(t.Context(), &authpb.BanAccountReq{UserID: reg.UserID, Status: 1, Reason: "spam"})
	if err != nil || ban.RevokedCount != 1 {
		t.Fatalf("ban=%+v err=%v", ban, err)
	}
	if _, ok := h.cache.Sessions[uint64(claims.SessionID)]; ok {
		t.Fatal("ban did not delete cache marker")
	}
	acc, _ := h.store.AccountByUserID(t.Context(), uint64(reg.UserID))
	if acc.Status != model.AccountStatusDisabled {
		t.Fatalf("account status=%d want disabled", acc.Status)
	}
	last := h.store.Events[len(h.store.Events)-1]
	if last.EventType != "user.banned" || last.Payload.(map[string]any)["reason"] != "spam" {
		t.Fatalf("ban event=%+v", last)
	}
	if _, err := h.svc.Login(t.Context(), &authpb.LoginReq{Account: "alice_01", Password: "pass1234", DeviceID: "dev-a"}); errcode(err) != 30004 {
		t.Fatalf("banned login code=%d want 30004", errcode(err))
	}
}

func TestUnbanAccount(t *testing.T) {
	h := newHarness(t)
	reg, login := h.registerAndLogin(t, "alice_01", "dev-a")
	claims, _ := jwtx.ParseAccessWithKey(login.AccessToken, &h.key.PublicKey)
	if _, err := h.svc.BanAccount(t.Context(), &authpb.BanAccountReq{UserID: reg.UserID, Status: 1}); err != nil {
		t.Fatal(err)
	}
	unban, err := h.svc.BanAccount(t.Context(), &authpb.BanAccountReq{UserID: reg.UserID, Status: 0})
	if err != nil || unban.RevokedCount != 0 {
		t.Fatalf("unban=%+v err=%v", unban, err)
	}
	acc, _ := h.store.AccountByUserID(t.Context(), uint64(reg.UserID))
	if acc.Status != model.AccountStatusActive {
		t.Fatalf("account status=%d want active", acc.Status)
	}
	check, _ := h.svc.CheckToken(t.Context(), &authpb.CheckTokenReq{SessionID: claims.SessionID})
	if check.Valid {
		t.Fatal("unban must not restore old sessions")
	}
}

func TestBanAccountErrors(t *testing.T) {
	h := newHarness(t)
	reg, _ := h.registerAndLogin(t, "alice_01", "dev-a")
	if _, err := h.svc.BanAccount(t.Context(), &authpb.BanAccountReq{UserID: 424242, Status: 0}); errcode(err) != 30001 {
		t.Fatalf("unban missing code=%d want 30001", errcode(err))
	}
	if _, err := h.svc.BanAccount(t.Context(), &authpb.BanAccountReq{UserID: 424242, Status: 1}); errcode(err) != 30001 {
		t.Fatalf("ban missing code=%d want 30001", errcode(err))
	}
	if _, err := h.svc.BanAccount(t.Context(), &authpb.BanAccountReq{UserID: reg.UserID, Status: 7}); errcode(err) != 10001 {
		t.Fatalf("bad status code=%d want 10001", errcode(err))
	}
	h.store.SetError("SetAccountStatusWithEvent", fakes.ErrBoom)
	if _, err := h.svc.BanAccount(t.Context(), &authpb.BanAccountReq{UserID: reg.UserID, Status: 1}); errcode(err) != 80001 {
		t.Fatalf("ban store error code=%d", errcode(err))
	}
	h.store.SetError("SetAccountStatusWithEvent", nil)
	h.store.SetError("SetAccountStatus", fakes.ErrBoom)
	if _, err := h.svc.BanAccount(t.Context(), &authpb.BanAccountReq{UserID: reg.UserID, Status: 0}); errcode(err) != 80001 {
		t.Fatalf("unban store error code=%d", errcode(err))
	}
}

func TestBanCacheDeleteFailure(t *testing.T) {
	h := newHarness(t)
	reg, _ := h.registerAndLogin(t, "alice_01", "dev-a")
	h.cache.DeleteErr = fakes.ErrBoom
	if _, err := h.svc.BanAccount(t.Context(), &authpb.BanAccountReq{UserID: reg.UserID, Status: 1}); errcode(err) != 80001 {
		t.Fatalf("ban cache failure code=%d want 80001", errcode(err))
	}
}

func int64String(v int64) string {
	digits := "0123456789"
	if v == 0 {
		return "0"
	}
	buf := make([]byte, 0, 20)
	for v > 0 {
		buf = append([]byte{digits[v%10]}, buf...)
		v /= 10
	}
	return string(buf)
}

func TestAuthLogicStoreErrorsAndEmptyRevokeFallback(t *testing.T) {
	h := newHarness(t)
	reg, login := h.registerAndLogin(t, "alice_01", "dev-a")
	h.store.SetError("LogoutSessionWithEvent", fakes.ErrBoom)
	if _, err := h.svc.Logout(t.Context(), &authpb.LogoutReq{UserID: reg.UserID, DeviceID: "dev-a"}); errcode(err) != 80001 {
		t.Fatalf("logout store error code=%d", errcode(err))
	}
	h.store.SetError("LogoutSessionWithEvent", nil)
	h.store.SetError("ListActiveSessions", fakes.ErrBoom)
	if _, err := h.svc.ListSessions(t.Context(), &authpb.ListSessionsReq{UserID: reg.UserID}); errcode(err) != 80001 {
		t.Fatalf("list store error code=%d", errcode(err))
	}
	h.store.SetError("ListActiveSessions", nil)
	h.store.SetError("RevokeSessionsWithEvent", fakes.ErrBoom)
	if _, err := h.svc.KickSession(t.Context(), &authpb.KickSessionReq{UserID: reg.UserID, TargetDeviceID: "dev-a"}); errcode(err) != 80001 {
		t.Fatalf("kick store error code=%d", errcode(err))
	}
	h.store.SetError("RevokeSessionsWithEvent", nil)
	// Rotate once, then replay the old token while the store errors to cover the
	// replay-revoke failure path.
	rotated, err := h.svc.Refresh(t.Context(), &authpb.RefreshReq{RefreshToken: login.RefreshToken, DeviceID: "dev-a"})
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	h.store.SetError("RevokeSessionsWithEvent", fakes.ErrBoom)
	if _, err := h.svc.Refresh(t.Context(), &authpb.RefreshReq{RefreshToken: login.RefreshToken, DeviceID: "dev-a"}); err == nil {
		t.Fatal("replay with store error should fail")
	}
	h.store.SetError("RevokeSessionsWithEvent", nil)
	if _, err := h.svc.Refresh(t.Context(), &authpb.RefreshReq{RefreshToken: login.RefreshToken, DeviceID: "dev-a"}); errcode(err) != 20002 {
		t.Fatalf("replay after recovery code=%d err=%v", errcode(err), err)
	}
	if rotated.RefreshToken == "" {
		t.Fatal("first rotation must issue a new token")
	}
}
