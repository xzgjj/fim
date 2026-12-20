package logic

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"time"

	"github.com/google/uuid"

	convpb "fim/app/conversation/rpc/pb"
	"fim/app/file/rpc/model"
	"fim/app/file/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/middleware"
	"fim/pkg/outbox"
)

// GetFile returns metadata and a short-lived signed GET URL after the access
// check (uploader always allowed; otherwise conversation.CanAccessFile).
func (s *Service) GetFile(ctx context.Context, req *pb.GetFileReq) (*pb.GetFileResp, error) {
	if req == nil || req.UserID <= 0 || req.FileID <= 0 {
		return nil, errno.New(errno.InvalidParam, "文件查询参数无效")
	}
	row, err := s.loadActive(ctx, uint64(req.FileID))
	if err != nil {
		return nil, err
	}
	if int64(row.UploaderID) != req.UserID {
		if err := s.checkCanAccess(ctx, req.UserID, req.FileID); err != nil {
			return nil, err
		}
	}
	var url string
	var expiresAt time.Time
	if req.Download {
		url, expiresAt, err = s.o.OSS.PresignDownload(row.Bucket, row.ObjectKey, s.o.Config.URLTTL, row.Mime, row.OriginalName, s.o.Now())
	} else {
		url, expiresAt, err = s.o.OSS.PresignGet(row.Bucket, row.ObjectKey, s.o.Config.URLTTL, row.Mime, s.o.Now())
	}
	if err != nil {
		s.o.Logger.Error("file presign failed", slog.Int64("fileId", req.FileID), slog.Any("error", err))
		return nil, errno.New(errno.InternalError, "")
	}
	return &pb.GetFileResp{
		FileID: int64(row.ID), Name: row.OriginalName, Size: row.Size, Mime: row.Mime,
		Category: int32(row.Category), UploaderID: int64(row.UploaderID),
		URL: url, ExpiresAt: expiresAt.UnixMilli(),
	}, nil
}

func (s *Service) loadActive(ctx context.Context, id uint64) (*model.FileObject, error) {
	row, err := s.o.Store.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, errno.New(errno.FileNotFound, "")
		}
		return nil, s.storeErr("get file", err)
	}
	if row.Status != model.StatusActive {
		return nil, errno.New(errno.FileNotFound, "")
	}
	return row, nil
}

func (s *Service) checkCanAccess(ctx context.Context, userID, fileID int64) error {
	if s.o.Conv == nil {
		return errno.New(errno.InternalError, "会话服务未接入")
	}
	resp, err := s.o.Conv.CanAccessFile(ctx, &convpb.CanAccessFileReq{UserID: userID, FileID: fileID})
	if err != nil {
		return s.convErr("CanAccessFile", err)
	}
	if resp == nil || !resp.Allowed {
		return errno.New(errno.FileNotFound, "")
	}
	return nil
}

// GetFileMeta returns trusted metadata for internal validation (gateway
// MediaGuard). Missing rows map to 60003; soft-deleted rows return Status=1.
func (s *Service) GetFileMeta(ctx context.Context, req *pb.GetFileMetaReq) (*pb.GetFileMetaResp, error) {
	if req == nil || req.FileID <= 0 {
		return nil, errno.New(errno.InvalidParam, "文件参数无效")
	}
	row, err := s.o.Store.GetByID(ctx, uint64(req.FileID))
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, errno.New(errno.FileNotFound, "")
		}
		return nil, s.storeErr("get file meta", err)
	}
	return &pb.GetFileMetaResp{Meta: metaOf(row)}, nil
}

// maxGetFilesBatch bounds batch metadata queries (AUX-003).
const maxGetFilesBatch = 100

// GetFiles batch-loads metadata in request order (duplicates removed).
func (s *Service) GetFiles(ctx context.Context, req *pb.GetFilesReq) (*pb.GetFilesResp, error) {
	if req == nil || len(req.FileIDs) > maxGetFilesBatch {
		return nil, errno.New(errno.InvalidParam, "文件参数无效")
	}
	ids := make([]uint64, 0, len(req.FileIDs))
	seen := make(map[uint64]bool, len(req.FileIDs))
	for _, id := range req.FileIDs {
		if id <= 0 || seen[uint64(id)] {
			continue
		}
		seen[uint64(id)] = true
		ids = append(ids, uint64(id))
	}
	rows, err := s.o.Store.GetByIDs(ctx, ids)
	if err != nil {
		return nil, s.storeErr("get files", err)
	}
	byID := make(map[int64]*model.FileObject, len(rows))
	for i := range rows {
		byID[int64(rows[i].ID)] = &rows[i]
	}
	out := make([]pb.FileMeta, 0, len(rows))
	for _, id := range ids {
		if row := byID[int64(id)]; row != nil {
			out = append(out, *metaOf(row))
		}
	}
	return &pb.GetFilesResp{Files: out}, nil
}

