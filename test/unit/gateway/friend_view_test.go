package gateway_test

import (
	"net/http"
	"strings"
	"testing"

	userpb "fim/app/user/rpc/pb"
)

func TestGatewayFriendsBlockedByMeFlag(t *testing.T) {
	h := newGW(t, nil)
	tok := h.token(t, 1, testDevice, 33)
	h.markSession(33)
	h.users.Social.FriendsResp = &userpb.ListFriendsResp{Items: []*userpb.FriendDTO{
		{UserID: 2, Account: "b***b", Nickname: "Bob", BlockedByMe: true},
	}}
	env := parseEnv(t, h.do(http.MethodGet, "/api/v1/friends?page=1&pageSize=10", nil, bearer(tok)))
	if env.Code != 0 || !strings.Contains(string(env.Data), `"blockedByMe":true`) {
		t.Fatalf("friends blocked env=%+v", env)
	}
}
