// Package rpcapi defines the internal gateway-to-gateway push RPC contract
// (spec2-2 2.4).
package rpcapi

import (
	"context"

	"google.golang.org/grpc"

	"fim/pkg/rpcx"
)

// RPC method paths.
const (
	MethodPush        = "/fim.gateway.PushRPC/Push"
	MethodKick        = "/fim.gateway.PushRPC/Kick"
	MethodOnlineCount = "/fim.gateway.PushRPC/OnlineCount"
)

// PushReq asks the owning gateway to deliver one pre-encoded frame to a conn.
type PushReq struct {
	UserID   int64  `json:"userId"`
	DeviceID string `json:"deviceId"`
	ConnID   string `json:"connId"`
	Frame    []byte `json:"frame"`
}

// PushResp reports whether the frame entered the connection queue.
type PushResp struct {
	rpcx.Base
	Delivered bool `json:"delivered"`
}

// RespBase implements rpcx.Envelope.
func (r *PushResp) RespBase() *rpcx.Base { return &r.Base }

// KickReq asks the owning gateway to send kick{reason} and close a connection.
type KickReq struct {
	UserID   int64  `json:"userId"`
	DeviceID string `json:"deviceId,omitempty"`
	Reason   string `json:"reason"`
}

// KickResp is empty on success.
type KickResp struct {
	rpcx.Base
}

// RespBase implements rpcx.Envelope.
func (r *KickResp) RespBase() *rpcx.Base { return &r.Base }

// OnlineCountReq asks for local connection statistics.
type OnlineCountReq struct{}

// OnlineCountResp reports local connection/user counts.
type OnlineCountResp struct {
	rpcx.Base
	Connections int `json:"connections"`
	Users       int `json:"users"`
}

// RespBase implements rpcx.Envelope.
func (r *OnlineCountResp) RespBase() *rpcx.Base { return &r.Base }

// PushRPCServer is the implementation interface of fim.gateway.PushRPC.
type PushRPCServer interface {
	Push(ctx context.Context, req *PushReq) (*PushResp, error)
	Kick(ctx context.Context, req *KickReq) (*KickResp, error)
	OnlineCount(ctx context.Context, req *OnlineCountReq) (*OnlineCountResp, error)
}

// RegisterPushRPCServer registers srv on the gRPC server.
func RegisterPushRPCServer(s grpc.ServiceRegistrar, srv PushRPCServer) {
	s.RegisterService(&PushRPCServiceDesc, srv)
}

// PushRPCServiceDesc is the hand-written grpc.ServiceDesc.
var PushRPCServiceDesc = grpc.ServiceDesc{
	ServiceName: "fim.gateway.PushRPC",
	HandlerType: (*PushRPCServer)(nil),
	Methods: []grpc.MethodDesc{
		{MethodName: "Push", Handler: rpcx.UnaryHandler(newPushResp, PushRPCServer.Push)},
		{MethodName: "Kick", Handler: rpcx.UnaryHandler(newKickResp, PushRPCServer.Kick)},
		{MethodName: "OnlineCount", Handler: rpcx.UnaryHandler(newOnlineResp, PushRPCServer.OnlineCount)},
	},
	Streams:  []grpc.StreamDesc{},
	Metadata: "app/gateway/gateway_push.proto",
}

func newPushResp() *PushResp          { return &PushResp{} }
func newKickResp() *KickResp          { return &KickResp{} }
func newOnlineResp() *OnlineCountResp { return &OnlineCountResp{} }
