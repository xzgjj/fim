package pb

import (
	"context"

	"google.golang.org/grpc"

	"fim/pkg/rpcx"
)

// UserServer is the implementation interface of fim.user.User.
type UserServer interface {
	CreateUser(ctx context.Context, req *CreateUserReq) (*CreateUserResp, error)
	GetUser(ctx context.Context, req *GetUserReq) (*GetUserResp, error)
	UpdateUser(ctx context.Context, req *UpdateUserReq) (*UpdateUserResp, error)
	ListFriendIDs(ctx context.Context, req *ListFriendIDsReq) (*ListFriendIDsResp, error)
}

// RegisterUserServer registers srv on the gRPC server.
func RegisterUserServer(s grpc.ServiceRegistrar, srv UserServer) {
	s.RegisterService(&UserServiceDesc, srv)
}

// UserServiceDesc is the hand-written grpc.ServiceDesc for fim.user.User.
var UserServiceDesc = grpc.ServiceDesc{
	ServiceName: "fim.user.User",
	HandlerType: (*UserServer)(nil),
	Methods: []grpc.MethodDesc{
		{MethodName: "CreateUser", Handler: rpcx.UnaryHandler(newCreateUserResp, UserServer.CreateUser)},
		{MethodName: "GetUser", Handler: rpcx.UnaryHandler(newGetUserResp, UserServer.GetUser)},
		{MethodName: "UpdateUser", Handler: rpcx.UnaryHandler(newUpdateUserResp, UserServer.UpdateUser)},
		{MethodName: "ListFriendIDs", Handler: rpcx.UnaryHandler(newListFriendIDsResp, UserServer.ListFriendIDs)},
	},
	Streams:  []grpc.StreamDesc{},
	Metadata: "app/user/rpc/user.proto",
}

func newCreateUserResp() *CreateUserResp       { return &CreateUserResp{} }
func newGetUserResp() *GetUserResp             { return &GetUserResp{} }
func newUpdateUserResp() *UpdateUserResp       { return &UpdateUserResp{} }
func newListFriendIDsResp() *ListFriendIDsResp { return &ListFriendIDsResp{} }
