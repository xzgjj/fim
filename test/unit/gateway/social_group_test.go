package gateway_test

import (
	"context"
	"net/http"
	"testing"

	grouppb "fim/app/group/rpc/pb"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/errno"
)

// fakeGroupClient implements server.GroupClient with valid empty responses.
type fakeGroupClient struct {
	Err   error
	Calls []string
}

func (f *fakeGroupClient) fail(name string) error {
	f.Calls = append(f.Calls, name)
	return f.Err
}

func (f *fakeGroupClient) CreateGroup(context.Context, *grouppb.CreateGroupReq) (*grouppb.CreateGroupResp, error) {
	return &grouppb.CreateGroupResp{Group: &grouppb.GroupDTO{GroupID: 5}}, f.fail("create")
}
func (f *fakeGroupClient) GetGroup(context.Context, *grouppb.GetGroupReq) (*grouppb.GetGroupResp, error) {
	return &grouppb.GetGroupResp{Group: &grouppb.GroupDTO{GroupID: 5}}, f.fail("get")
}
func (f *fakeGroupClient) UpdateGroup(context.Context, *grouppb.UpdateGroupReq) (*grouppb.UpdateGroupResp, error) {
	return &grouppb.UpdateGroupResp{Group: &grouppb.GroupDTO{GroupID: 5}}, f.fail("update")
}
func (f *fakeGroupClient) SearchGroups(context.Context, *grouppb.SearchGroupsReq) (*grouppb.SearchGroupsResp, error) {
	return &grouppb.SearchGroupsResp{Items: []*grouppb.GroupDTO{{GroupID: 5}}}, f.fail("search")
}
func (f *fakeGroupClient) ListMyGroups(context.Context, *grouppb.ListMyGroupsReq) (*grouppb.ListMyGroupsResp, error) {
	return &grouppb.ListMyGroupsResp{Items: []*grouppb.GroupDTO{{GroupID: 5}}}, f.fail("mine")
}
func (f *fakeGroupClient) ListMembers(context.Context, *grouppb.ListMembersReq) (*grouppb.ListMembersResp, error) {
	return &grouppb.ListMembersResp{Items: []*grouppb.GroupMemberDTO{{UserID: 1}}}, f.fail("members")
}
func (f *fakeGroupClient) InviteMembers(context.Context, *grouppb.InviteMembersReq) (*grouppb.InviteMembersResp, error) {
	return &grouppb.InviteMembersResp{Added: 1}, f.fail("invite")
}
func (f *fakeGroupClient) ApplyJoin(context.Context, *grouppb.ApplyJoinReq) (*grouppb.ApplyJoinResp, error) {
	return &grouppb.ApplyJoinResp{RequestID: 8}, f.fail("apply")
}
func (f *fakeGroupClient) HandleJoinRequest(context.Context, *grouppb.HandleJoinRequestReq) (*grouppb.HandleJoinRequestResp, error) {
	return &grouppb.HandleJoinRequestResp{RequestID: 8, Status: 1}, f.fail("handle")
}
func (f *fakeGroupClient) ListJoinRequests(context.Context, *grouppb.ListJoinRequestsReq) (*grouppb.ListJoinRequestsResp, error) {
	return &grouppb.ListJoinRequestsResp{Items: []*grouppb.JoinRequestDTO{{RequestID: 8}}}, f.fail("joins")
}
func (f *fakeGroupClient) KickMember(context.Context, *grouppb.KickMemberReq) (*grouppb.KickMemberResp, error) {
	return &grouppb.KickMemberResp{}, f.fail("kick")
}
func (f *fakeGroupClient) LeaveGroup(context.Context, *grouppb.LeaveGroupReq) (*grouppb.LeaveGroupResp, error) {
	return &grouppb.LeaveGroupResp{}, f.fail("leave")
}
func (f *fakeGroupClient) SetMemberRole(context.Context, *grouppb.SetMemberRoleReq) (*grouppb.SetMemberRoleResp, error) {
	return &grouppb.SetMemberRoleResp{}, f.fail("role")
}
func (f *fakeGroupClient) MuteMember(context.Context, *grouppb.MuteMemberReq) (*grouppb.MuteMemberResp, error) {
	return &grouppb.MuteMemberResp{}, f.fail("mute")
}
func (f *fakeGroupClient) SetMuteAll(context.Context, *grouppb.SetMuteAllReq) (*grouppb.SetMuteAllResp, error) {
	return &grouppb.SetMuteAllResp{}, f.fail("muteAll")
}
func (f *fakeGroupClient) PublishNotice(context.Context, *grouppb.PublishNoticeReq) (*grouppb.PublishNoticeResp, error) {
	return &grouppb.PublishNoticeResp{Notice: &grouppb.GroupNoticeDTO{Content: "c"}}, f.fail("publish")
}
func (f *fakeGroupClient) UpdateNotice(context.Context, *grouppb.UpdateNoticeReq) (*grouppb.UpdateNoticeResp, error) {
	return &grouppb.UpdateNoticeResp{Notice: &grouppb.GroupNoticeDTO{Content: "c"}}, f.fail("publish")
}
func (f *fakeGroupClient) DeleteNotice(context.Context, *grouppb.DeleteNoticeReq) (*grouppb.DeleteNoticeResp, error) {
	return &grouppb.DeleteNoticeResp{}, f.fail("publish")
}
func (f *fakeGroupClient) ListNotices(context.Context, *grouppb.ListNoticesReq) (*grouppb.ListNoticesResp, error) {
	return &grouppb.ListNoticesResp{Items: []*grouppb.GroupNoticeDTO{{Content: "c"}}}, f.fail("notices")
}
func (f *fakeGroupClient) DisbandGroup(context.Context, *grouppb.DisbandGroupReq) (*grouppb.DisbandGroupResp, error) {
	return &grouppb.DisbandGroupResp{}, f.fail("disband")
}

