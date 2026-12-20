// Package client is the typed Log RPC client used by gateway/system.
package client

import (
	"context"
	"time"

	"google.golang.org/grpc"

	"fim/app/log/rpc/pb"
	"fim/pkg/rpcx"
)

// Client calls fim.log.Log over zRPC + JSON codec.
type Client struct{ conn *grpc.ClientConn }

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

// QueryLogs queries stored log events.
func (c *Client) QueryLogs(ctx context.Context, req *pb.QueryLogsReq) (*pb.QueryLogsResp, error) {
	resp := &pb.QueryLogsResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodQueryLogs, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// WriteBatch writes a batch of log items.
func (c *Client) WriteBatch(ctx context.Context, req *pb.WriteBatchReq) (*pb.WriteBatchResp, error) {
	resp := &pb.WriteBatchResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodWriteBatch, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// StatsErrorRate aggregates error rates.
func (c *Client) StatsErrorRate(ctx context.Context, req *pb.StatsErrorRateReq) (*pb.StatsErrorRateResp, error) {
	resp := &pb.StatsErrorRateResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodStatsErrorRate, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}
