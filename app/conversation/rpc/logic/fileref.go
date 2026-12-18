package logic

import (
	"context"

	"fim/app/conversation/rpc/pb"
	"fim/pkg/errno"
)

// CanAccessFile reports whether userID may read fileID through an active
// conversation membership (spec4-1 F-06).
func (s *Service) CanAccessFile(ctx context.Context, req *pb.CanAccessFileReq) (*pb.CanAccessFileResp, error) {
	if req == nil || req.UserID <= 0 || req.FileID <= 0 {
		return nil, errno.New(errno.InvalidParam, "文件访问参数无效")
	}
	allowed, err := s.o.Store.CanAccessFile(ctx, req.UserID, req.FileID)
	if err != nil {
		return nil, s.storeErr("can access file", err, 0)
	}
	return &pb.CanAccessFileResp{Allowed: allowed}, nil
}

// IsFileReferenced reports whether any message references fileID (spec4-1
// F-05 delete guard).
func (s *Service) IsFileReferenced(ctx context.Context, req *pb.IsFileReferencedReq) (*pb.IsFileReferencedResp, error) {
	if req == nil || req.FileID <= 0 {
		return nil, errno.New(errno.InvalidParam, "文件引用参数无效")
	}
	referenced, err := s.o.Store.IsFileReferenced(ctx, req.FileID)
	if err != nil {
		return nil, s.storeErr("is file referenced", err, 0)
	}
	return &pb.IsFileReferencedResp{Referenced: referenced}, nil
}
