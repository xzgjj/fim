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
	GetUsers(ctx context.Context, req *GetUsersReq) (*GetUsersResp, error)
	UpdateUser(ctx context.Context, req *UpdateUserReq) (*UpdateUserResp, error)
	SearchUsers(ctx context.Context, req *SearchUsersReq) (*SearchUsersResp, error)
	ListFriendIDs(ctx context.Context, req *ListFriendIDsReq) (*ListFriendIDsResp, error)
	ApplyFriend(ctx context.Context, req *ApplyFriendReq) (*ApplyFriendResp, error)
	HandleFriendRequest(ctx context.Context, req *HandleFriendRequestReq) (*HandleFriendRequestResp, error)
	ListFriendRequests(ctx context.Context, req *ListFriendRequestsReq) (*ListFriendRequestsResp, error)
	CancelFriendRequest(ctx context.Context, req *CancelFriendRequestReq) (*CancelFriendRequestResp, error)
	DeleteFriend(ctx context.Context, req *DeleteFriendReq) (*DeleteFriendResp, error)
	ListFriends(ctx context.Context, req *ListFriendsReq) (*ListFriendsResp, error)
	BlockUser(ctx context.Context, req *BlockUserReq) (*BlockUserResp, error)
	UnblockUser(ctx context.Context, req *UnblockUserReq) (*UnblockUserResp, error)
	IsBlocked(ctx context.Context, req *IsBlockedReq) (*IsBlockedResp, error)
	IsBlockedBatch(ctx context.Context, req *IsBlockedBatchReq) (*IsBlockedBatchResp, error)
	IsFriend(ctx context.Context, req *IsFriendReq) (*IsFriendResp, error)
	AdminSetUserStatus(ctx context.Context, req *AdminSetUserStatusReq) (*AdminSetUserStatusResp, error)
	AdminListUsers(ctx context.Context, req *AdminListUsersReq) (*AdminListUsersResp, error)
	CountUsers(ctx context.Context, req *CountUsersReq) (*CountUsersResp, error)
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
		{MethodName: "GetUsers", Handler: rpcx.UnaryHandler(newGetUsersResp, UserServer.GetUsers)},
		{MethodName: "UpdateUser", Handler: rpcx.UnaryHandler(newUpdateUserResp, UserServer.UpdateUser)},
		{MethodName: "SearchUsers", Handler: rpcx.UnaryHandler(newSearchUsersResp, UserServer.SearchUsers)},
		{MethodName: "ListFriendIDs", Handler: rpcx.UnaryHandler(newListFriendIDsResp, UserServer.ListFriendIDs)},
		{MethodName: "ApplyFriend", Handler: rpcx.UnaryHandler(newApplyFriendResp, UserServer.ApplyFriend)},
		{MethodName: "HandleFriendRequest", Handler: rpcx.UnaryHandler(newHandleFriendRequestResp, UserServer.HandleFriendRequest)},
		{MethodName: "ListFriendRequests", Handler: rpcx.UnaryHandler(newListFriendRequestsResp, UserServer.ListFriendRequests)},
		{MethodName: "CancelFriendRequest", Handler: rpcx.UnaryHandler(newCancelFriendRequestResp, UserServer.CancelFriendRequest)},
		{MethodName: "DeleteFriend", Handler: rpcx.UnaryHandler(newDeleteFriendResp, UserServer.DeleteFriend)},
		{MethodName: "ListFriends", Handler: rpcx.UnaryHandler(newListFriendsResp, UserServer.ListFriends)},
		{MethodName: "BlockUser", Handler: rpcx.UnaryHandler(newBlockUserResp, UserServer.BlockUser)},
		{MethodName: "UnblockUser", Handler: rpcx.UnaryHandler(newUnblockUserResp, UserServer.UnblockUser)},
		{MethodName: "IsBlocked", Handler: rpcx.UnaryHandler(newIsBlockedResp, UserServer.IsBlocked)},
		{MethodName: "IsBlockedBatch", Handler: rpcx.UnaryHandler(newIsBlockedBatchResp, UserServer.IsBlockedBatch)},
		{MethodName: "IsFriend", Handler: rpcx.UnaryHandler(newIsFriendResp, UserServer.IsFriend)},
		{MethodName: "AdminSetUserStatus", Handler: rpcx.UnaryHandler(newAdminSetUserStatusResp, UserServer.AdminSetUserStatus)},
		{MethodName: "AdminListUsers", Handler: rpcx.UnaryHandler(newAdminListUsersResp, UserServer.AdminListUsers)},
		{MethodName: "CountUsers", Handler: rpcx.UnaryHandler(newCountUsersResp, UserServer.CountUsers)},
	},
	Streams:  []grpc.StreamDesc{},
	Metadata: "app/user/rpc/user.proto",
}

func newCreateUserResp() *CreateUserResp                   { return &CreateUserResp{} }
func newGetUserResp() *GetUserResp                         { return &GetUserResp{} }
func newGetUsersResp() *GetUsersResp                       { return &GetUsersResp{} }
func newUpdateUserResp() *UpdateUserResp                   { return &UpdateUserResp{} }
func newSearchUsersResp() *SearchUsersResp                 { return &SearchUsersResp{} }
func newListFriendIDsResp() *ListFriendIDsResp             { return &ListFriendIDsResp{} }
func newApplyFriendResp() *ApplyFriendResp                 { return &ApplyFriendResp{} }
func newHandleFriendRequestResp() *HandleFriendRequestResp { return &HandleFriendRequestResp{} }
func newListFriendRequestsResp() *ListFriendRequestsResp   { return &ListFriendRequestsResp{} }
func newCancelFriendRequestResp() *CancelFriendRequestResp { return &CancelFriendRequestResp{} }
func newDeleteFriendResp() *DeleteFriendResp               { return &DeleteFriendResp{} }
func newListFriendsResp() *ListFriendsResp                 { return &ListFriendsResp{} }
func newBlockUserResp() *BlockUserResp                     { return &BlockUserResp{} }
func newUnblockUserResp() *UnblockUserResp                 { return &UnblockUserResp{} }
func newIsBlockedResp() *IsBlockedResp                     { return &IsBlockedResp{} }
func newIsBlockedBatchResp() *IsBlockedBatchResp           { return &IsBlockedBatchResp{} }
func newIsFriendResp() *IsFriendResp                       { return &IsFriendResp{} }
func newAdminSetUserStatusResp() *AdminSetUserStatusResp   { return &AdminSetUserStatusResp{} }
func newAdminListUsersResp() *AdminListUsersResp           { return &AdminListUsersResp{} }
