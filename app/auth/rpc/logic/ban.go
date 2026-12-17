package logic

import (
	"context"
	"errors"

	"fim/app/auth/rpc/model"
	authpb "fim/app/auth/rpc/pb"
	"fim/pkg/errno"
)

// BanAccount handles status=1 (ban: disable account, revoke all sessions, write
// user.banned atomically) and status=0 (unban: restore account status only,
// old sessions stay revoked).
func (s *Service) BanAccount(ctx context.Context, req *authpb.BanAccountReq) (*authpb.BanAccountResp, error) {
	if req == nil || req.UserID <= 0 || (req.Status != 0 && req.Status != 1) {
		return nil, errno.New(errno.InvalidParam, "")
	}
	now := s.now()
	if req.Status == 0 {
		if err := s.opts.Store.SetAccountStatus(ctx, uint64(req.UserID), model.AccountStatusActive, now); err != nil {
			return nil, mapNotFound(err)
		}
		return &authpb.BanAccountResp{RevokedCount: 0}, nil
	}
	ev := s.newEvent(ctx, EventTypeUserBanned, userKey(uint64(req.UserID)), map[string]any{
		"userId": req.UserID,
		"reason": req.Reason,
	})
	ids, err := s.opts.Store.SetAccountStatusWithEvent(ctx, uint64(req.UserID), model.AccountStatusDisabled, now, ev)
	if err != nil {
		return nil, mapNotFound(err)
	}
	if err := s.deleteSessions(ctx, ids); err != nil {
		return nil, err
	}
	return &authpb.BanAccountResp{RevokedCount: int32(len(ids))}, nil
}

func mapNotFound(err error) error {
	if errors.Is(err, model.ErrNotFound) {
		return errno.New(errno.UserNotFound, "")
	}
	return err
}
