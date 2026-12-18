package fakes

import (
	"context"

	userpb "fim/app/user/rpc/pb"
)

// GatewayUsersSocial holds scripted social RPC responses for GatewayUsers.
type GatewayUsersSocial struct {
	SearchResp   *userpb.SearchUsersResp
	FriendsResp  *userpb.ListFriendsResp
	ApplyResp    *userpb.ApplyFriendResp
	HandleResp   *userpb.HandleFriendRequestResp
	RequestsResp *userpb.ListFriendRequestsResp
	LastSearch   userpb.SearchUsersReq
	LastFriends  userpb.ListFriendsReq
	LastApply    userpb.ApplyFriendReq
	LastHandle   userpb.HandleFriendRequestReq
	LastRequests userpb.ListFriendRequestsReq
	LastCancel   userpb.CancelFriendRequestReq
	LastDelete   userpb.DeleteFriendReq
	LastBlock    userpb.BlockUserReq
	LastUnblock  userpb.UnblockUserReq
}

// SearchUsers delegates to the scripted handler.
func (f *GatewayUsers) SearchUsers(_ context.Context, req *userpb.SearchUsersReq) (*userpb.SearchUsersResp, error) {
	f.mu.Lock()
	f.Social.LastSearch = *req
	resp := f.Social.SearchResp
	f.mu.Unlock()
	if err := f.fail(); err != nil {
		return nil, err
	}
	if resp != nil {
		return resp, nil
	}
	return &userpb.SearchUsersResp{}, nil
}

// ListFriends delegates to the scripted handler.
func (f *GatewayUsers) ListFriends(_ context.Context, req *userpb.ListFriendsReq) (*userpb.ListFriendsResp, error) {
	f.mu.Lock()
	f.Social.LastFriends = *req
	resp := f.Social.FriendsResp
	f.mu.Unlock()
	if err := f.fail(); err != nil {
		return nil, err
	}
	if resp != nil {
		return resp, nil
	}
	return &userpb.ListFriendsResp{}, nil
}

// ApplyFriend delegates to the scripted handler.
func (f *GatewayUsers) ApplyFriend(_ context.Context, req *userpb.ApplyFriendReq) (*userpb.ApplyFriendResp, error) {
	f.mu.Lock()
	f.Social.LastApply = *req
	resp := f.Social.ApplyResp
	f.mu.Unlock()
	if err := f.fail(); err != nil {
		return nil, err
	}
	if resp != nil {
		return resp, nil
	}
	return &userpb.ApplyFriendResp{}, nil
}

// HandleFriendRequest delegates to the scripted handler.
func (f *GatewayUsers) HandleFriendRequest(_ context.Context, req *userpb.HandleFriendRequestReq) (*userpb.HandleFriendRequestResp, error) {
	f.mu.Lock()
	f.Social.LastHandle = *req
	resp := f.Social.HandleResp
	f.mu.Unlock()
	if err := f.fail(); err != nil {
		return nil, err
	}
	if resp != nil {
		return resp, nil
	}
	return &userpb.HandleFriendRequestResp{RequestID: req.RequestID}, nil
}

// ListFriendRequests delegates to the scripted handler.
func (f *GatewayUsers) ListFriendRequests(_ context.Context, req *userpb.ListFriendRequestsReq) (*userpb.ListFriendRequestsResp, error) {
	f.mu.Lock()
	f.Social.LastRequests = *req
	resp := f.Social.RequestsResp
	f.mu.Unlock()
	if err := f.fail(); err != nil {
		return nil, err
	}
	if resp != nil {
		return resp, nil
	}
	return &userpb.ListFriendRequestsResp{}, nil
}

// CancelFriendRequest delegates to the scripted handler.
func (f *GatewayUsers) CancelFriendRequest(ctx context.Context, req *userpb.CancelFriendRequestReq) (*userpb.CancelFriendRequestResp, error) {
	f.mu.Lock()
	f.Social.LastCancel = *req
	f.mu.Unlock()
	if err := f.fail(); err != nil {
		return nil, err
	}
	return &userpb.CancelFriendRequestResp{}, nil
}

// DeleteFriend delegates to the scripted handler.
func (f *GatewayUsers) DeleteFriend(ctx context.Context, req *userpb.DeleteFriendReq) (*userpb.DeleteFriendResp, error) {
	f.mu.Lock()
	f.Social.LastDelete = *req
	f.mu.Unlock()
	if err := f.fail(); err != nil {
		return nil, err
	}
	return &userpb.DeleteFriendResp{}, nil
}

// BlockUser delegates to the scripted handler.
func (f *GatewayUsers) BlockUser(ctx context.Context, req *userpb.BlockUserReq) (*userpb.BlockUserResp, error) {
	f.mu.Lock()
	f.Social.LastBlock = *req
	f.mu.Unlock()
	if err := f.fail(); err != nil {
		return nil, err
	}
	return &userpb.BlockUserResp{}, nil
}

// UnblockUser delegates to the scripted handler.
func (f *GatewayUsers) UnblockUser(ctx context.Context, req *userpb.UnblockUserReq) (*userpb.UnblockUserResp, error) {
	f.mu.Lock()
	f.Social.LastUnblock = *req
	f.mu.Unlock()
	if err := f.fail(); err != nil {
		return nil, err
	}
	return &userpb.UnblockUserResp{}, nil
}
