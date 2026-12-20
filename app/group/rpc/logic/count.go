package logic

import (
	"context"
	"log/slog"

	"fim/app/group/rpc/model"
	groupb "fim/app/group/rpc/pb"
	"fim/pkg/errno"
)

// CountGroups returns the total number of non-disbanded, non-deleted groups.
func (s *Service) CountGroups(ctx context.Context, _ *groupb.CountGroupsReq) (*groupb.CountGroupsResp, error) {
	c, ok := s.o.Store.(model.Counter)
	if !ok {
		return &groupb.CountGroupsResp{Total: 0}, nil
	}
	n, err := c.CountGroups(ctx)
	if err != nil {
		s.o.Logger.Error("CountGroups failed", slog.Any("error", err))
		return nil, errno.New(errno.InternalError, "")
	}
	return &groupb.CountGroupsResp{Total: n}, nil
}
