package logic

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"fim/app/auth/rpc/model"
	authpb "fim/app/auth/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/jwtx"
)

// Refresh rotates the refresh token. Presenting a rotated (old) token is treated
// as replay: all sessions of that user+device are revoked and 20002 is returned.
func (s *Service) Refresh(ctx context.Context, req *authpb.RefreshReq) (*authpb.RefreshResp, error) {
	if req == nil || req.RefreshToken == "" || len(req.RefreshToken) > maxRefreshTokenLen {
		return nil, errno.New(errno.InvalidParam, "")
	}
	deviceID, err := validateDeviceID(req.DeviceID)
	if err != nil {
		return nil, err
	}
	if err := validateClientMeta("", req.IP, req.UserAgent); err != nil {
		return nil, err
	}
	req.DeviceID = deviceID
	sid, ok := jwtx.ParseRefreshSessionID(req.RefreshToken)
	if !ok {
		return nil, errno.New(errno.Unauthorized, "")
	}
	sess, err := s.loadRefreshSession(ctx, uint64(sid), req.DeviceID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	if err := s.checkRefreshStatus(ctx, sess, now); err != nil {
		return nil, err
	}
	presented := jwtx.HashToken(req.RefreshToken)
	if presented != sess.RefreshTokenHash {
		return nil, s.handleRefreshReplay(ctx, sess, now)
	}
	return s.rotateAndIssue(ctx, sess, presented, req, now)
}

func (s *Service) loadRefreshSession(ctx context.Context, sid uint64, deviceID string) (*model.Session, error) {
	sess, err := s.opts.Store.SessionByID(ctx, sid)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, errno.New(errno.Unauthorized, "")
		}
		return nil, err
	}
	if sess.DeviceID != deviceID {
		return nil, errno.New(errno.Unauthorized, "")
	}
	return sess, nil
}

func (s *Service) checkRefreshStatus(ctx context.Context, sess *model.Session, now time.Time) error {
	switch sess.Status {
	case model.SessionStatusRevoked:
		_ = s.deleteSessions(ctx, []uint64{sess.ID})
		return errno.New(errno.SessionRevoked, "")
	case model.SessionStatusLogout:
		return errno.New(errno.Unauthorized, "")
	}
	if !now.Before(sess.ExpiresAt) {
		return errno.New(errno.Unauthorized, "")
	}
	return nil
}

func (s *Service) rotateAndIssue(ctx context.Context, sess *model.Session, presented string, req *authpb.RefreshReq, now time.Time) (*authpb.RefreshResp, error) {
	newPlain, newHash, err := jwtx.NewSessionRefresh(int64(sess.ID))
	if err != nil {
		return nil, errno.Wrap(err)
	}
	rotated, err := s.opts.Store.RotateSession(ctx, sess.ID, presented, newHash, now.Add(s.opts.RefreshTokenTTL), now)
	if err != nil {
		return nil, err
	}
	if !rotated {
		// Concurrent rotation or status change: fail closed and revoke the device.
		_ = s.revokeDevice(ctx, sess, now, "refresh_concurrent_failure")
		return nil, errno.New(errno.SessionRevoked, "")
	}
	if err := s.opts.Store.UpdateSessionActivity(ctx, sess.ID, req.IP, req.UserAgent, now); err != nil {
		s.opts.Logger.Warn("refresh: update session activity failed", slog.Any("error", err))
	}
	accessToken, err := jwtx.SignAccess(s.opts.PrivateKey, int64(sess.UserID), sess.DeviceID, int64(sess.ID), s.opts.AccessTokenTTL)
	if err != nil {
		return nil, errno.Wrap(err)
	}
	s.setSessionCache(ctx, sess.ID)
	return &authpb.RefreshResp{
		AccessToken:  accessToken,
		RefreshToken: newPlain,
		ExpiresIn:    int64(s.opts.AccessTokenTTL.Seconds()),
	}, nil
}

func (s *Service) handleRefreshReplay(ctx context.Context, sess *model.Session, now time.Time) error {
	if err := s.revokeDevice(ctx, sess, now, "refresh_replay"); err != nil {
		return err
	}
	return errno.New(errno.SessionRevoked, "")
}

// revokeDevice revokes all active sessions of sess.UserID+sess.DeviceID, writes
// a session.revoked outbox event and synchronously deletes the Redis markers.
func (s *Service) revokeDevice(ctx context.Context, sess *model.Session, now time.Time, reason string) error {
	ev := s.newEvent(ctx, EventTypeSessionRevoked, userKey(sess.UserID), map[string]any{
		"userId":   int64(sess.UserID),
		"deviceId": sess.DeviceID,
		"reason":   reason,
	})
	ids, err := s.opts.Store.RevokeSessionsWithEvent(ctx, sess.UserID, sess.DeviceID, now, ev)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		ids = []uint64{sess.ID}
	}
	return s.deleteSessions(ctx, ids)
}
