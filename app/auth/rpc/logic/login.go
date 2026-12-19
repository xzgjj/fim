package logic

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"fim/app/auth/rpc/model"
	authpb "fim/app/auth/rpc/pb"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/jwtx"
)

// maxDeviceIDLen bounds device ids accepted from clients (schema column size).
const maxDeviceIDLen = 64

// Login verifies credentials, creates a session + outbox event atomically and
// returns an RS256 access token plus a session-bound refresh token.
func (s *Service) Login(ctx context.Context, req *authpb.LoginReq) (*authpb.LoginResp, error) {
	if req == nil || req.DeviceID == "" || utf8.RuneCountInString(req.DeviceID) > maxDeviceIDLen {
		return nil, errno.New(errno.InvalidParam, "设备标识不合法")
	}
	acc, err := s.opts.Store.AccountByAccount(ctx, req.Account)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			_ = bcrypt.CompareHashAndPassword(s.dummyHash, []byte(req.Password))
			return nil, errno.New(errno.PasswordIncorrect, "")
		}
		return nil, err
	}
	if bcrypt.CompareHashAndPassword([]byte(acc.PasswordHash), []byte(req.Password)) != nil {
		return nil, errno.New(errno.PasswordIncorrect, "")
	}
	if acc.Status == model.AccountStatusDisabled {
		return nil, errno.New(errno.UserBanned, "")
	}
	if acc.Status != model.AccountStatusActive {
		return nil, errno.New(errno.PasswordIncorrect, "")
	}
	now := s.now()
	if err := s.supersedeDuplicateSessions(ctx, acc.UserID, req.DeviceID, req.DeviceName, now); err != nil {
		return nil, err
	}
	sessionID := uint64(s.opts.IDs())
	refreshPlain, refreshHash, err := jwtx.NewSessionRefresh(int64(sessionID))
	if err != nil {
		return nil, errno.Wrap(err)
	}
	accessToken, err := jwtx.SignAccess(s.opts.PrivateKey, userIDInt64(acc.UserID), req.DeviceID, int64(sessionID), s.opts.AccessTokenTTL)
	if err != nil {
		return nil, errno.Wrap(err)
	}
	sess := &model.Session{
		ID:               sessionID,
		UserID:           acc.UserID,
		DeviceID:         req.DeviceID,
		DeviceName:       req.DeviceName,
		IP:               req.IP,
		UserAgent:        req.UserAgent,
		RefreshTokenHash: refreshHash,
		ExpiresAt:        now.Add(s.opts.RefreshTokenTTL),
		Status:           model.SessionStatusActive,
		LastActiveAt:     now,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	ev := s.newEvent(ctx, EventTypeUserLogin, userKey(acc.UserID), map[string]any{
		"userId":    userIDInt64(acc.UserID),
		"deviceId":  req.DeviceID,
		"sessionId": int64(sessionID),
		"ip":        req.IP,
	})
	if err := s.opts.Store.CreateSessionWithEvent(ctx, sess, ev); err != nil {
		if errors.Is(err, model.ErrSessionActive) {
			return nil, errno.New(errno.SessionAlreadyActive, "")
		}
		return nil, err
	}
	s.setSessionCache(ctx, sessionID)
	return &authpb.LoginResp{
		AccessToken:  accessToken,
		RefreshToken: refreshPlain,
		ExpiresIn:    int64(s.opts.AccessTokenTTL.Seconds()),
		User:         s.fetchUserInfo(ctx, acc),
	}, nil
}

func (s *Service) fetchUserInfo(ctx context.Context, acc *model.Account) *authpb.UserInfo {
	resp, err := s.opts.Users.GetUser(ctx, &userpb.GetUserReq{UserID: userIDInt64(acc.UserID)})
	if err != nil || resp == nil || resp.User == nil {
		s.opts.Logger.Warn("login: fetch user profile failed, returning tokens only",
			slog.String("userId", strconv.FormatUint(acc.UserID, 10)), slog.Any("error", err))
		return nil
	}
	u := resp.User
	return &authpb.UserInfo{
		UserID:       u.UserID,
		Account:      u.Account,
		Nickname:     u.Nickname,
		AvatarFileID: u.AvatarFileID,
		Signature:    u.Signature,
		Gender:       u.Gender,
	}
}
