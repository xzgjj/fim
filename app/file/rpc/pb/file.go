// Package pb defines the File RPC contract (see file.proto and spec4-1).
package pb

import (
	"context"

	"google.golang.org/grpc"

	"fim/pkg/rpcx"
)

// File RPC method paths.
const (
	MethodUpload      = "/fim.file.File/Upload"
	MethodGetFile     = "/fim.file.File/GetFile"
	MethodGetFileMeta = "/fim.file.File/GetFileMeta"
	MethodDeleteFile  = "/fim.file.File/DeleteFile"
	MethodGetFiles    = "/fim.file.File/GetFiles"
)

// UploadMeta is the first frame of the Upload client-streaming RPC.
type UploadMeta struct {
	Filename     string `json:"filename"`
	DeclaredMime string `json:"declaredMime"`
	Category     int32  `json:"category"`
	UploaderID   int64  `json:"uploaderId"`
}

// UploadChunk carries either the initial metadata or one data chunk.
type UploadChunk struct {
	Meta *UploadMeta `json:"meta,omitempty"`
	Data []byte      `json:"data,omitempty"`
}

// UploadResp is the final Upload response carrying the persisted file.
type UploadResp struct {
	rpcx.Base
	FileID    int64  `json:"fileId"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Mime      string `json:"mime"`
	Category  int32  `json:"category"`
	URL       string `json:"url,omitempty"`
	ExpiresAt int64  `json:"expiresAt,omitempty"`
}

// RespBase implements rpcx.Envelope.
func (r *UploadResp) RespBase() *rpcx.Base { return &r.Base }

// FileMeta is the shareable file metadata projection.
type FileMeta struct {
	ID         int64  `json:"id"`
	UploaderID int64  `json:"uploaderId"`
	Name       string `json:"name"`
	Size       int64  `json:"size"`
	Mime       string `json:"mime"`
	Category   int32  `json:"category"`
	Status     int32  `json:"status"`
}

// GetFileReq asks for metadata plus a short-lived download URL.
type GetFileReq struct {
	UserID   int64 `json:"userId"`
	FileID   int64 `json:"fileId"`
	Download bool  `json:"download,omitempty"`
}

// GetFileResp carries the authorized file view.
type GetFileResp struct {
	rpcx.Base
	FileID     int64  `json:"fileId"`
	Name       string `json:"name"`
	Size       int64  `json:"size"`
	Mime       string `json:"mime"`
	Category   int32  `json:"category"`
	UploaderID int64  `json:"uploaderId"`
	URL        string `json:"url"`
	ExpiresAt  int64  `json:"expiresAt"`
}

// RespBase implements rpcx.Envelope.
func (r *GetFileResp) RespBase() *rpcx.Base { return &r.Base }

// GetFileMetaReq asks for trusted metadata used by gateway message validation.
type GetFileMetaReq struct {
	FileID int64 `json:"fileId"`
}

// GetFileMetaResp carries the metadata (Status is returned so callers can
// reject soft-deleted rows without leaking existence details).
type GetFileMetaResp struct {
	rpcx.Base
	Meta *FileMeta `json:"meta,omitempty"`
}

// RespBase implements rpcx.Envelope.
func (r *GetFileMetaResp) RespBase() *rpcx.Base { return &r.Base }

// DeleteFileReq deletes a file owned by UserID.
type DeleteFileReq struct {
	UserID int64 `json:"userId"`
	FileID int64 `json:"fileId"`
}

// DeleteFileResp is empty on success.
type DeleteFileResp struct {
	rpcx.Base
}

// RespBase implements rpcx.Envelope.
func (r *DeleteFileResp) RespBase() *rpcx.Base { return &r.Base }

// GetFilesReq batch-loads metadata for message hydration.
type GetFilesReq struct {
	FileIDs []int64 `json:"fileIds"`
}

// GetFilesResp carries the found metadata rows in request order.
type GetFilesResp struct {
	rpcx.Base
	Files []FileMeta `json:"files"`
}

// RespBase implements rpcx.Envelope.
func (r *GetFilesResp) RespBase() *rpcx.Base { return &r.Base }

// UploadStream is the server-side stream surface of Upload.
type UploadStream interface {
	Context() context.Context
	Recv() (*UploadChunk, error)
	SendAndClose(*UploadResp) error
}

// FileServer is the implementation interface of fim.file.File.
type FileServer interface {
	Upload(stream UploadStream) error
	GetFile(ctx context.Context, req *GetFileReq) (*GetFileResp, error)
	GetFileMeta(ctx context.Context, req *GetFileMetaReq) (*GetFileMetaResp, error)
	DeleteFile(ctx context.Context, req *DeleteFileReq) (*DeleteFileResp, error)
	GetFiles(ctx context.Context, req *GetFilesReq) (*GetFilesResp, error)
}

// UploadStreamDesc is the grpc.StreamDesc for the bidi Upload RPC.
var UploadStreamDesc = grpc.StreamDesc{
	StreamName:    "Upload",
	ServerStreams: true,
	ClientStreams: true,
}

// RegisterFileServer registers srv on the gRPC server.
func RegisterFileServer(s grpc.ServiceRegistrar, srv FileServer) {
	s.RegisterService(&FileServiceDesc, srv)
}

// FileServiceDesc is the hand-written grpc.ServiceDesc.
var FileServiceDesc = grpc.ServiceDesc{
	ServiceName: "fim.file.File",
	HandlerType: (*FileServer)(nil),
	Methods: []grpc.MethodDesc{
		{MethodName: "GetFile", Handler: rpcx.UnaryHandler(newGetFileResp, FileServer.GetFile)},
		{MethodName: "GetFileMeta", Handler: rpcx.UnaryHandler(newGetFileMetaResp, FileServer.GetFileMeta)},
		{MethodName: "DeleteFile", Handler: rpcx.UnaryHandler(newDeleteFileResp, FileServer.DeleteFile)},
		{MethodName: "GetFiles", Handler: rpcx.UnaryHandler(newGetFilesResp, FileServer.GetFiles)},
	},
	Streams: []grpc.StreamDesc{
		{
			StreamName:    "Upload",
			Handler:       uploadHandler,
			ServerStreams: true,
			ClientStreams: true,
		},
	},
	Metadata: "app/file/rpc/file.proto",
}

func uploadHandler(srv any, stream grpc.ServerStream) error {
	typed, ok := srv.(FileServer)
	if !ok {
		return stream.SendMsg(&UploadResp{Base: rpcx.Base{Code: 80001, Message: "服务不可用"}})
	}
	return typed.Upload(&grpcUploadStream{ServerStream: stream})
}

type grpcUploadStream struct {
	grpc.ServerStream
}

func (s *grpcUploadStream) Recv() (*UploadChunk, error) {
	chunk := &UploadChunk{}
	if err := s.RecvMsg(chunk); err != nil {
		return nil, err
	}
	return chunk, nil
}

func (s *grpcUploadStream) SendAndClose(resp *UploadResp) error {
	return s.SendMsg(resp)
}

func newGetFileResp() *GetFileResp         { return &GetFileResp{} }
func newGetFileMetaResp() *GetFileMetaResp { return &GetFileMetaResp{} }
func newDeleteFileResp() *DeleteFileResp   { return &DeleteFileResp{} }
func newGetFilesResp() *GetFilesResp       { return &GetFilesResp{} }
