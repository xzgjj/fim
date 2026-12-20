package logic

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"fim/app/auth/rpc/model"
	authpb "fim/app/auth/rpc/pb"
	"fim/pkg/errno"
)

// browserFingerprint reduces a UA or friendly device label to an OS/browser
// family so the same physical browser does not accumulate one row per origin
// or browser version. Custom device names are kept distinct by normalizeDeviceKey.
func browserFingerprint(lowerUA string) string {
	osName := "other"
	switch {
	case strings.Contains(lowerUA, "windows"):
		osName = "windows"
	case strings.Contains(lowerUA, "android"):
		osName = "android"
	case strings.Contains(lowerUA, "iphone") || strings.Contains(lowerUA, "ipad"):
		osName = "ios"
	case strings.Contains(lowerUA, "mac os x") || strings.Contains(lowerUA, "macintosh"):
		osName = "macos"
	case strings.Contains(lowerUA, "linux"):
		osName = "linux"
	}
	browser := "browser"
	switch {
	case strings.Contains(lowerUA, "edg/"):
		browser = "edge"
	case strings.Contains(lowerUA, "firefox/"):
		browser = "firefox"
	case strings.Contains(lowerUA, "chrome/") || strings.Contains(lowerUA, "crios/"):
		browser = "chrome"
	case strings.Contains(lowerUA, "safari/"):
		browser = "safari"
	}
	return osName + ":" + browser
}

// browserFamilyOf recognizes both raw user agents and the frontend's stable
// "Windows · Chrome" labels, returning the same OS/browser key for both.
func browserFamilyOf(name string) (string, bool) {
	lower := strings.ToLower(strings.TrimSpace(name))
	if strings.Contains(lower, "mozilla/") {
		return browserFingerprint(lower), true
	}
	fields := strings.Fields(strings.ReplaceAll(lower, "·", " "))
	if len(fields) < 2 {
		return "", false
	}
	osKeys := map[string]string{"windows": "windows", "android": "android", "ios": "ios", "macos": "macos", "linux": "linux", "web": "other"}
	browserKeys := map[string]string{"edge": "edge", "firefox": "firefox", "chrome": "chrome", "safari": "safari", "browser": "browser"}
	osName, osOK := osKeys[fields[0]]
	browser, browserOK := browserKeys[fields[1]]
	if !osOK || !browserOK {
		return "", false
	}
	return osName + ":" + browser, true
}

func normalizeDeviceKey(deviceID, deviceName string) string {
	name := strings.TrimSpace(deviceName)
	if name == "" {
		return "id:" + deviceID
	}
	if family, ok := browserFamilyOf(name); ok {
		return "ua:" + family
	}
	return "name:" + strings.Join(strings.Fields(strings.ToLower(name)), " ")
}

func displayDeviceName(deviceName string) string {
	trimmed := strings.TrimSpace(deviceName)
	family, ok := browserFamilyOf(trimmed)
	if !ok {
		return trimmed
	}
	parts := strings.SplitN(family, ":", 2)
	osLabels := map[string]string{"windows": "Windows", "android": "Android", "ios": "iOS", "macos": "macOS", "linux": "Linux", "other": "Web"}
	browserLabels := map[string]string{"edge": "Edge", "firefox": "Firefox", "chrome": "Chrome", "safari": "Safari", "browser": "Browser"}
	return osLabels[parts[0]] + " · " + browserLabels[parts[1]]
}

// supersedeDuplicateSessions keeps one active record per user + device family:
// logging in from another origin/version of the same browser revokes older rows.
func (s *Service) supersedeDuplicateSessions(ctx context.Context, userID uint64, deviceID, deviceName string, now time.Time) error {
	active, err := s.opts.Store.ListActiveSessions(ctx, userID, now)
	if err != nil {
		return err
	}
	targetKey := normalizeDeviceKey(deviceID, deviceName)
	for i := range active {
		sess := active[i]
		if sess.DeviceID == deviceID || normalizeDeviceKey(sess.DeviceID, sess.DeviceName) != targetKey {
			continue
		}
		ev := s.newEvent(ctx, EventTypeSessionRevoked, userKey(userID), map[string]any{
			"userId": userID, "deviceId": sess.DeviceID, "reason": "dedupe",
		})
		ids, err := s.opts.Store.RevokeSessionsWithEvent(ctx, userID, sess.DeviceID, now, ev)
		if err != nil {
			return err
		}
		if err := s.deleteSessions(ctx, ids); err != nil {
			return err
		}
	}
	return nil
}

// Logout marks the caller's device session as logged out, writes user.logout
// and deletes the Redis session markers. It is idempotent for the device.
func (s *Service) Logout(ctx context.Context, req *authpb.LogoutReq) (*authpb.LogoutResp, error) {
	if req == nil || req.UserID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	deviceID, err := validateDeviceID(req.DeviceID)
	if err != nil {
		return nil, err
	}
	req.DeviceID = deviceID
	now := s.now()
	ev := s.newEvent(ctx, EventTypeUserLogout, userKey(uint64(req.UserID)), map[string]any{
		"userId":   req.UserID,
		"deviceId": req.DeviceID,
	})
	ids, err := s.opts.Store.LogoutSessionWithEvent(ctx, uint64(req.UserID), req.DeviceID, now, ev)
	if err != nil {
		return nil, err
	}
	if err := s.deleteSessions(ctx, ids); err != nil {
		return nil, err
	}
	return &authpb.LogoutResp{}, nil
}

