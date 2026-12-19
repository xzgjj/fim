package logic

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"fim/app/group/rpc/model"
	groupb "fim/app/group/rpc/pb"
	"fim/pkg/errno"
)

// noticeLimit is the maximum number of notices a group may keep at once.
// Publishing beyond the limit is rejected; owners/admins must edit or delete an old notice first.
const noticeLimit = 2

func (s *Service) validateNoticeContent(raw string) (string, error) {
	content := strings.TrimSpace(raw)
	if content == "" || utf8.RuneCountInString(content) > s.o.Limits.NoticeMaxLen {
		return "", errno.New(errno.InvalidParam, "公告内容不合法")
	}
	return content, nil
}

func noticeDTO(n *model.GroupNotice) *groupb.GroupNoticeDTO {
	return &groupb.GroupNoticeDTO{
		NoticeID: int64(n.ID), GroupID: int64(n.GroupID), PublisherID: int64(n.PublisherID),
		Content: n.Content, CreatedAt: n.CreatedAt.UnixMilli(),
	}
}

// PublishNotice posts a group notice (owner/admin only).
// A group keeps at most two notices: once full, callers must edit or delete an existing notice.
func (s *Service) PublishNotice(ctx context.Context, req *groupb.PublishNoticeReq) (*groupb.PublishNoticeResp, error) {
	if req == nil || req.OperatorID <= 0 || req.GroupID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	content, err := s.validateNoticeContent(req.Content)
	if err != nil {
		return nil, err
	}
	var dto *groupb.GroupNoticeDTO
	err = s.o.Store.Transaction(ctx, func(tx model.Store) error {
		info, _, err := s.lockGroupForAdmin(ctx, tx, req.GroupID, req.OperatorID)
		if err != nil {
			return err
		}
		count, err := tx.CountNotices(ctx, info.ID)
		if err != nil {
			return err
		}
		if count >= noticeLimit {
			return errno.New(errno.NoticeLimitExceeded, "")
		}
		now := s.o.Now()
		n := &model.GroupNotice{
			ID: uint64(s.o.IDs()), GroupID: info.ID, PublisherID: uint64(req.OperatorID),
			Content: content, CreatedAt: now,
		}
		if err := tx.InsertNotice(ctx, n); err != nil {
			return err
		}
		dto = noticeDTO(n)
		memberIDs, err := s.broadcastMemberIDs(ctx, tx, info)
		if err != nil {
			return err
		}
		return s.emit(ctx, tx, EventNoticePublished, info, map[string]any{
			"operatorId": req.OperatorID, "noticeId": int64(n.ID), "content": content,
		}, memberIDs)
	})
	if err != nil {
		return nil, s.logErr("PublishNotice", err)
	}
	return &groupb.PublishNoticeResp{Notice: dto}, nil
}

// UpdateNotice replaces the content of an existing notice (owner/admin only).
func (s *Service) UpdateNotice(ctx context.Context, req *groupb.UpdateNoticeReq) (*groupb.UpdateNoticeResp, error) {
	if req == nil || req.OperatorID <= 0 || req.GroupID <= 0 || req.NoticeID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	content, err := s.validateNoticeContent(req.Content)
	if err != nil {
		return nil, err
	}
	var dto *groupb.GroupNoticeDTO
	err = s.o.Store.Transaction(ctx, func(tx model.Store) error {
		info, _, err := s.lockGroupForAdmin(ctx, tx, req.GroupID, req.OperatorID)
		if err != nil {
			return err
		}
		n, err := tx.GetNotice(ctx, info.ID, uint64(req.NoticeID))
		if err != nil {
			if errors.Is(err, model.ErrNotFound) {
				return errno.New(errno.NoticeNotFound, "")
			}
			return err
		}
		if err := tx.UpdateNotice(ctx, info.ID, n.ID, content); err != nil {
			if errors.Is(err, model.ErrNotFound) {
				return errno.New(errno.NoticeNotFound, "")
			}
			return err
		}
		n.Content = content
		dto = noticeDTO(n)
		memberIDs, err := s.broadcastMemberIDs(ctx, tx, info)
		if err != nil {
			return err
		}
		return s.emit(ctx, tx, EventNoticeUpdated, info, map[string]any{
			"operatorId": req.OperatorID, "noticeId": int64(n.ID), "content": content,
		}, memberIDs)
	})
	if err != nil {
		return nil, s.logErr("UpdateNotice", err)
	}
	return &groupb.UpdateNoticeResp{Notice: dto}, nil
}

// DeleteNotice removes one notice so a new one can be published (owner/admin only).
func (s *Service) DeleteNotice(ctx context.Context, req *groupb.DeleteNoticeReq) (*groupb.DeleteNoticeResp, error) {
	if req == nil || req.OperatorID <= 0 || req.GroupID <= 0 || req.NoticeID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	err := s.o.Store.Transaction(ctx, func(tx model.Store) error {
		info, _, err := s.lockGroupForAdmin(ctx, tx, req.GroupID, req.OperatorID)
		if err != nil {
			return err
		}
		n, err := tx.GetNotice(ctx, info.ID, uint64(req.NoticeID))
		if err != nil {
			if errors.Is(err, model.ErrNotFound) {
				return errno.New(errno.NoticeNotFound, "")
			}
			return err
		}
		if err := tx.DeleteNotice(ctx, info.ID, n.ID); err != nil {
			if errors.Is(err, model.ErrNotFound) {
				return errno.New(errno.NoticeNotFound, "")
			}
			return err
		}
		memberIDs, err := s.broadcastMemberIDs(ctx, tx, info)
		if err != nil {
			return err
		}
		return s.emit(ctx, tx, EventNoticeDeleted, info, map[string]any{
			"operatorId": req.OperatorID, "noticeId": int64(n.ID),
		}, memberIDs)
	})
	if err != nil {
		return nil, s.logErr("DeleteNotice", err)
	}
	return &groupb.DeleteNoticeResp{}, nil
}

// ListNotices pages group notices; any active member may read.
func (s *Service) ListNotices(ctx context.Context, req *groupb.ListNoticesReq) (*groupb.ListNoticesResp, error) {
	if req == nil || req.GroupID <= 0 || req.ViewerID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	info, err := s.o.Store.GetGroup(ctx, uint64(req.GroupID))
	if err != nil {
		return nil, s.logErr("ListNotices group", err)
	}
	m, err := s.o.Store.GetMember(ctx, info.ID, uint64(req.ViewerID))
	if err != nil || m.Status != model.MemberActive {
		return nil, errno.New(errno.NotGroupMember, "")
	}
	page, size := s.normalizePage(req.Page, req.PageSize)
	rows, err := s.o.Store.ListNotices(ctx, info.ID, (page-1)*size, size+1)
	if err != nil {
		return nil, s.logErr("ListNotices", err)
	}
	hasMore := len(rows) > size
	if hasMore {
		rows = rows[:size]
	}
	items := make([]*groupb.GroupNoticeDTO, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		items = append(items, &groupb.GroupNoticeDTO{
			NoticeID: int64(r.ID), GroupID: int64(r.GroupID), PublisherID: int64(r.PublisherID),
			Content: r.Content, CreatedAt: r.CreatedAt.UnixMilli(),
		})
	}
	return &groupb.ListNoticesResp{Items: items, HasMore: hasMore}, nil
}
