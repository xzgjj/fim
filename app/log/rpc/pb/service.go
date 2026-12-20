package pb

import (
	"context"

	"google.golang.org/grpc"

	"fim/pkg/rpcx"
)

// LogServer is the implementation interface of fim.log.Log.
type LogServer interface {
	QueryLogs(ctx context.Context, req *QueryLogsReq) (*QueryLogsResp, error)
	WriteBatch(ctx context.Context, req *WriteBatchReq) (*WriteBatchResp, error)
	StatsErrorRate(ctx context.Context, req *StatsErrorRateReq) (*StatsErrorRateResp, error)
}

// RegisterLogServer registers srv on the gRPC server.
func RegisterLogServer(s grpc.ServiceRegistrar, srv LogServer) {
	s.RegisterService(&LogServiceDesc, srv)
}

// LogServiceDesc is the hand-written grpc.ServiceDesc for fim.log.Log.
var LogServiceDesc = grpc.ServiceDesc{
	ServiceName: "fim.log.Log",
	HandlerType: (*LogServer)(nil),
	Methods: []grpc.MethodDesc{
		{MethodName: "QueryLogs", Handler: rpcx.UnaryHandler(newQueryLogsResp, LogServer.QueryLogs)},
		{MethodName: "WriteBatch", Handler: rpcx.UnaryHandler(newWriteBatchResp, LogServer.WriteBatch)},
		{MethodName: "StatsErrorRate", Handler: rpcx.UnaryHandler(newStatsErrorRateResp, LogServer.StatsErrorRate)},
	},
	Streams:  []grpc.StreamDesc{},
	Metadata: "app/log/rpc/log.proto",
}

func newQueryLogsResp() *QueryLogsResp           { return &QueryLogsResp{} }
func newWriteBatchResp() *WriteBatchResp         { return &WriteBatchResp{} }
func newStatsErrorRateResp() *StatsErrorRateResp { return &StatsErrorRateResp{} }
