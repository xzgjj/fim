package logic

import (
	"context"
	"errors"
	"strings"

	"fim/app/system/rpc/model"
	syspb "fim/app/system/rpc/pb"
	"fim/pkg/errno"
)

func announcementItem(a *model.Announcement) *syspb.AnnouncementItem {
	var published int64
	if a.PublishedAt != nil {
		published = a.PublishedAt.UnixMilli()
	}
	return &syspb.AnnouncementItem{
		ID: int64(a.ID), Title: a.Title, Content: a.Content, Status: int32(a.Status),
		PublisherID: int64(a.PublisherID), PublishedAt: published,
		CreatedAt: a.CreatedAt.UnixMilli(), UpdatedAt: a.UpdatedAt.UnixMilli(),
	}
}

func validateAnnouncement(title, content string) error {
	t := strings.TrimSpace(title)
	if len([]rune(t)) == 0 || len([]rune(t)) > 128 {
		return errno.New(errno.InvalidParam, "公告标题长度不合法")
	}
	if len([]rune(strings.TrimSpace(content))) == 0 || len([]rune(content)) > 5000 {
		return errno.New(errno.InvalidParam, "公告内容长度不合法")
	}
	return nil
}

// ListAnnouncements pages announcements (admin).
func (s *Service) ListAnnouncements(ctx context.Context, req *syspb.ListAnnouncementsReq) (*syspb.ListAnnouncementsResp, error) {
	if _, err := s.admin.Authorize(ctx); err != nil {
		return nil, err
	}
	page, size := int32(1), int32(20)
	if req != nil {
		if req.Page > 0 {
			page = req.Page
		}
		if req.PageSize > 0 && req.PageSize <= 100 {
			size = req.PageSize
		}
	}
	rows, total, err := s.opts.Store.ListAnnouncements(ctx, int(page-1)*int(size), int(size))
	if err != nil {
		s.logError("ListAnnouncements", err)
		return nil, errno.New(errno.InternalError, "")
	}
	items := make([]*syspb.AnnouncementItem, 0, len(rows))
	for i := range rows {
		items = append(items, announcementItem(&rows[i]))
	}
	return &syspb.ListAnnouncementsResp{Items: items, Total: total, HasMore: int64(int(page-1)*int(size)+len(items)) < total}, nil
}

// CreateAnnouncement creates a draft announcement (admin).
func (s *Service) CreateAnnouncement(ctx context.Context, req *syspb.CreateAnnouncementReq) (*syspb.CreateAnnouncementResp, error) {
	ident, err := s.admin.Authorize(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil {
		return nil, errno.New(errno.InvalidParam, "")
	}
	if err := validateAnnouncement(req.Title, req.Content); err != nil {
		return nil, err
	}
	now := s.opts.Now()
	a := &model.Announcement{
		Title: strings.TrimSpace(req.Title), Content: req.Content, Status: model.AnnouncementDraft,
		PublisherID: uint64(ident.ActorID), CreatedAt: now, UpdatedAt: now,
	}
	if err := s.opts.Store.CreateAnnouncement(ctx, a); err != nil {
		s.logError("CreateAnnouncement", err)
		return nil, errno.New(errno.InternalError, "")
	}
	s.audit(ctx, ident.ActorID, "announcement.create", "announcement", int64(a.ID), nil)
	return &syspb.CreateAnnouncementResp{Item: announcementItem(a)}, nil
}

// UpdateAnnouncement edits title/content (admin).
func (s *Service) UpdateAnnouncement(ctx context.Context, req *syspb.UpdateAnnouncementReq) (*syspb.UpdateAnnouncementResp, error) {
	ident, err := s.admin.Authorize(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.ID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	if err := validateAnnouncement(req.Title, req.Content); err != nil {
		return nil, err
	}
	if err := s.opts.Store.UpdateAnnouncement(ctx, uint64(req.ID), strings.TrimSpace(req.Title), req.Content, s.opts.Now()); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, errno.New(errno.InvalidParam, "公告不存在")
		}
		s.logError("UpdateAnnouncement", err)
		return nil, errno.New(errno.InternalError, "")
	}
	s.audit(ctx, ident.ActorID, "announcement.update", "announcement", req.ID, nil)
	return &syspb.UpdateAnnouncementResp{}, nil
}

// PublishAnnouncement marks an announcement published (admin).
//
//nolint:dupl
func (s *Service) PublishAnnouncement(ctx context.Context, req *syspb.AnnouncementActionReq) (*syspb.PublishAnnouncementResp, error) {
	ident, err := s.admin.Authorize(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.ID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	if err := s.opts.Store.SetAnnouncementStatus(ctx, uint64(req.ID), model.AnnouncementPublished, s.opts.Now()); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, errno.New(errno.InvalidParam, "公告不存在")
		}
		s.logError("PublishAnnouncement", err)
		return nil, errno.New(errno.InternalError, "")
	}
	s.audit(ctx, ident.ActorID, "announcement.publish", "announcement", req.ID, nil)
	return &syspb.PublishAnnouncementResp{}, nil
}

// OfflineAnnouncement takes an announcement offline (admin).
//
//nolint:dupl
func (s *Service) OfflineAnnouncement(ctx context.Context, req *syspb.AnnouncementActionReq) (*syspb.OfflineAnnouncementResp, error) {
	ident, err := s.admin.Authorize(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.ID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	if err := s.opts.Store.SetAnnouncementStatus(ctx, uint64(req.ID), model.AnnouncementOffline, s.opts.Now()); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, errno.New(errno.InvalidParam, "公告不存在")
		}
		s.logError("OfflineAnnouncement", err)
		return nil, errno.New(errno.InternalError, "")
	}
	s.audit(ctx, ident.ActorID, "announcement.offline", "announcement", req.ID, nil)
	return &syspb.OfflineAnnouncementResp{}, nil
}

// DeleteAnnouncement deletes one announcement (admin).
func (s *Service) DeleteAnnouncement(ctx context.Context, req *syspb.AnnouncementActionReq) (*syspb.DeleteAnnouncementResp, error) {
	ident, err := s.admin.Authorize(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.ID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	if err := s.opts.Store.DeleteAnnouncement(ctx, uint64(req.ID)); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, errno.New(errno.InvalidParam, "公告不存在")
		}
		s.logError("DeleteAnnouncement", err)
		return nil, errno.New(errno.InternalError, "")
	}
	s.audit(ctx, ident.ActorID, "announcement.delete", "announcement", req.ID, nil)
	return &syspb.DeleteAnnouncementResp{}, nil
}

// ActiveAnnouncements lists published announcements for end users (no admin auth).
func (s *Service) ActiveAnnouncements(ctx context.Context, _ *syspb.ActiveAnnouncementsReq) (*syspb.ActiveAnnouncementsResp, error) {
	rows, err := s.opts.Store.ActiveAnnouncements(ctx, 10)
	if err != nil {
		s.logError("ActiveAnnouncements", err)
		return nil, errno.New(errno.InternalError, "")
	}
	items := make([]*syspb.AnnouncementItem, 0, len(rows))
	for i := range rows {
		items = append(items, announcementItem(&rows[i]))
	}
	return &syspb.ActiveAnnouncementsResp{Items: items}, nil
}
