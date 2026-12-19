package logic

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"strconv"

	"github.com/google/uuid"

	"fim/app/file/rpc/model"
	"fim/app/file/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/middleware"
	"fim/pkg/outbox"
)

type uploadedPayload struct {
	FileID     int64  `json:"fileId"`
	UploaderID int64  `json:"uploaderId"`
	Category   int32  `json:"category"`
	Size       int64  `json:"size"`
	Mime       string `json:"mime"`
}

type deletedPayload struct {
	FileID     int64  `json:"fileId"`
	UploaderID int64  `json:"uploaderId"`
	OperatorID int64  `json:"operatorId"`
	Reason     string `json:"reason"`
}

// Upload implements the streaming F-01 pipeline: size guard while streaming,
// MIME sniff + extension double check, SHA-256, private object write and one
// transactional insert of file_object + file.uploaded outbox event.
func (s *Service) Upload(stream pb.UploadStream) error {
	first, err := stream.Recv()
	if err != nil || first == nil || first.Meta == nil {
		return sendUploadErr(stream, errno.New(errno.InvalidParam, "缺少文件"))
	}
	meta := first.Meta
	if err := ValidateUploadMeta(meta, s.o.Config); err != nil {
		return sendUploadErr(stream, err)
	}
	ctx := stream.Context()
	bucket := s.o.Config.Bucket
	// R-01: object keys are server-generated UUIDs, never user input.
	key := uuid.NewString()
	pr, pw := io.Pipe()
	writeDone := make(chan error, 1)
	go func() {
		writeDone <- s.o.OSS.PutObject(ctx, bucket, key, pr, -1, "application/octet-stream")
	}()
	hasher := sha256.New()
	var total int64
	head := make([]byte, 0, sniffLen)
	streamErr := s.consumeChunks(stream, first, pw, hasher, &total, &head, s.uploadLimit(int8(meta.Category)))
	if streamErr == nil && total == 0 {
		streamErr = errno.New(errno.InvalidParam, "文件为空")
	}
	if streamErr != nil {
		_ = pw.CloseWithError(streamErr)
		if putErr := <-writeDone; putErr != nil {
			s.o.Logger.Debug("file upload aborted", slog.Any("error", putErr))
		}
		return sendUploadErr(stream, richStreamErr(streamErr))
	}
	if err := pw.Close(); err != nil {
		if putErr := <-writeDone; putErr != nil {
			s.o.Logger.Debug("file upload aborted", slog.Any("error", putErr))
		}
		return sendUploadErr(stream, errno.New(errno.UploadFailed, ""))
	}
	if putErr := <-writeDone; putErr != nil {
		s.o.Logger.Warn("file object put failed", slog.String("objectKey", key), slog.Any("error", putErr))
		return sendUploadErr(stream, errno.New(errno.UploadFailed, ""))
	}
	name, finalMime, verr := ValidateContent(head, meta.Filename, meta.DeclaredMime, int8(meta.Category), s.o.Config)
	if verr != nil {
		s.removeObjectBestEffort(bucket, key)
		return sendUploadErr(stream, verr)
	}
	resp := s.persistUpload(ctx, stream, meta, bucket, key, name, finalMime, total, hex.EncodeToString(hasher.Sum(nil)))
	return stream.SendAndClose(resp)
}

// uploadLimit returns the category-specific byte ceiling: videos use the
// larger video limit while documents, images and voice use MaxSize.
func (s *Service) uploadLimit(category int8) int64 {
	if category == 4 && s.o.Config.VideoMaxSize > 0 {
		return s.o.Config.VideoMaxSize
	}
	return s.o.Config.MaxSize
}

