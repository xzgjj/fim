package logic

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	authpb "fim/app/auth/rpc/pb"
	grouppb "fim/app/group/rpc/pb"
	"fim/app/system/rpc/model"
	syspb "fim/app/system/rpc/pb"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/adminauth"
	"fim/pkg/errno"
	"fim/pkg/jwtx"
	"fim/pkg/middleware"
	"fim/pkg/outbox"
)

// AdminLogin authenticates an administrator and issues an admin JWT.
func (s *Service) AdminLogin(ctx context.Context, req *syspb.AdminLoginReq) (*syspb.AdminLoginResp, error) {
	if req == nil || strings.TrimSpace(req.Username) == "" || req.Password == "" {
		return nil, errno.New(errno.InvalidParam, "")
	}
	username := strings.TrimSpace(req.Username)
	a, err := s.opts.Store.AdminByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, errno.New(errno.PasswordIncorrect, "")
		}
		s.logError("AdminLogin lookup", err)
		return nil, errno.New(errno.InternalError, "")
	}
	if bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte(req.Password)) != nil {
		return nil, errno.New(errno.PasswordIncorrect, "")
	}
	if a.Status != 0 {
		return nil, errno.New(errno.Forbidden, "管理员账号已禁用")
	}
	now := s.opts.Now()
	token, err := jwtx.SignAdmin(s.opts.PrivateKey, int64(a.ID), a.Username, a.Role, a.MustChangePassword, s.opts.AdminTTL)
	if err != nil {
		s.logError("AdminLogin sign", err)
		return nil, errno.New(errno.InternalError, "")
	}
	if err := s.opts.Store.UpdateAdminLogin(ctx, a.ID, now); err != nil {
		s.logError("AdminLogin update", err)
	}
	s.audit(ctx, int64(a.ID), "admin.login", "admin", int64(a.ID), map[string]any{"ip": req.IP, "userAgent": req.UserAgent})
	return &syspb.AdminLoginResp{
		Token: token, ExpiresIn: int64(s.opts.AdminTTL.Seconds()),
		Admin: &syspb.AdminInfo{
			AdminID: int64(a.ID), Username: a.Username, Role: a.Role,
			MustChangePassword: a.MustChangePassword,
		},
	}, nil
}

// AdminChangePassword verifies the current password, stores a new bcrypt hash,
// clears the forced-change flag and returns a token without that flag.
func (s *Service) AdminChangePassword(ctx context.Context, req *syspb.AdminChangePasswordReq) (*syspb.AdminChangePasswordResp, error) {
	ident, err := s.admin.Authorize(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.OldPassword == "" {
		return nil, errno.New(errno.InvalidParam, "")
	}
	if msg := validateAdminPassword(req.NewPassword); msg != "" {
		return nil, errno.New(errno.InvalidParam, msg)
	}
	if req.NewPassword == req.OldPassword {
		return nil, errno.New(errno.InvalidParam, "新密码不能与旧密码相同")
	}
	a, err := s.opts.Store.AdminByID(ctx, uint64(ident.ActorID))
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, errno.New(errno.Unauthorized, "管理员不存在")
		}
		s.logError("AdminChangePassword lookup", err)
		return nil, errno.New(errno.InternalError, "")
	}
	if a.Status != 0 {
		return nil, errno.New(errno.Forbidden, "管理员账号已禁用")
	}
	if bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte(req.OldPassword)) != nil {
		return nil, errno.New(errno.PasswordIncorrect, "原密码错误")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		s.logError("AdminChangePassword hash", err)
		return nil, errno.New(errno.InternalError, "")
	}
	if err := s.opts.Store.UpdateAdminPassword(ctx, a.ID, string(hash)); err != nil {
		s.logError("AdminChangePassword update", err)
		return nil, errno.New(errno.InternalError, "")
	}
	token, err := jwtx.SignAdmin(s.opts.PrivateKey, int64(a.ID), a.Username, a.Role, false, s.opts.AdminTTL)
	if err != nil {
		s.logError("AdminChangePassword sign", err)
		return nil, errno.New(errno.InternalError, "")
	}
	s.audit(ctx, ident.ActorID, "admin.change_password", "admin", int64(a.ID), nil)
	return &syspb.AdminChangePasswordResp{
		Token: token, ExpiresIn: int64(s.opts.AdminTTL.Seconds()),
		Admin: &syspb.AdminInfo{AdminID: int64(a.ID), Username: a.Username, Role: a.Role},
	}, nil
}

// validateAdminPassword enforces 8-72 bytes with at least one letter and digit.
func validateAdminPassword(pw string) string {
	if len(pw) < 8 || len(pw) > 72 {
		return "新密码长度需为 8-72 位"
	}
	hasLetter, hasDigit := false, false
	for _, r := range pw {
		if unicode.IsLetter(r) {
			hasLetter = true
		}
		if unicode.IsDigit(r) {
			hasDigit = true
		}
	}
	if !hasLetter || !hasDigit {
		return "新密码需同时包含字母和数字"
	}
	return ""
}

