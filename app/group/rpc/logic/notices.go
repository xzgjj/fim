package logic

import (
	"context"
	"strings"
	"unicode/utf8"

	"fim/app/group/rpc/model"
	groupb "fim/app/group/rpc/pb"
	"fim/pkg/errno"
)

// PublishNotice posts a group notice (owner/admin only).
func (s *Service) PublishNotice(ctx context.Context, req *groupb.PublishNoticeReq) (*groupb.PublishNoticeResp, error) {
	if req == nil || req.OperatorID <= 0 || req.GroupID <= 0 {
		return nil, errno.New(errno.InvalidParam, "")
	}
	content := strings.TrimSpace(req.Content)
	if content == "" || utf8.RuneCountInString(content) > s.o.Limits.NoticeMaxLen {
		return nil, errno.New(errno.InvalidParam, "公告内容不合法")
	}
	var dto *groupb.GroupNoticeDTO
	err := s.o.Store.Transaction(ctx, func(tx model.Store) error {
		info, _, err := s.lockGroupForAdmin(ctx, tx, req.GroupID, req.OperatorID)
		if err != nil {
			return err
		}
		now := s.o.Now()
		n := &model.GroupNotice{
			ID: uint64(s.o.IDs()), GroupID: info.ID, PublisherID: uint64(req.OperatorID),
			Content: content, CreatedAt: now,
		}
		if err := tx.InsertNotice(ctx, n); err != nil {
			return err
		}
		dto = &groupb.GroupNoticeDTO{
			NoticeID: int64(n.ID), GroupID: int64(n.GroupID), PublisherID: int64(n.PublisherID),
			Content: n.Content, CreatedAt: n.CreatedAt.UnixMilli(),
		}
		var memberIDs []int64
		if info.MemberCount <= int32(s.o.Limits.BroadcastThreshold) {
			var err error
			memberIDs, err = tx.ListMemberIDs(ctx, info.ID)
			if err != nil {
				return err
			}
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
