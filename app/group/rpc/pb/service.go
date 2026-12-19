package pb

import (
	"context"

	"google.golang.org/grpc"

	"fim/pkg/rpcx"
)

// GroupServer is the implementation interface of fim.group.Group.
type GroupServer interface {
	CreateGroup(ctx context.Context, req *CreateGroupReq) (*CreateGroupResp, error)
	GetGroup(ctx context.Context, req *GetGroupReq) (*GetGroupResp, error)
	GetGroups(ctx context.Context, req *GetGroupsReq) (*GetGroupsResp, error)
	UpdateGroup(ctx context.Context, req *UpdateGroupReq) (*UpdateGroupResp, error)
	SearchGroups(ctx context.Context, req *SearchGroupsReq) (*SearchGroupsResp, error)
	ListMyGroups(ctx context.Context, req *ListMyGroupsReq) (*ListMyGroupsResp, error)
	ListMembers(ctx context.Context, req *ListMembersReq) (*ListMembersResp, error)
	InviteMembers(ctx context.Context, req *InviteMembersReq) (*InviteMembersResp, error)
	ApplyJoin(ctx context.Context, req *ApplyJoinReq) (*ApplyJoinResp, error)
	HandleJoinRequest(ctx context.Context, req *HandleJoinRequestReq) (*HandleJoinRequestResp, error)
	ListJoinRequests(ctx context.Context, req *ListJoinRequestsReq) (*ListJoinRequestsResp, error)
	KickMember(ctx context.Context, req *KickMemberReq) (*KickMemberResp, error)
	LeaveGroup(ctx context.Context, req *LeaveGroupReq) (*LeaveGroupResp, error)
	SetMemberRole(ctx context.Context, req *SetMemberRoleReq) (*SetMemberRoleResp, error)
	MuteMember(ctx context.Context, req *MuteMemberReq) (*MuteMemberResp, error)
	SetMuteAll(ctx context.Context, req *SetMuteAllReq) (*SetMuteAllResp, error)
	PublishNotice(ctx context.Context, req *PublishNoticeReq) (*PublishNoticeResp, error)
	UpdateNotice(ctx context.Context, req *UpdateNoticeReq) (*UpdateNoticeResp, error)
	DeleteNotice(ctx context.Context, req *DeleteNoticeReq) (*DeleteNoticeResp, error)
	ListNotices(ctx context.Context, req *ListNoticesReq) (*ListNoticesResp, error)
	DisbandGroup(ctx context.Context, req *DisbandGroupReq) (*DisbandGroupResp, error)
	CheckSendPermission(ctx context.Context, req *CheckSendPermissionReq) (*CheckSendPermissionResp, error)
	ListMemberIDs(ctx context.Context, req *ListMemberIDsReq) (*ListMemberIDsResp, error)
	AdminSetGroupStatus(ctx context.Context, req *AdminSetGroupStatusReq) (*AdminSetGroupStatusResp, error)
	AdminListGroups(ctx context.Context, req *AdminListGroupsReq) (*AdminListGroupsResp, error)
	CountGroups(ctx context.Context, req *CountGroupsReq) (*CountGroupsResp, error)
}

// RegisterGroupServer registers srv on the gRPC server.
func RegisterGroupServer(s grpc.ServiceRegistrar, srv GroupServer) {
	s.RegisterService(&GroupServiceDesc, srv)
}

