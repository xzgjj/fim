package logic

import (
	"context"
	"strings"

	"fim/app/group/rpc/model"
	groupb "fim/app/group/rpc/pb"
	"fim/pkg/errno"
)

// AdminSetGroupStatus bans (2) or restores (0) a group (spec5-2).
// Admin RPCs are internal-only: caller identity/role is enforced by the
// gateway admin endpoint and network policy, not stored on this request
// (review P2-9, documented in docs/cli.md / README).
func (s *Service) AdminSetGroupStatus(ctx context.Context, req *groupb.AdminSetGroupStatusReq) (*groupb.AdminSetGroupStatusResp, error) {
	if req == nil || req.GroupID <= 0 || (req.Status != int32(model.GroupActive) && req.Status != int32(model.GroupBanned)) {
		return nil, errno.New(errno.InvalidParam, "")
	}
	reason := strings.TrimSpace(req.Reason)
	if len(reason) > 255 {
		return nil, errno.New(errno.InvalidParam, "封禁原因过长")
	}
	var dto *groupb.GroupDTO
	err := s.o.Store.Transaction(ctx, func(tx model.Store) error {
		info, err := tx.LockGroup(ctx, uint64(req.GroupID))
		if err != nil {
			return s.logErr("AdminSetGroupStatus lock", err)
		}
		if info.Status == model.GroupDisbanded {
			return errno.New(errno.GroupDisbanded, "")
		}
		newStatus := int8(req.Status)
		if err := tx.SetGroupStatus(ctx, info.ID, newStatus, reason, s.o.Now()); err != nil {
			return err
		}
		info.Status = newStatus
		info.BanReason = reason
		dto = s.groupDTO(info, 0, 0)
		if newStatus == model.GroupBanned {
			return s.emit(ctx, tx, EventBanned, info, map[string]any{"reason": reason}, nil)
		}
		return s.emit(ctx, tx, EventUnbanned, info, map[string]any{"operatorId": int64(0)}, nil)
	})
	if err != nil {
		return nil, s.logErr("AdminSetGroupStatus", err)
	}
	return &groupb.AdminSetGroupStatusResp{Group: dto}, nil
}

// AdminListGroups lists groups with keyword/status filters.
func (s *Service) AdminListGroups(ctx context.Context, req *groupb.AdminListGroupsReq) (*groupb.AdminListGroupsResp, error) {
	if req == nil {
		return nil, errno.New(errno.InvalidParam, "")
	}
	var status *int8
	if req.Status != nil {
		v := int8(*req.Status)
		if v < model.GroupActive || v > model.GroupBanned {
			return nil, errno.New(errno.InvalidParam, "")
		}
		status = &v
	}
	page, size := s.normalizePage(req.Page, req.PageSize)
	rows, total, err := s.o.Store.ListAdminGroups(ctx, strings.TrimSpace(req.Keyword), status, (page-1)*size, size)
	if err != nil {
		return nil, s.logErr("AdminListGroups", err)
	}
	items := make([]*groupb.GroupDTO, 0, len(rows))
	for i := range rows {
		items = append(items, s.groupDTO(&rows[i], 0, 0))
	}
	return &groupb.AdminListGroupsResp{
		Items: items, Total: total, HasMore: int64((page-1)*size+len(items)) < total,
	}, nil
}
