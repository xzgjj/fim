// Package rpcx adds the FIM RPC response envelope (business code + message)
// and JSON-over-zRPC helpers on top of go-zero zRPC and gRPC.
package rpcx

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"

	"fim/pkg/errno"
	"fim/pkg/observability"
	"fim/pkg/rpccodec"
)

// Base is embedded in every RPC response so business errors cross the wire
// without relying on gRPC status details.
type Base struct {
	Code    int32  `json:"code"`
	Message string `json:"message"`
}

// SetError records err (normalized via errno.FromError) in the envelope.
func (b *Base) SetError(err error) {
	e := errno.FromError(err)
	b.Code = int32(e.Code)
	b.Message = e.Msg
}

// Err converts the envelope back into a business error, or nil when OK.
func (b *Base) Err() error {
	if b.Code == 0 {
		return nil
	}
	return errno.New(errno.Code(b.Code), b.Message)
}

// Envelope is implemented by every RPC response type.
type Envelope interface {
	RespBase() *Base
}

// Call invokes a unary RPC and maps transport failures to 80001 without
// exposing internal details. Business codes from Base are returned as errno.Error.
func Call(ctx context.Context, conn *grpc.ClientConn, method string, req any, resp Envelope) error {
	ctx = observability.InjectOutgoing(ctx)
	start := time.Now()
	invokeErr := rpccodec.Invoke(ctx, conn, method, req, resp)
	if invokeErr != nil {
		observability.ObserveClientCall(method, time.Since(start), true)
		return errno.New(errno.InternalError, "服务暂不可用")
	}
	bizErr := resp.RespBase().Err()
	observability.ObserveClientCall(method, time.Since(start), bizErr != nil)
	return bizErr
}

// UnaryHandler builds a grpc.MethodDesc handler bound to a typed service method.
// Business errors are encoded into the response Base; transport-level malformed
// requests map to 10001.
func UnaryHandler[S any, Req any, Resp Envelope](
	newResp func() Resp,
	call func(S, context.Context, *Req) (Resp, error),
) func(any, context.Context, func(any) error, grpc.UnaryServerInterceptor) (any, error) {
	return func(srv any, ctx context.Context, dec func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
		in := new(Req)
		if err := dec(in); err != nil {
			resp := newResp()
			resp.RespBase().SetError(errno.New(errno.InvalidParam, "请求解码失败"))
			return resp, nil
		}
		typed, ok := srv.(S)
		if !ok {
			resp := newResp()
			resp.RespBase().SetError(errno.New(errno.InternalError, ""))
			return resp, nil
		}
		resp, err := call(typed, ctx, in)
		if err != nil {
			resp = newResp()
			resp.RespBase().SetError(err)
		}
		return resp, nil
	}
}

// Dial creates a zRPC client using the JSON codec and direct endpoints.
// The returned cleanup func closes the underlying client connection.
func Dial(endpoints []string, timeout time.Duration) (*grpc.ClientConn, func(), error) {
	conf := zrpc.RpcClientConf{
		Endpoints: endpoints,
		NonBlock:  true,
		Timeout:   timeout.Milliseconds(),
		Middlewares: zrpc.ClientMiddlewaresConf{
			Trace: true, Duration: true, Prometheus: false, Breaker: true, Timeout: true,
		},
	}
	client, err := zrpc.NewClient(conf, zrpc.WithDialOption(grpc.WithDefaultCallOptions(grpc.CallContentSubtype("json"))))
	if err != nil {
		return nil, nil, err
	}
	conn := client.Conn()
	return conn, func() { _ = conn.Close() }, nil
}
