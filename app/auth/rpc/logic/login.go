package logic

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"fim/app/auth/rpc/model"
	authpb "fim/app/auth/rpc/pb"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/jwtx"
)

// Input bounds derived from schema columns; oversized metadata from clients is
// rejected instead of being silently truncated by MySQL (BIZ-008).
const (
	maxDeviceIDLen   = 64
	maxDeviceNameLen = 128
	maxIPLen         = 64
	maxUserAgentLen  = 512
	maxPasswordLen   = 128
	// maxRefreshTokenLen bounds malformed refresh tokens before hashing/lookup.
	maxRefreshTokenLen = 512
)

func validateDeviceID(deviceID string) (string, error) {
	id := strings.TrimSpace(deviceID)
	if id == "" || utf8.RuneCountInString(id) > maxDeviceIDLen {
		return "", errno.New(errno.InvalidParam, "设备标识不合法")
	}
	return id, nil
}

func validateClientMeta(deviceName, ip, userAgent string) error {
	if utf8.RuneCountInString(deviceName) > maxDeviceNameLen {
		return errno.New(errno.InvalidParam, "设备名称过长")
	}
	if len(ip) > maxIPLen || len(userAgent) > maxUserAgentLen {
		return errno.New(errno.InvalidParam, "客户端信息过长")
	}
	return nil
}

func (s *Service) validateLoginReq(req *authpb.LoginReq) error {
	if req == nil {
		return errno.New(errno.InvalidParam, "设备标识不合法")
	}
	deviceID, err := validateDeviceID(req.DeviceID)
	if err != nil {
		return err
	}
	if err := validateClientMeta(req.DeviceName, req.IP, req.UserAgent); err != nil {
		return err
	}
	account := strings.TrimSpace(req.Account)
	if err := s.opts.Validator.Account(account); err != nil {
		return err
	}
	if len(req.Password) == 0 || len(req.Password) > maxPasswordLen {
		return errno.New(errno.InvalidParam, "密码长度不合法")
	}
	req.DeviceID, req.Account = deviceID, account
	return nil
}

// authenticate verifies the account/password pair and status; missing
// accounts still run a dummy bcrypt compare to reduce timing leaks.
func (s *Service) authenticate(ctx context.Context, account, password string) (*model.Account, error) {
	acc, err := s.opts.Store.AccountByAccount(ctx, account)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			_ = bcrypt.CompareHashAndPassword(s.dummyHash, []byte(password))
			return nil, errno.New(errno.PasswordIncorrect, "")
		}
		return nil, err
	}
	if bcrypt.CompareHashAndPassword([]byte(acc.PasswordHash), []byte(password)) != nil {
		return nil, errno.New(errno.PasswordIncorrect, "")
	}
	if acc.Status == model.AccountStatusDisabled {
		return nil, errno.New(errno.UserBanned, "")
	}
	if acc.Status != model.AccountStatusActive {
		return nil, errno.New(errno.PasswordIncorrect, "")
	}
	return acc, nil
}

// Login verifies credentials, creates a session + outbox event atomically and
// returns an RS256 access token plus a session-bound refresh token.
func (s *Service) Login(ctx context.Context, req *authpb.LoginReq) (*authpb.LoginResp, error) {
	if err := s.validateLoginReq(req); err != nil {
		return nil, err
	}
	acc, err := s.authenticate(ctx, req.Account, req.Password)
	if err != nil {
		return nil, err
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