// ListSessions lists active, unexpired sessions of the user, collapsing
// duplicate records of the same device family and keeping the current session
// (or the most recently active one) as the representative.
func (s *Service) ListSessions(ctx context.Context, req *authpb.ListSessionsReq) (*authpb.ListSessionsResp, error) {
	if req == nil || req.UserID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	now := s.now()
	sessions, err := s.opts.Store.ListActiveSessions(ctx, uint64(req.UserID), now)
	if err != nil {
		return nil, err
	}
	type sessionGroup struct {
		keep  model.Session
		extra []model.Session
	}
	order := make([]string, 0, len(sessions))
	groups := make(map[string]*sessionGroup, len(sessions))
	for i := range sessions {
		sess := sessions[i]
		key := normalizeDeviceKey(sess.DeviceID, sess.DeviceName)
		group, ok := groups[key]
		if !ok {
			groups[key] = &sessionGroup{keep: sess}
			order = append(order, key)
			continue
		}
		if sess.DeviceID == req.CurrentDeviceID && group.keep.DeviceID != req.CurrentDeviceID {
			group.extra = append(group.extra, group.keep)
			group.keep = sess
			continue
		}
		group.extra = append(group.extra, sess)
	}
	items := make([]authpb.SessionItem, 0, len(order))
	for _, key := range order {
		group := groups[key]
		for _, dup := range group.extra {
			ev := s.newEvent(ctx, EventTypeSessionRevoked, userKey(uint64(req.UserID)), map[string]any{
				"userId": req.UserID, "deviceId": dup.DeviceID, "reason": "dedupe",
			})
			ids, revokeErr := s.opts.Store.RevokeSessionsWithEvent(ctx, uint64(req.UserID), dup.DeviceID, now, ev)
			if revokeErr != nil {
				s.opts.Logger.Warn("session dedupe revoke failed", slog.Any("error", revokeErr))
				continue
			}
			if delErr := s.deleteSessions(ctx, ids); delErr != nil {
				s.opts.Logger.Warn("session dedupe cache delete failed", slog.Any("error", delErr))
			}
		}
		sess := group.keep
		items = append(items, authpb.SessionItem{
			DeviceID:     sess.DeviceID,
			DeviceName:   displayDeviceName(sess.DeviceName),
			IP:           sess.IP,
			LastActiveAt: sess.LastActiveAt.UnixMilli(),
			Current:      sess.DeviceID == req.CurrentDeviceID,
		})
	}
	return &authpb.ListSessionsResp{Items: items}, nil
}

// KickSession revokes all active sessions of the target device.
func (s *Service) KickSession(ctx context.Context, req *authpb.KickSessionReq) (*authpb.KickSessionResp, error) {
	if req == nil || req.UserID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	targetDeviceID, err := validateDeviceID(req.TargetDeviceID)
	if err != nil {
		return nil, err
	}
	req.TargetDeviceID = targetDeviceID
	reason := req.Reason
	if reason == "" {
		reason = "kick"
	}
	now := s.now()
	ev := s.newEvent(ctx, EventTypeSessionRevoked, userKey(uint64(req.UserID)), map[string]any{
		"userId":   req.UserID,
		"deviceId": req.TargetDeviceID,
		"reason":   reason,
	})
	ids, err := s.opts.Store.RevokeSessionsWithEvent(ctx, uint64(req.UserID), req.TargetDeviceID, now, ev)
	if err != nil {
		return nil, err
	}
	if err := s.deleteSessions(ctx, ids); err != nil {
		return nil, err
	}
	return &authpb.KickSessionResp{}, nil
}

// CreateWsTicket issues a short-lived single-use WS ticket. Cache failure fails
// closed with 80001 so a ticket can never bypass one-time semantics.
func (s *Service) CreateWsTicket(ctx context.Context, req *authpb.CreateWsTicketReq) (*authpb.CreateWsTicketResp, error) {
	if req == nil || req.UserID <= 0 || req.SessionID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	deviceID, err := validateDeviceID(req.DeviceID)
	if err != nil {
		return nil, err
	}
	req.DeviceID = deviceID
	// Tickets may only be minted for a live session owned by the caller
	// (review P2-14).
	sess, err := s.opts.Store.SessionByID(ctx, uint64(req.SessionID))
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, errno.New(errno.InvalidParam, "会话不存在")
		}
		return nil, err
	}
	if sess.UserID != uint64(req.UserID) || sess.DeviceID != req.DeviceID {
		return nil, errno.New(errno.InvalidParam, "会话不匹配")
	}
	ticket, err := s.randomTicket()
	if err != nil {
		return nil, errno.Wrap(err)
	}
	value := userKey(uint64(req.UserID)) + ":" + req.DeviceID + ":" + strconv.FormatInt(req.SessionID, 10)
	if err := s.opts.Cache.SetWsTicket(ctx, ticket, value, s.opts.WSTicketTTL); err != nil {
		s.opts.Logger.Error("ws ticket cache set failed", slog.Any("error", err))
		return nil, errno.New(errno.InternalError, "票据签发失败")
	}
	return &authpb.CreateWsTicketResp{
		Ticket:    ticket,
		ExpiresIn: int64(s.opts.WSTicketTTL.Seconds()),
	}, nil
}

// CheckToken is the gateway fallback session check when Redis is unavailable.
// Unknown sessions return valid=false without error.
func (s *Service) CheckToken(ctx context.Context, req *authpb.CheckTokenReq) (*authpb.CheckTokenResp, error) {
	if req == nil || req.SessionID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	sess, err := s.opts.Store.SessionByID(ctx, uint64(req.SessionID))
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return &authpb.CheckTokenResp{Valid: false}, nil
		}
		return nil, err
	}
	valid := sess.Status == model.SessionStatusActive && s.now().Before(sess.ExpiresAt)
	return &authpb.CheckTokenResp{
		Valid:     valid,
		UserID:    int64(sess.UserID),
		DeviceID:  sess.DeviceID,
		ExpiresAt: sess.ExpiresAt.UnixMilli(),
	}, nil
}
