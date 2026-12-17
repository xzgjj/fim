// Package rpccodec configures a JSON codec ("json" content subtype) for
// go-zero zRPC (gRPC transport). Service contracts remain documented in
// <svc>.proto; handlers register plain Go request/response structs through a
// standard grpc.ServiceDesc, so the build needs no protoc toolchain.
package rpccodec

import (
	"context"
	"encoding/json"

	"google.golang.org/grpc"
	"google.golang.org/grpc/encoding"
)

// Codec marshals RPC messages as JSON.
type Codec struct{}

// Marshal implements encoding.Codec.
func (Codec) Marshal(v any) ([]byte, error) { return json.Marshal(v) }

// Unmarshal implements encoding.Codec.
func (Codec) Unmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }

// Name implements encoding.Codec.
func (Codec) Name() string { return "json" }

func init() {
	encoding.RegisterCodec(Codec{})
}

// ServerOptions forces the JSON codec on the server side regardless of the
// content subtype advertised by the client.
func ServerOptions() []grpc.ServerOption {
	return []grpc.ServerOption{grpc.ForceServerCodec(Codec{})}
}

// DialOptions makes client calls use the "json" content subtype.
func DialOptions() []grpc.DialOption {
	return []grpc.DialOption{grpc.WithDefaultCallOptions(grpc.CallContentSubtype("json"))}
}

// Invoke performs a unary RPC on conn using the JSON codec.
func Invoke(ctx context.Context, conn *grpc.ClientConn, method string, req, resp any) error {
	return conn.Invoke(ctx, method, req, resp)
}