func TestGatewayFriendAndSearchEndpoints(t *testing.T) {
	h := newGW(t, nil)
	tok := h.token(t, 1, testDevice, 31)
	h.markSession(31)
	auth := bearer(tok)
	h.users.Social.SearchResp = &userpb.SearchUsersResp{Users: []*userpb.PublicUserDTO{{UserID: 2, Account: "b***b"}}}
	h.users.Social.FriendsResp = &userpb.ListFriendsResp{Items: []*userpb.FriendDTO{{UserID: 2, Account: "b***b", BlockedByMe: true}}, HasMore: true}
	h.users.Social.RequestsResp = &userpb.ListFriendRequestsResp{Items: []*userpb.FriendRequestDTO{{RequestID: 9}}}
	h.users.Social.ApplyResp = &userpb.ApplyFriendResp{RequestID: 9}
	h.users.Social.HandleResp = &userpb.HandleFriendRequestResp{RequestID: 9, Status: 1}
	// GetUser used to decorate friend/request views.
	h.users.GetResp = &userpb.GetUserResp{User: &userpb.UserDTO{UserID: 2, Account: "bob", Nickname: "鲍勃"}}

	if env := parseEnv(t, h.do(http.MethodGet, "/api/v1/users/search?q=bob", nil, auth)); env.Code != 0 {
		t.Fatalf("search env=%+v", env)
	}
	if env := parseEnv(t, h.do(http.MethodGet, "/api/v1/users/search", nil, auth)); env.Code != 0 {
		t.Fatalf("search default keyword env=%+v", env)
	}
	friendsEnv := parseEnv(t, h.do(http.MethodGet, "/api/v1/friends?page=1&pageSize=10", nil, auth))
	if friendsEnv.Code != 0 {
		t.Fatalf("friends env=%s", string(friendsEnv.Data))
	}
	if env := parseEnv(t, h.do(http.MethodGet, "/api/v1/friends/requests?type=received", nil, auth)); env.Code != 0 {
		t.Fatalf("requests env=%+v", env)
	}
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/friends/apply", map[string]any{"toUserId": 2, "message": "hi"}, auth)); env.Code != 0 {
		t.Fatalf("apply env=%+v", env)
	}
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/friends/apply", "{bad", auth)); env.Code != int(errno.InvalidParam) {
		t.Fatalf("apply bad body env=%+v", env)
	}
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/friends/requests/9/handle", map[string]any{"action": "accept"}, auth)); env.Code != 0 {
		t.Fatalf("handle env=%+v", env)
	}
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/friends/requests/9/cancel", nil, auth)); env.Code != 0 {
		t.Fatalf("cancel env=%+v", env)
	}
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/friends/requests/abc/cancel", nil, auth)); env.Code != int(errno.InvalidParam) {
		t.Fatalf("cancel bad id env=%+v", env)
	}
	if env := parseEnv(t, h.do(http.MethodDelete, "/api/v1/friends/2", nil, auth)); env.Code != 0 {
		t.Fatalf("delete friend env=%+v", env)
	}
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/users/2/block", nil, auth)); env.Code != 0 {
		t.Fatalf("block env=%+v", env)
	}
	if env := parseEnv(t, h.do(http.MethodDelete, "/api/v1/users/2/block", nil, auth)); env.Code != 0 {
		t.Fatalf("unblock env=%+v", env)
	}
	// RPC business error propagates through the unified envelope.
	h.users.Err = errno.New(errno.BlockedRelation, "blocked")
	if env := parseEnv(t, h.do(http.MethodGet, "/api/v1/friends", nil, auth)); env.Code != int(errno.BlockedRelation) {
		t.Fatalf("friends error env=%+v", env)
	}
	// Unauthorized request is rejected.
	if env := parseEnv(t, h.do(http.MethodGet, "/api/v1/friends", nil, nil)); env.Code != int(errno.Unauthorized) {
		t.Fatalf("friends no token env=%+v", env)
	}
}

