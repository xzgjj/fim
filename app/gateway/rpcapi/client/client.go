// Package client dials peer gateways for the internal PushRPC.
package client

import (
	"context"
	"time"

	"google.golang.org/grpc"

	"fim/app/gateway/rpcapi"
	"fim/pkg/rpcx"
)

// Client calls fim.gateway.PushRPC over zRPC.
type Client struct {
	conn *grpc.ClientConn
}

// New dials one peer endpoint.
func New(endpoint string, timeout time.Duration) (*Client, error) {
	conn, _, err := rpcx.Dial([]string{endpoint}, timeout)
	if err != nil {
		return nil, err
	}
	return &Client{conn: conn}, nil
}

// Close closes the underlying connection.
func (c *Client) Close() error { return c.conn.Close() }

// Push delivers one frame to a connection owned by the peer.
func (c *Client) Push(ctx context.Context, req *rpcapi.PushReq) (*rpcapi.PushResp, error) {
	resp := &rpcapi.PushResp{}
	if err := rpcx.Call(ctx, c.conn, rpcapi.MethodPush, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// Kick sends a kick frame and closes the target connection on the peer.
func (c *Client) Kick(ctx context.Context, req *rpcapi.KickReq) (*rpcapi.KickResp, error) {
	resp := &rpcapi.KickResp{}
	if err := rpcx.Call(ctx, c.conn, rpcapi.MethodKick, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// OnlineCount returns local connection counts on the peer.
func (c *Client) OnlineCount(ctx context.Context, req *rpcapi.OnlineCountReq) (*rpcapi.OnlineCountResp, error) {
	resp := &rpcapi.OnlineCountResp{}
	if err := rpcx.Call(ctx, c.conn, rpcapi.MethodOnlineCount, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}
