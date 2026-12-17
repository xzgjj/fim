package gateway_test

import (
	"net/http"
	"testing"

	authpb "fim/app/auth/rpc/pb"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/errno"
)

func seedAuthHarness(t *testing.T) *gwHarness {
	h := newGW(t, nil)
	h.auth.Err = errno.New(errno.InternalError, "")
	return h
}

func TestAuthLoginEndpointPaths(t *testing.T) {
	h := seedAuthHarness(t)
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/auth/login", "{bad", nil)); env.Code != int(errno.InvalidParam) {
		t.Fatalf("login decode env=%+v", env)
	}
	body := map[string]any{"account": "a", "password": "p", "deviceId": "d"}
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/auth/login", body, withDevice("other"))); env.Code != int(errno.InvalidParam) {
		t.Fatalf("login device env=%+v", env)
	}
	h.auth.Err = errno.New(errno.RateLimited, "downstream")
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/auth/login", body, withDevice("d"))); env.Code != int(errno.RateLimited) {
		t.Fatalf("login business env=%+v", env)
	}
	h.auth.Err = nil
	h.auth.LoginResp = &authpb.LoginResp{AccessToken: "a", RefreshToken: "r", ExpiresIn: 60, User: &authpb.UserInfo{UserID: 1, Account: "acc", Nickname: "n"}}
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/auth/login", body, withDevice("d"))); env.Code != 0 {
		t.Fatalf("login success env=%+v", env)
	}
	h.auth.LoginResp = nil
	body2 := map[string]any{"account": "b", "password": "p", "deviceId": "d"}
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/auth/login", body2, withDevice("d"))); env.Code != 0 {
		t.Fatalf("login nil user env=%+v", env)
	}
}

func TestAuthRefreshEndpointPaths(t *testing.T) {
	h := seedAuthHarness(t)
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/auth/refresh", "{bad", nil)); env.Code != int(errno.InvalidParam) {
		t.Fatalf("refresh decode env=%+v", env)
	}
	body := map[string]any{"refreshToken": "r", "deviceId": "d"}
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/auth/refresh", body, nil)); env.Code != int(errno.InvalidParam) {
		t.Fatalf("refresh device env=%+v", env)
	}
	h.auth.Err = nil
	h.auth.RefreshResp = &authpb.RefreshResp{AccessToken: "a2", RefreshToken: "r2", ExpiresIn: 60}
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/auth/refresh", body, withDevice("d"))); env.Code != 0 {
		t.Fatalf("refresh success env=%+v", env)
	}
	h.auth.Err = errno.New(errno.InternalError, "")
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/auth/refresh", body, withDevice("d"))); env.Code != int(errno.InternalError) {
		t.Fatalf("refresh internal env=%+v", env)
	}
}

func TestAuthProtectedEndpointPaths(t *testing.T) {
	h := seedAuthHarness(t)
	tok := h.token(t, 1, testDevice, 10)
	h.markSession(10)
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/auth/logout", nil, bearer(tok))); env.Code != int(errno.InternalError) {
		t.Fatalf("logout internal env=%+v", env)
	}
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/auth/ws-ticket", nil, withDevice(testDevice, bearer(tok)))); env.Code != int(errno.InternalError) {
		t.Fatalf("ws-ticket internal env=%+v", env)
	}
	if env := parseEnv(t, h.do(http.MethodGet, "/api/v1/auth/sessions", nil, bearer(tok))); env.Code != int(errno.InternalError) {
		t.Fatalf("list sessions internal env=%+v", env)
	}
	if env := parseEnv(t, h.do(http.MethodDelete, "/api/v1/auth/sessions/dev-2", nil, bearer(tok))); env.Code != int(errno.InternalError) {
		t.Fatalf("kick internal env=%+v", env)
	}
	h.auth.Err = nil
	h.auth.ListResp = &authpb.ListSessionsResp{Items: []authpb.SessionItem{{DeviceID: testDevice}}}
	h.auth.TicketResp = &authpb.CreateWsTicketResp{Ticket: "t", ExpiresIn: 30}
	if env := parseEnv(t, h.do(http.MethodGet, "/api/v1/auth/sessions", nil, bearer(tok))); env.Code != 0 {
		t.Fatalf("list sessions env=%+v", env)
	}
	if env := parseEnv(t, h.do(http.MethodDelete, "/api/v1/auth/sessions/dev-2", nil, bearer(tok))); env.Code != 0 {
		t.Fatalf("kick env=%+v", env)
	}
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/auth/ws-ticket", nil, withDevice(testDevice, bearer(tok)))); env.Code != 0 {
		t.Fatalf("ws-ticket success env=%+v", env)
	}
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/auth/logout", nil, bearer(tok))); env.Code != 0 {
		t.Fatalf("logout success env=%+v", env)
	}
}