// GroupServiceDesc is the hand-written grpc.ServiceDesc for fim.group.Group.
var GroupServiceDesc = grpc.ServiceDesc{
	ServiceName: "fim.group.Group",
	HandlerType: (*GroupServer)(nil),
	Methods: []grpc.MethodDesc{
		{MethodName: "CreateGroup", Handler: rpcx.UnaryHandler(newCreateGroupResp, GroupServer.CreateGroup)},
		{MethodName: "GetGroup", Handler: rpcx.UnaryHandler(newGetGroupResp, GroupServer.GetGroup)},
		{MethodName: "GetGroups", Handler: rpcx.UnaryHandler(newGetGroupsResp, GroupServer.GetGroups)},
		{MethodName: "UpdateGroup", Handler: rpcx.UnaryHandler(newUpdateGroupResp, GroupServer.UpdateGroup)},
		{MethodName: "SearchGroups", Handler: rpcx.UnaryHandler(newSearchGroupsResp, GroupServer.SearchGroups)},
		{MethodName: "ListMyGroups", Handler: rpcx.UnaryHandler(newListMyGroupsResp, GroupServer.ListMyGroups)},
		{MethodName: "ListMembers", Handler: rpcx.UnaryHandler(newListMembersResp, GroupServer.ListMembers)},
		{MethodName: "InviteMembers", Handler: rpcx.UnaryHandler(newInviteMembersResp, GroupServer.InviteMembers)},
		{MethodName: "ApplyJoin", Handler: rpcx.UnaryHandler(newApplyJoinResp, GroupServer.ApplyJoin)},
		{MethodName: "HandleJoinRequest", Handler: rpcx.UnaryHandler(newHandleJoinRequestResp, GroupServer.HandleJoinRequest)},
		{MethodName: "ListJoinRequests", Handler: rpcx.UnaryHandler(newListJoinRequestsResp, GroupServer.ListJoinRequests)},
		{MethodName: "KickMember", Handler: rpcx.UnaryHandler(newKickMemberResp, GroupServer.KickMember)},
		{MethodName: "LeaveGroup", Handler: rpcx.UnaryHandler(newLeaveGroupResp, GroupServer.LeaveGroup)},
		{MethodName: "SetMemberRole", Handler: rpcx.UnaryHandler(newSetMemberRoleResp, GroupServer.SetMemberRole)},
		{MethodName: "MuteMember", Handler: rpcx.UnaryHandler(newMuteMemberResp, GroupServer.MuteMember)},
		{MethodName: "SetMuteAll", Handler: rpcx.UnaryHandler(newSetMuteAllResp, GroupServer.SetMuteAll)},
		{MethodName: "PublishNotice", Handler: rpcx.UnaryHandler(newPublishNoticeResp, GroupServer.PublishNotice)},
		{MethodName: "UpdateNotice", Handler: rpcx.UnaryHandler(newUpdateNoticeResp, GroupServer.UpdateNotice)},
		{MethodName: "DeleteNotice", Handler: rpcx.UnaryHandler(newDeleteNoticeResp, GroupServer.DeleteNotice)},
		{MethodName: "ListNotices", Handler: rpcx.UnaryHandler(newListNoticesResp, GroupServer.ListNotices)},
		{MethodName: "DisbandGroup", Handler: rpcx.UnaryHandler(newDisbandGroupResp, GroupServer.DisbandGroup)},
		{MethodName: "CheckSendPermission", Handler: rpcx.UnaryHandler(newCheckSendPermissionResp, GroupServer.CheckSendPermission)},
		{MethodName: "ListMemberIDs", Handler: rpcx.UnaryHandler(newListMemberIDsResp, GroupServer.ListMemberIDs)},
		{MethodName: "AdminSetGroupStatus", Handler: rpcx.UnaryHandler(newAdminSetGroupStatusResp, GroupServer.AdminSetGroupStatus)},
		{MethodName: "AdminListGroups", Handler: rpcx.UnaryHandler(newAdminListGroupsResp, GroupServer.AdminListGroups)},
		{MethodName: "CountGroups", Handler: rpcx.UnaryHandler(newCountGroupsResp, GroupServer.CountGroups)},
	},
	Streams:  []grpc.StreamDesc{},
	Metadata: "app/group/rpc/group.proto",
}

func newCreateGroupResp() *CreateGroupResp                 { return &CreateGroupResp{} }
func newGetGroupResp() *GetGroupResp                       { return &GetGroupResp{} }
func newGetGroupsResp() *GetGroupsResp                     { return &GetGroupsResp{} }
func newUpdateGroupResp() *UpdateGroupResp                 { return &UpdateGroupResp{} }
func newSearchGroupsResp() *SearchGroupsResp               { return &SearchGroupsResp{} }
func newListMyGroupsResp() *ListMyGroupsResp               { return &ListMyGroupsResp{} }
func newListMembersResp() *ListMembersResp                 { return &ListMembersResp{} }
func newInviteMembersResp() *InviteMembersResp             { return &InviteMembersResp{} }
func newApplyJoinResp() *ApplyJoinResp                     { return &ApplyJoinResp{} }
func newHandleJoinRequestResp() *HandleJoinRequestResp     { return &HandleJoinRequestResp{} }
func newListJoinRequestsResp() *ListJoinRequestsResp       { return &ListJoinRequestsResp{} }
func newKickMemberResp() *KickMemberResp                   { return &KickMemberResp{} }
func newLeaveGroupResp() *LeaveGroupResp                   { return &LeaveGroupResp{} }
func newSetMemberRoleResp() *SetMemberRoleResp             { return &SetMemberRoleResp{} }
func newMuteMemberResp() *MuteMemberResp                   { return &MuteMemberResp{} }
func newSetMuteAllResp() *SetMuteAllResp                   { return &SetMuteAllResp{} }
func newPublishNoticeResp() *PublishNoticeResp             { return &PublishNoticeResp{} }
func newUpdateNoticeResp() *UpdateNoticeResp               { return &UpdateNoticeResp{} }
func newDeleteNoticeResp() *DeleteNoticeResp               { return &DeleteNoticeResp{} }
func newListNoticesResp() *ListNoticesResp                 { return &ListNoticesResp{} }
func newDisbandGroupResp() *DisbandGroupResp               { return &DisbandGroupResp{} }
func newCheckSendPermissionResp() *CheckSendPermissionResp { return &CheckSendPermissionResp{} }
func newListMemberIDsResp() *ListMemberIDsResp             { return &ListMemberIDsResp{} }
func newAdminSetGroupStatusResp() *AdminSetGroupStatusResp { return &AdminSetGroupStatusResp{} }
func newAdminListGroupsResp() *AdminListGroupsResp         { return &AdminListGroupsResp{} }