// audit enqueues one admin operation event to im.log.service.
func (s *Service) audit(ctx context.Context, actorID int64, action, targetType string, targetID int64, detail map[string]any) {
	if detail == nil {
		detail = map[string]any{}
	}
	ev := outbox.Event{
		EventID: uuid.NewString(), EventType: "admin.operation", Topic: "im.log.service",
		MsgKey: strconv.FormatInt(actorID, 10), Producer: "system", TraceID: middleware.TraceID(ctx),
		OccurredAt: s.opts.Now(),
		Payload: map[string]any{
			"actorId": actorID, "actorRole": adminauth.RoleAdmin, "action": action,
			"targetType": targetType, "targetId": targetID, "detail": detail,
		},
	}
	if err := s.opts.Store.EnqueueOutbox(ctx, ev); err != nil {
		s.logError("audit enqueue", err)
	}
}

// AdminListUsers proxies the user service admin listing.
//
//nolint:dupl
func (s *Service) AdminListUsers(ctx context.Context, req *syspb.AdminListUsersReq) (*syspb.AdminListUsersResp, error) {
	ident, err := s.admin.Authorize(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil {
		return nil, errno.New(errno.InvalidParam, "")
	}
	resp, err := s.opts.Users.AdminListUsers(s.adminCtx(ctx, ident.ActorID), &userpb.AdminListUsersReq{
		Keyword: req.Keyword, Status: req.Status, Page: req.Page, PageSize: req.PageSize,
	})
	if err != nil {
		return nil, err
	}
	return &syspb.AdminListUsersResp{Items: resp.Items, Total: resp.Total, HasMore: resp.HasMore}, nil
}

// AdminSetUserStatus orchestrates ban/unban across auth and user services.
//
//nolint:dupl
func (s *Service) AdminSetUserStatus(ctx context.Context, req *syspb.AdminSetUserStatusReq) (*syspb.AdminSetUserStatusResp, error) {
	ident, err := s.admin.Authorize(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.UserID <= 0 || (req.Status != 0 && req.Status != 1) {
		return nil, errno.New(errno.InvalidParam, "")
	}
	reason := strings.TrimSpace(req.Reason)
	if len(reason) > 255 {
		return nil, errno.New(errno.InvalidParam, "原因过长")
	}
	dctx := s.adminCtx(ctx, ident.ActorID)
	if _, err := s.opts.Auth.BanAccount(dctx, &authpb.BanAccountReq{UserID: req.UserID, Status: req.Status, Reason: reason}); err != nil {
		return nil, err
	}
	resp, err := s.opts.Users.AdminSetUserStatus(dctx, &userpb.AdminSetUserStatusReq{UserID: req.UserID, Status: req.Status})
	if err != nil {
		return nil, err
	}
	action := "user.unban"
	if req.Status == 1 {
		action = "user.ban"
	}
	s.audit(ctx, ident.ActorID, action, "user", req.UserID, map[string]any{"reason": reason})
	return &syspb.AdminSetUserStatusResp{User: resp.User}, nil
}

// AdminListGroups proxies the group service admin listing.
//
//nolint:dupl
func (s *Service) AdminListGroups(ctx context.Context, req *syspb.AdminListGroupsReq) (*syspb.AdminListGroupsResp, error) {
	ident, err := s.admin.Authorize(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil {
		return nil, errno.New(errno.InvalidParam, "")
	}
	resp, err := s.opts.Groups.AdminListGroups(s.adminCtx(ctx, ident.ActorID), &grouppb.AdminListGroupsReq{
		Keyword: req.Keyword, Status: req.Status, Page: req.Page, PageSize: req.PageSize,
	})
	if err != nil {
		return nil, err
	}
	return &syspb.AdminListGroupsResp{Items: resp.Items, Total: resp.Total, HasMore: resp.HasMore}, nil
}

// AdminSetGroupStatus bans (2) or restores (0) a group.
//
//nolint:dupl
func (s *Service) AdminSetGroupStatus(ctx context.Context, req *syspb.AdminSetGroupStatusReq) (*syspb.AdminSetGroupStatusResp, error) {
	ident, err := s.admin.Authorize(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.GroupID <= 0 || (req.Status != 0 && req.Status != 2) {
		return nil, errno.New(errno.InvalidParam, "")
	}
	reason := strings.TrimSpace(req.Reason)
	if len(reason) > 255 {
		return nil, errno.New(errno.InvalidParam, "原因过长")
	}
	resp, err := s.opts.Groups.AdminSetGroupStatus(s.adminCtx(ctx, ident.ActorID), &grouppb.AdminSetGroupStatusReq{
		GroupID: req.GroupID, Status: req.Status, Reason: reason,
	})
	if err != nil {
		return nil, err
	}
	action := "group.unban"
	if req.Status == 2 {
		action = "group.ban"
	}
	s.audit(ctx, ident.ActorID, action, "group", req.GroupID, map[string]any{"reason": reason})
	return &syspb.AdminSetGroupStatusResp{Group: resp.Group}, nil
}
