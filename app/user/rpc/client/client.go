// Package client is the typed User RPC client used by auth/gateway/services.
package client

import (
	"context"
	"time"

	"google.golang.org/grpc"

	"fim/app/user/rpc/pb"
	"fim/pkg/rpcx"
)

// Client calls fim.user.User over go-zero zRPC + JSON codec.
type Client struct {
	conn *grpc.ClientConn
}

// New dials the direct endpoints.
func New(endpoints []string, timeout time.Duration) (*Client, error) {
	conn, _, err := rpcx.Dial(endpoints, timeout)
	if err != nil {
		return nil, err
	}
	return &Client{conn: conn}, nil
}

// Close closes the underlying connection.
func (c *Client) Close() error { return c.conn.Close() }

// CountUsers returns the total number of active user profiles.
func (c *Client) CountUsers(ctx context.Context, req *pb.CountUsersReq) (*pb.CountUsersResp, error) {
	resp := &pb.CountUsersResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodCountUsers, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// CreateUser creates the user profile for a new account (idempotent by userId).
func (c *Client) CreateUser(ctx context.Context, req *pb.CreateUserReq) (*pb.CreateUserResp, error) {
	resp := &pb.CreateUserResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodCreateUser, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// GetUser fetches one user profile.
func (c *Client) GetUser(ctx context.Context, req *pb.GetUserReq) (*pb.GetUserResp, error) {
	resp := &pb.GetUserResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodGetUser, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// GetUsers batch-loads profiles.
func (c *Client) GetUsers(ctx context.Context, req *pb.GetUsersReq) (*pb.GetUsersResp, error) {
	resp := &pb.GetUsersResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodGetUsers, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// UpdateUser updates optional profile fields.
func (c *Client) UpdateUser(ctx context.Context, req *pb.UpdateUserReq) (*pb.UpdateUserResp, error) {
	resp := &pb.UpdateUserResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodUpdateUser, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// SearchUsers searches visible users.
func (c *Client) SearchUsers(ctx context.Context, req *pb.SearchUsersReq) (*pb.SearchUsersResp, error) {
	resp := &pb.SearchUsersResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodSearchUsers, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// ListFriendIDs returns accepted friend ids of a user.
func (c *Client) ListFriendIDs(ctx context.Context, req *pb.ListFriendIDsReq) (*pb.ListFriendIDsResp, error) {
	resp := &pb.ListFriendIDsResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodListFriendIDs, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// ApplyFriend sends a friend request.
func (c *Client) ApplyFriend(ctx context.Context, req *pb.ApplyFriendReq) (*pb.ApplyFriendResp, error) {
	resp := &pb.ApplyFriendResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodApplyFriend, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// HandleFriendRequest accepts or rejects a request.
func (c *Client) HandleFriendRequest(ctx context.Context, req *pb.HandleFriendRequestReq) (*pb.HandleFriendRequestResp, error) {
	resp := &pb.HandleFriendRequestResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodHandleFriendRequest, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// ListFriendRequests lists received or sent requests.
func (c *Client) ListFriendRequests(ctx context.Context, req *pb.ListFriendRequestsReq) (*pb.ListFriendRequestsResp, error) {
	resp := &pb.ListFriendRequestsResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodListFriendRequests, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// CancelFriendRequest withdraws a sent pending request.
func (c *Client) CancelFriendRequest(ctx context.Context, req *pb.CancelFriendRequestReq) (*pb.CancelFriendRequestResp, error) {
	resp := &pb.CancelFriendRequestResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodCancelFriendRequest, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// DeleteFriend removes a friendship.
func (c *Client) DeleteFriend(ctx context.Context, req *pb.DeleteFriendReq) (*pb.DeleteFriendResp, error) {
	resp := &pb.DeleteFriendResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodDeleteFriend, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// ListFriends pages friends.
func (c *Client) ListFriends(ctx context.Context, req *pb.ListFriendsReq) (*pb.ListFriendsResp, error) {
	resp := &pb.ListFriendsResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodListFriends, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// BlockUser blocks a user.
func (c *Client) BlockUser(ctx context.Context, req *pb.BlockUserReq) (*pb.BlockUserResp, error) {
	resp := &pb.BlockUserResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodBlockUser, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// UnblockUser removes a block.
func (c *Client) UnblockUser(ctx context.Context, req *pb.UnblockUserReq) (*pb.UnblockUserResp, error) {
	resp := &pb.UnblockUserResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodUnblockUser, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// IsBlocked checks a block relation in either direction.
func (c *Client) IsBlocked(ctx context.Context, req *pb.IsBlockedReq) (*pb.IsBlockedResp, error) {
	resp := &pb.IsBlockedResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodIsBlocked, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// IsBlockedBatch checks block relations against many targets in one RPC.
func (c *Client) IsBlockedBatch(ctx context.Context, req *pb.IsBlockedBatchReq) (*pb.IsBlockedBatchResp, error) {
	resp := &pb.IsBlockedBatchResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodIsBlockedBatch, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// IsFriend checks the accepted friend relation in O(1) (single indexed query).
func (c *Client) IsFriend(ctx context.Context, req *pb.IsFriendReq) (*pb.IsFriendResp, error) {
	resp := &pb.IsFriendResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodIsFriend, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// AdminSetUserStatus sets the ban status of a profile.
func (c *Client) AdminSetUserStatus(ctx context.Context, req *pb.AdminSetUserStatusReq) (*pb.AdminSetUserStatusResp, error) {
	resp := &pb.AdminSetUserStatusResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodAdminSetUserStatus, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// AdminListUsers lists profiles for admin filters.
func (c *Client) AdminListUsers(ctx context.Context, req *pb.AdminListUsersReq) (*pb.AdminListUsersResp, error) {
	resp := &pb.AdminListUsersResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodAdminListUsers, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}
