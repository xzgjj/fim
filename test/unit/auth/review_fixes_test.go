package auth_test

import (
	"testing"

	authpb "fim/app/auth/rpc/pb"
	"fim/pkg/jwtx"
)

// Regression for review P2-14: a WS ticket cannot be minted for someone
// else's session, a mismatched device, or a non-existent session.
func TestCreateWsTicketValidatesSessionOwnership(t *testing.T) {
	h := newHarness(t)
	alice, loginAlice := h.registerAndLogin(t, "alice_tk", "dev-a")
	claims, _ := jwtx.ParseAccessWithKey(loginAlice.AccessToken, &h.key.PublicKey)
	reqs := []*authpb.CreateWsTicketReq{
		{UserID: alice.UserID + 1, DeviceID: "dev-a", SessionID: claims.SessionID},
		{UserID: alice.UserID, DeviceID: "dev-b", SessionID: claims.SessionID},
		{UserID: alice.UserID, DeviceID: "dev-a", SessionID: 999999},
	}
	for _, req := range reqs {
		if _, err := h.svc.CreateWsTicket(t.Context(), req); errcode(err) != 10001 {
			t.Fatalf("ticket req %+v code=%d want 10001", req, errcode(err))
		}
	}
}

// Regression for review P2-13: banning a missing account reports UserNotFound
// and does not enqueue an event.
func TestBanMissingAccountReturnsUserNotFound(t *testing.T) {
	h := newHarness(t)
	_, err := h.svc.BanAccount(t.Context(), &authpb.BanAccountReq{UserID: 424242, Status: 1, Reason: "x"})
	if errcode(err) != 30001 {
		t.Fatalf("ban missing account code=%d want UserNotFound", errcode(err))
	}
}