func TestGatewayGroupEndpointsSmoke(t *testing.T) {
	h := newGW(t, nil)
	tok := h.token(t, 1, testDevice, 32)
	h.markSession(32)
	auth := bearer(tok)
	cases := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPost, "/api/v1/groups", map[string]any{"name": "g", "memberIds": []int64{2}}},
		{http.MethodGet, "/api/v1/groups/search?q=dev", nil},
		{http.MethodGet, "/api/v1/groups/mine?type=created&page=1&pageSize=10", nil},
		{http.MethodGet, "/api/v1/groups/5", nil},
		{http.MethodPut, "/api/v1/groups/5", map[string]any{"name": "n"}},
		{http.MethodGet, "/api/v1/groups/5/members?keyword=k&page=1&pageSize=10", nil},
		{http.MethodPost, "/api/v1/groups/5/members", map[string]any{"userIds": []int64{2}}},
		{http.MethodDelete, "/api/v1/groups/5/members/2", nil},
		{http.MethodPut, "/api/v1/groups/5/members/2/role", map[string]any{"role": 2}},
		{http.MethodPut, "/api/v1/groups/5/members/2/mute", map[string]any{"muted": true, "minutes": 5}},
		{http.MethodPost, "/api/v1/groups/5/leave", nil},
		{http.MethodPut, "/api/v1/groups/5/mute-all", map[string]any{"enabled": true}},
		{http.MethodPost, "/api/v1/groups/5/join-requests", map[string]any{"message": "hi"}},
		{http.MethodGet, "/api/v1/groups/join-requests?type=received&status=0", nil},
		{http.MethodPost, "/api/v1/groups/join-requests/8/handle", map[string]any{"action": "accept"}},
		{http.MethodGet, "/api/v1/groups/5/notices?page=1&pageSize=10", nil},
		{http.MethodPost, "/api/v1/groups/5/notices", map[string]any{"content": "hello"}},
		{http.MethodPut, "/api/v1/groups/5/notices/7", map[string]any{"content": "edited"}},
		{http.MethodDelete, "/api/v1/groups/5/notices/7", nil},
		{http.MethodDelete, "/api/v1/groups/5", nil},
	}
	for _, tc := range cases {
		env := parseEnv(t, h.do(tc.method, tc.path, tc.body, auth))
		if env.Code != 0 {
			t.Fatalf("%s %s env=%+v", tc.method, tc.path, env)
		}
	}
	if len(h.group.Calls) == 0 {
		t.Fatal("group RPC was not called")
	}
	// Invalid path id and invalid status query are rejected before RPC.
	if env := parseEnv(t, h.do(http.MethodGet, "/api/v1/groups/abc", nil, auth)); env.Code != int(errno.InvalidParam) {
		t.Fatalf("bad group id env=%+v", env)
	}
	if env := parseEnv(t, h.do(http.MethodGet, "/api/v1/groups/join-requests?type=received&status=x", nil, auth)); env.Code != int(errno.InvalidParam) {
		t.Fatalf("bad status env=%+v", env)
	}
	if env := parseEnv(t, h.do(http.MethodPost, "/api/v1/groups", "{bad", auth)); env.Code != int(errno.InvalidParam) {
		t.Fatalf("bad create body env=%+v", env)
	}
	// Business errors propagate uniformly.
	h.group.Err = errno.New(errno.GroupPermissionDenied, "denied")
	if env := parseEnv(t, h.do(http.MethodGet, "/api/v1/groups/5", nil, auth)); env.Code != int(errno.GroupPermissionDenied) {
		t.Fatalf("group error env=%+v", env)
	}
}
