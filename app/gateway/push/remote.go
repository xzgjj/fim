package push

import (
	"context"

	"fim/app/gateway/rpcapi"
	"fim/pkg/errno"
)

// RemoteServer implements rpcapi.PushRPCServer on the owning gateway.
type RemoteServer struct {
	Hub LocalHub
}

// Push delivers an encoded frame to a local connection.
func (s *RemoteServer) Push(_ context.Context, req *rpcapi.PushReq) (*rpcapi.PushResp, error) {
	if req == nil || req.UserID <= 0 || req.DeviceID == "" || len(req.Frame) == 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	err := s.Hub.LocalDeliverChecked(req.UserID, req.DeviceID, req.ConnID, req.Frame)
	return &rpcapi.PushResp{Delivered: err == nil}, nil
}

// Kick sends kick{reason} and closes matching local connections.
func (s *RemoteServer) Kick(_ context.Context, req *rpcapi.KickReq) (*rpcapi.KickResp, error) {
	if req == nil || req.UserID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	s.Hub.Kick(req.UserID, req.DeviceID, req.Reason)
	return &rpcapi.KickResp{}, nil
}

// OnlineCount reports local connection and user counts.
func (s *RemoteServer) OnlineCount(_ context.Context, _ *rpcapi.OnlineCountReq) (*rpcapi.OnlineCountResp, error) {
	return &rpcapi.OnlineCountResp{Connections: s.Hub.ConnCount(), Users: s.Hub.UserCount()}, nil
}
