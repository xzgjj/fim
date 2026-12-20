package logic

import (
	"context"

	"fim/app/user/rpc/model"
	userpb "fim/app/user/rpc/pb"
)

// CountUsers returns the total number of active (non-deleted) user profiles.
func (s *Service) CountUsers(ctx context.Context, _ *userpb.CountUsersReq) (*userpb.CountUsersResp, error) {
	c, ok := s.opts.Store.(model.Counter)
	if !ok {
		return &userpb.CountUsersResp{Total: 0}, nil
	}
	n, err := c.CountUsers(ctx)
	if err != nil {
		s.opts.Logger.Error("CountUsers failed", slogAny(err))
		return nil, errnoInternal()
	}
	return &userpb.CountUsersResp{Total: n}, nil
}