func metaOf(row *model.FileObject) *pb.FileMeta {
	return &pb.FileMeta{
		ID: int64(row.ID), UploaderID: int64(row.UploaderID), Name: row.OriginalName,
		Size: row.Size, Mime: row.Mime, Category: int32(row.Category), Status: int32(row.Status),
	}
}

// DeleteFile soft-deletes an unreferenced file owned by the caller, enqueues
// file.deleted and removes the private object (cleanup task retries failures).
func (s *Service) DeleteFile(ctx context.Context, req *pb.DeleteFileReq) (*pb.DeleteFileResp, error) {
	if req == nil || req.UserID <= 0 || req.FileID <= 0 {
		return nil, errno.New(errno.InvalidParam, "文件删除参数无效")
	}
	row, err := s.loadActive(ctx, uint64(req.FileID))
	if err != nil {
		return nil, err
	}
	if int64(row.UploaderID) != req.UserID {
		return nil, errno.New(errno.FileNotFound, "")
	}
	if s.o.Conv == nil {
		return nil, errno.New(errno.InternalError, "会话服务未接入")
	}
	refResp, err := s.o.Conv.IsFileReferenced(ctx, &convpb.IsFileReferencedReq{FileID: req.FileID})
	if err != nil {
		return nil, s.convErr("IsFileReferenced", err)
	}
	if refResp != nil && refResp.Referenced {
		return nil, errno.New(errno.Forbidden, "文件已被引用，无法删除")
	}
	now := s.o.Now()
	ev := outbox.Event{
		EventID:   uuid.NewString(),
		EventType: "file.deleted",
		TraceID:   middleware.TraceID(ctx),
		Producer:  s.o.Config.Producer,
		Topic:     TopicIMEventFile,
		MsgKey:    strconv.FormatInt(req.FileID, 10),
		Payload: deletedPayload{
			FileID: req.FileID, UploaderID: int64(row.UploaderID),
			OperatorID: req.UserID, Reason: "user_delete",
		},
		OccurredAt: now,
	}
	if err := s.o.Store.MarkDeletedWithOutbox(ctx, row.ID, now, ev); err != nil {
		return nil, s.storeErr("mark file deleted", err)
	}
	cctx, cancel := s.cleanupCtx()
	defer cancel()
	if err := s.removeObject(cctx, row.Bucket, row.ObjectKey); err != nil {
		// Metadata stays status=1 with object_purged=0; cleanup retries.
		return nil, errno.New(errno.UploadFailed, "文件对象删除失败，将自动重试")
	}
	if err := s.o.Store.MarkObjectPurged(cctx, row.ID, s.o.Now()); err != nil {
		s.o.Logger.Warn("mark file purged failed", slog.Int64("fileId", req.FileID), slog.Any("error", err))
	}
	return &pb.DeleteFileResp{}, nil
}

// CleanupOnce retries object deletion for soft-deleted rows. It returns how
// many objects were purged in this pass.
func (s *Service) CleanupOnce(ctx context.Context) (int, error) {
	rows, err := s.o.Store.ListDeletedUnpurged(ctx, s.o.Config.CleanupBatch)
	if err != nil {
		return 0, s.storeErr("list deleted files", err)
	}
	purged := 0
	var firstErr error
	for i := range rows {
		row := &rows[i]
		if err := s.o.OSS.RemoveObject(ctx, row.Bucket, row.ObjectKey); err != nil {
			s.o.Logger.Warn("file cleanup remove failed", slog.Uint64("fileId", row.ID), slog.Any("error", err))
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if err := s.o.Store.MarkObjectPurged(ctx, row.ID, s.o.Now()); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		purged++
	}
	return purged, firstErr
}

// RunCleanup periodically retries soft-deleted object removal until ctx ends.
func (s *Service) RunCleanup(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := s.CleanupOnce(ctx); err != nil {
				s.o.Logger.Warn("file cleanup pass failed", slog.Any("error", err))
			}
		}
	}
}
