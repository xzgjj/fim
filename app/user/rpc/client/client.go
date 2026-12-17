// Package client is the typed User RPC client used by auth (and tests).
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

// ListFriendIDs returns accepted friend ids of a user.
func (c *Client) ListFriendIDs(ctx context.Context, req *pb.ListFriendIDsReq) (*pb.ListFriendIDsResp, error) {
	resp := &pb.ListFriendIDsResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodListFriendIDs, req, resp); err != nil {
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
