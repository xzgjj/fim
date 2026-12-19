// Package client is the typed RPC client for fim.file.File.
package client

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"google.golang.org/grpc"

	"fim/app/file/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/rpcx"
)

// Client wraps a JSON-codec gRPC connection to the file service.
type Client struct {
	conn *grpc.ClientConn
}

// New dials the file service endpoints.
func New(endpoints []string, timeout time.Duration) (*Client, error) {
	conn, cleanup, err := rpcx.Dial(endpoints, timeout)
	if err != nil {
		return nil, err
	}
	c := &Client{conn: conn}
	_ = cleanup
	return c, nil
}

// Close releases the underlying connection.
func (c *Client) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

func unavailable() error { return errno.New(errno.InternalError, "服务暂不可用") }

// Upload streams metadata plus the payload read from r into the file service.
// r is never fully buffered: chunks are sent as the caller produces them.
func (c *Client) Upload(ctx context.Context, meta *pb.UploadMeta, r io.Reader, chunkSize int) (*pb.UploadResp, error) {
	if meta == nil {
		return nil, errno.New(errno.InvalidParam, "上传参数无效")
	}
	if r == nil {
		return nil, errno.New(errno.InvalidParam, "上传参数无效")
	}
	if chunkSize <= 0 {
		return nil, errno.New(errno.InvalidParam, "上传参数无效")
	}
	stream, err := c.conn.NewStream(ctx, &pb.UploadStreamDesc, pb.MethodUpload)
	if err != nil {
		return nil, unavailable()
	}
	if err := stream.SendMsg(&pb.UploadChunk{Meta: meta}); err != nil {
		return nil, unavailable()
	}
	if err := sendUploadChunks(stream, r, make([]byte, chunkSize)); err != nil {
		return nil, err
	}
	if err := stream.CloseSend(); err != nil {
		return nil, unavailable()
	}
	resp := &pb.UploadResp{}
	if err := stream.RecvMsg(resp); err != nil {
		return nil, unavailable()
	}
	if err := resp.Err(); err != nil {
		return nil, err
	}
	return resp, nil
}

func sendUploadChunks(stream interface {
	SendMsg(any) error
}, r io.Reader, buf []byte) error {
	for {
		n, readErr := io.ReadFull(r, buf)
		if n > 0 {
			data := make([]byte, n)
			copy(data, buf[:n])
			if err := stream.SendMsg(&pb.UploadChunk{Data: data}); err != nil {
				return unavailable()
			}
		}
		if errors.Is(readErr, io.EOF) || errors.Is(readErr, io.ErrUnexpectedEOF) {
			return nil
		}
		if readErr != nil {
			return uploadReadErr(readErr)
		}
	}
}

func uploadReadErr(err error) error {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		return errno.New(errno.PayloadTooLarge, "")
	}
	return errno.New(errno.InvalidParam, "读取上传内容失败")
}

// GetFile fetches metadata plus a signed download URL.
func (c *Client) GetFile(ctx context.Context, req *pb.GetFileReq) (*pb.GetFileResp, error) {
	resp := &pb.GetFileResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodGetFile, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// GetFileMeta fetches trusted metadata for internal validation.
func (c *Client) GetFileMeta(ctx context.Context, req *pb.GetFileMetaReq) (*pb.GetFileMetaResp, error) {
	resp := &pb.GetFileMetaResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodGetFileMeta, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// DeleteFile deletes a file owned by the caller.
func (c *Client) DeleteFile(ctx context.Context, req *pb.DeleteFileReq) (*pb.DeleteFileResp, error) {
	resp := &pb.DeleteFileResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodDeleteFile, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// GetFiles batch-loads metadata.
func (c *Client) GetFiles(ctx context.Context, req *pb.GetFilesReq) (*pb.GetFilesResp, error) {
	resp := &pb.GetFilesResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodGetFiles, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}