func (s *Service) consumeChunks(stream pb.UploadStream, first *pb.UploadChunk, pw *io.PipeWriter, hasher io.Writer, total *int64, head *[]byte, limit int64) error {
	pending := first.Data
	for {
		var data []byte
		if len(pending) > 0 {
			data, pending = pending, nil
		} else {
			chunk, err := stream.Recv()
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return errno.New(errno.InvalidParam, "上传流中断")
			}
			if chunk != nil {
				data = chunk.Data
			}
		}
		if len(data) == 0 {
			continue
		}
		if err := s.acceptChunk(pw, hasher, total, head, data, limit); err != nil {
			return err
		}
	}
}

func (s *Service) acceptChunk(pw *io.PipeWriter, hasher io.Writer, total *int64, head *[]byte, data []byte, limit int64) error {
	if len(*head) < sniffLen {
		take := sniffLen - len(*head)
		if take > len(data) {
			take = len(data)
		}
		*head = append(*head, data[:take]...)
	}
	*total += int64(len(data))
	// R-03: reject as soon as the configured limit is crossed.
	if *total > limit {
		return errno.New(errno.FileTooLarge, "文件超过大小限制")
	}
	_, _ = hasher.Write(data)
	if _, err := pw.Write(data); err != nil {
		return errno.New(errno.UploadFailed, "")
	}
	return nil
}

func (s *Service) persistUpload(ctx context.Context, stream pb.UploadStream, meta *pb.UploadMeta, bucket, key, name, mimeType string, size int64, sha string) *pb.UploadResp {
	now := s.o.Now()
	row := &model.FileObject{
		ID:           uint64(s.o.IDs()),
		UploaderID:   uint64(meta.UploaderID),
		Bucket:       bucket,
		ObjectKey:    key,
		OriginalName: name,
		Size:         size,
		Mime:         mimeType,
		Sha256:       sha,
		Category:     int8(meta.Category),
		Status:       model.StatusActive,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	ev := outbox.Event{
		EventID:   uuid.NewString(),
		EventType: "file.uploaded",
		TraceID:   middleware.TraceID(ctx),
		Producer:  s.o.Config.Producer,
		Topic:     TopicIMEventFile,
		MsgKey:    strconv.FormatUint(row.ID, 10),
		Payload: uploadedPayload{
			FileID: int64(row.ID), UploaderID: int64(row.UploaderID),
			Category: int32(row.Category), Size: row.Size, Mime: row.Mime,
		},
		OccurredAt: now,
	}
	if err := s.o.Store.InsertWithOutbox(ctx, row, ev); err != nil {
		s.removeObjectBestEffort(bucket, key)
		s.o.Logger.Error("file record insert failed", slog.String("objectKey", key), slog.Any("error", err))
		return uploadErrResp(errno.New(errno.InternalError, "文件记录保存失败"))
	}
	resp := &pb.UploadResp{
		FileID: int64(row.ID), Name: row.OriginalName, Size: row.Size,
		Mime: row.Mime, Category: int32(row.Category),
	}
	url, expiresAt, err := s.o.OSS.PresignGet(row.Bucket, row.ObjectKey, s.o.Config.URLTTL, row.Mime, now)
	if err != nil {
		s.o.Logger.Warn("file upload presign failed", slog.Int64("fileId", int64(row.ID)), slog.Any("error", err))
		return resp
	}
	resp.URL = url
	resp.ExpiresAt = expiresAt.UnixMilli()
	return resp
}

func (s *Service) removeObjectBestEffort(bucket, key string) {
	ctx, cancel := s.cleanupCtx()
	defer cancel()
	_ = s.removeObject(ctx, bucket, key)
}

func sendUploadErr(stream pb.UploadStream, err error) error {
	return stream.SendAndClose(uploadErrResp(err))
}

func uploadErrResp(err error) *pb.UploadResp {
	e := errno.FromError(err)
	resp := &pb.UploadResp{}
	resp.SetError(e)
	return resp
}

func richStreamErr(err error) error {
	var biz *errno.Error
	if errors.As(err, &biz) && biz != nil {
		return biz
	}
	return errno.New(errno.UploadFailed, "")
}
