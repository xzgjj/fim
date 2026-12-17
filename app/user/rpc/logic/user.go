package logic

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"unicode/utf8"

	"fim/app/user/rpc/model"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/errno"
)

// CreateUser creates the profile for a registered account. The call is
// idempotent on userId: an existing row returns success without modification.
func (s *Service) CreateUser(ctx context.Context, req *userpb.CreateUserReq) (*userpb.CreateUserResp, error) {
	if req == nil || req.UserID <= 0 || strings.TrimSpace(req.Account) == "" {
		return nil, errno.New(errno.InvalidParam, "")
	}
	if err := s.validNickname(req.Nickname); err != nil {
		return nil, err
	}
	existing, err := s.opts.Store.Get(ctx, uint64(req.UserID))
	if err == nil && existing != nil {
		return &userpb.CreateUserResp{}, nil
	}
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		return nil, s.logInternal("CreateUser lookup", err)
	}
	now := s.now()
	u := &model.User{
		ID:        uint64(req.UserID),
		Account:   strings.TrimSpace(req.Account),
		Nickname:  req.Nickname,
		Status:    model.StatusNormal,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.opts.Store.Create(ctx, u); err != nil {
		return s.createFailure(ctx, uint64(req.UserID), err)
	}
	return &userpb.CreateUserResp{}, nil
}

// createFailure maps duplicate-account errors: a concurrent same-id insert is
// treated as idempotent success, any other duplicate is AccountExists.
func (s *Service) createFailure(ctx context.Context, id uint64, err error) (*userpb.CreateUserResp, error) {
	if !errors.Is(err, model.ErrDuplicate) {
		return nil, s.logInternal("CreateUser insert", err)
	}
	if existing, getErr := s.opts.Store.Get(ctx, id); getErr == nil && existing != nil {
		return &userpb.CreateUserResp{}, nil
	}
	return nil, errno.New(errno.AccountExists, "")
}

// GetUser returns one profile by id.
func (s *Service) GetUser(ctx context.Context, req *userpb.GetUserReq) (*userpb.GetUserResp, error) {
	if req == nil || req.UserID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	u, err := s.opts.Store.Get(ctx, uint64(req.UserID))
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, errno.New(errno.UserNotFound, "")
		}
		return nil, s.logInternal("GetUser", err)
	}
	return &userpb.GetUserResp{User: toDTO(u)}, nil
}

// ListFriendIDs returns accepted friend ids. M2 has no friend tables yet (they
// arrive in spec3-1), so the contract returns an empty list for valid users.
func (s *Service) ListFriendIDs(ctx context.Context, req *userpb.ListFriendIDsReq) (*userpb.ListFriendIDsResp, error) {
	if req == nil || req.UserID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	if _, err := s.opts.Store.Get(ctx, uint64(req.UserID)); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, errno.New(errno.UserNotFound, "")
		}
		return nil, s.logInternal("ListFriendIDs", err)
	}
	return &userpb.ListFriendIDsResp{UserIDs: []int64{}}, nil
}

// UpdateUser applies optional profile fields and returns the updated profile.
func (s *Service) UpdateUser(ctx context.Context, req *userpb.UpdateUserReq) (*userpb.UpdateUserResp, error) {
	if req == nil || req.UserID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	fields, err := s.buildPatch(req)
	if err != nil {
		return nil, err
	}
	if len(fields) == 0 {
		got, err := s.GetUser(ctx, &userpb.GetUserReq{UserID: req.UserID})
		if err != nil {
			return nil, err
		}
		return &userpb.UpdateUserResp{User: got.User}, nil
	}
	u, err := s.opts.Store.Update(ctx, uint64(req.UserID), fields, s.now())
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, errno.New(errno.UserNotFound, "")
		}
		return nil, s.logInternal("UpdateUser", err)
	}
	return &userpb.UpdateUserResp{User: toDTO(u)}, nil
}

func (s *Service) buildPatch(req *userpb.UpdateUserReq) (map[string]any, error) {
	fields := make(map[string]any, 4)
	if req.Nickname != nil {
		if err := s.validNickname(*req.Nickname); err != nil {
			return nil, err
		}
		fields["nickname"] = *req.Nickname
	}
	if req.Signature != nil {
		if utf8.RuneCountInString(*req.Signature) > s.opts.SignatureMax {
			return nil, errno.New(errno.InvalidParam, "签名过长")
		}
		fields["signature"] = *req.Signature
	}
	if req.AvatarFileID != nil {
		if *req.AvatarFileID < 0 || (s.opts.AvatarMax > 0 && *req.AvatarFileID > s.opts.AvatarMax) {
			return nil, errno.New(errno.InvalidParam, "头像参数不合法")
		}
		fields["avatar_file_id"] = *req.AvatarFileID
	}
	if req.Gender != nil {
		if *req.Gender < 0 || *req.Gender > 2 {
			return nil, errno.New(errno.InvalidParam, "性别参数不合法")
		}
		fields["gender"] = *req.Gender
	}
	return fields, nil
}

func (s *Service) validNickname(nickname string) error {
	n := utf8.RuneCountInString(nickname)
	if n < s.opts.NicknameMin || n > s.opts.NicknameMax {
		return errno.New(errno.InvalidParam, "昵称长度不合法")
	}
	return nil
}

func (s *Service) logInternal(op string, err error) error {
	s.opts.Logger.Error("user store failed", slog.String("op", op), slog.Any("error", err))
	return errno.New(errno.InternalError, "")
}

func toDTO(u *model.User) *userpb.UserDTO {
	return &userpb.UserDTO{
		UserID:       int64(u.ID),
		Account:      u.Account,
		Nickname:     u.Nickname,
		AvatarFileID: int64(u.AvatarFileID),
		Signature:    u.Signature,
		Gender:       int32(u.Gender),
		Status:       int32(u.Status),
		CreatedAt:    u.CreatedAt.UnixMilli(),
	}
}
