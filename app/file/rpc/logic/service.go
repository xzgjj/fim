// Package logic implements the file domain service (spec4-1).
package logic

import (
	"context"
	"errors"
	"log/slog"
	"time"

	convpb "fim/app/conversation/rpc/pb"
	"fim/app/file/rpc/config"
	"fim/app/file/rpc/model"
	"fim/pkg/errno"
	"fim/pkg/oss"
)

// TopicIMEventFile is the Kafka topic carrying file audit events.
const TopicIMEventFile = "im.event.file"

// ConversationClient is the read-only conversation RPC surface consumed by
// the file service (spec4-1 F-06). Conversation never calls back into file.
type ConversationClient interface {
	CanAccessFile(ctx context.Context, req *convpb.CanAccessFileReq) (*convpb.CanAccessFileResp, error)
	IsFileReferenced(ctx context.Context, req *convpb.IsFileReferencedReq) (*convpb.IsFileReferencedResp, error)
}

// Options wires the file service dependencies.
type Options struct {
	Store  model.Store
	OSS    oss.Store
	Conv   ConversationClient
	IDs    func() int64
	Now    func() time.Time
	Config config.FileOptions
	Logger *slog.Logger
}

// Service implements pb.FileServer.
type Service struct {
	o Options
}

// New validates options and builds the service.
func New(o Options) (*Service, error) {
	if o.Store == nil {
		return nil, errors.New("file logic: store is required")
	}
	if o.OSS == nil {
		return nil, errors.New("file logic: oss is required")
	}
	if o.IDs == nil {
		return nil, errors.New("file logic: ids is required")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.Config.VideoMaxSize <= 0 {
		o.Config.VideoMaxSize = o.Config.MaxSize
	}
	if err := validateFileOptions(o.Config); err != nil {
		return nil, err
	}
	return &Service{o: o}, nil
}

func validateFileOptions(cfg config.FileOptions) error {
	if cfg.Bucket == "" {
		return errors.New("file logic: bucket is required")
	}
	if cfg.MaxSize <= 0 {
		return errors.New("file logic: maxSize must be positive")
	}
	if cfg.VideoMaxSize < cfg.MaxSize {
		return errors.New("file logic: videoMaxSize must not be less than maxSize")
	}
	if cfg.ChunkSize <= 0 {
		return errors.New("file logic: chunkSize must be positive")
	}
	if cfg.URLTTL <= 0 {
		return errors.New("file logic: urlTTL must be positive")
	}
	if cfg.UploadTimeout <= 0 {
		return errors.New("file logic: uploadTimeout must be positive")
	}
	if cfg.Producer == "" {
		return errors.New("file logic: producer is required")
	}
	if cfg.CleanupInterval <= 0 {
		return errors.New("file logic: cleanupInterval must be positive")
	}
	if cfg.CleanupBatch <= 0 {
		return errors.New("file logic: cleanupBatch must be positive")
	}
	if len(cfg.MimeWhitelist) == 0 {
		return errors.New("file logic: mime whitelist is required")
	}
	if len(cfg.ExtWhitelist) == 0 {
		return errors.New("file logic: ext whitelist is required")
	}
	return nil
}

// storeErr maps internal persistence failures to 80001 without leaking details.
func (s *Service) storeErr(op string, err error) error {
	var biz *errno.Error
	if errors.As(err, &biz) && biz != nil {
		return biz
	}
	s.o.Logger.Error("file store error", slog.String("op", op), slog.Any("error", err))
	return errno.New(errno.InternalError, "")
}

// convErr maps conversation RPC failures to 80001.
func (s *Service) convErr(op string, err error) error {
	var biz *errno.Error
	if errors.As(err, &biz) && biz != nil && biz.Code != errno.InternalError {
		return err
	}
	s.o.Logger.Error("file conversation dependency error", slog.String("op", op), slog.Any("error", err))
	return errno.New(errno.InternalError, "")
}

// cleanupCtx returns a bounded context independent of a canceled caller so
// compensation (object removal) still runs after aborts.
func (s *Service) cleanupCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), s.o.Config.UploadTimeout)
}

func (s *Service) removeObject(ctx context.Context, bucket, key string) error {
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	err := s.o.OSS.RemoveObject(cctx, bucket, key)
	if err != nil {
		s.o.Logger.Warn("file object cleanup failed", slog.String("objectKey", key), slog.Any("error", err))
	}
	return err
}