func TestAuthMismatchAndBusinessErrorPaths(t *testing.T) {
	h := seedAuthHarness(t)
	h.auth.Err = nil
	tok := h.token(t, 1, testDevice, 11)
	h.markSession(11)
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/auth/ws-ticket", nil, withDevice("wrong", bearer(tok)))); env.Code != int(errno.Unauthorized) {
		t.Fatalf("ws-ticket mismatch env=%+v", env)
	}
	h.auth.Err = errno.New(errno.RateLimited, "slow")
	if env := parseEnv(t, h.do(http.MethodDelete, "/api/v1/auth/sessions/dev-2", nil, bearer(tok))); env.Code != int(errno.RateLimited) {
		t.Fatalf("kick business env=%+v", env)
	}
}

func TestUserEndpointErrorAndEdgePaths(t *testing.T) {
	h := newGW(t, nil)
	tok := h.token(t, 2, testDevice, 20)
	h.markSession(20)
	h.users.Err = errno.New(errno.UserNotFound, "missing")
	if env := parseEnv(t, h.do(http.MethodGet, "/api/v1/users/me", nil, bearer(tok))); env.Code != int(errno.UserNotFound) {
		t.Fatalf("get me business env=%+v", env)
	}
	if env := parseEnv(t, h.do(http.MethodGet, "/api/v1/users/99", nil, bearer(tok))); env.Code != int(errno.UserNotFound) {
		t.Fatalf("get user business env=%+v", env)
	}
	if env := parseEnv(t, h.do(http.MethodGet, "/api/v1/users/abc", nil, bearer(tok))); env.Code != int(errno.InvalidParam) {
		t.Fatalf("get user invalid id env=%+v", env)
	}
	if env := parseEnv(t, h.do(http.MethodPut, "/api/v1/users/me", "{bad", bearer(tok))); env.Code != int(errno.InvalidParam) {
		t.Fatalf("update me decode env=%+v", env)
	}
	h.users.Err = errno.New(errno.InternalError, "down")
	if env := parseEnv(t, h.do(http.MethodPut, "/api/v1/users/me", map[string]any{"nickname": "n"}, bearer(tok))); env.Code != int(errno.InternalError) {
		t.Fatalf("update me internal env=%+v", env)
	}
	h.users.Err = nil
	h.users.GetResp = &userpb.GetUserResp{User: &userpb.UserDTO{UserID: 2, Account: "u"}}
	if env := parseEnv(t, h.do(http.MethodGet, "/api/v1/users/me", nil, bearer(tok))); env.Code != 0 {
		t.Fatalf("get me success env=%+v", env)
	}
	h.users.UpdateResp = &userpb.UpdateUserResp{User: &userpb.UserDTO{UserID: 2, Account: "u"}}
	if env := parseEnv(t, h.do(http.MethodPut, "/api/v1/users/me", map[string]any{"fileId": 5}, bearer(tok))); env.Code != 0 {
		t.Fatalf("update me success env=%+v", env)
	}
}
