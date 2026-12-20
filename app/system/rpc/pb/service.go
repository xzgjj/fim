package pb

import (
	"context"

	"google.golang.org/grpc"

	"fim/pkg/rpcx"
)

// SystemServer is the implementation interface of fim.system.System.
type SystemServer interface {
	AdminLogin(ctx context.Context, req *AdminLoginReq) (*AdminLoginResp, error)
	AdminChangePassword(ctx context.Context, req *AdminChangePasswordReq) (*AdminChangePasswordResp, error)
	AdminListUsers(ctx context.Context, req *AdminListUsersReq) (*AdminListUsersResp, error)
	AdminSetUserStatus(ctx context.Context, req *AdminSetUserStatusReq) (*AdminSetUserStatusResp, error)
	AdminListGroups(ctx context.Context, req *AdminListGroupsReq) (*AdminListGroupsResp, error)
	AdminSetGroupStatus(ctx context.Context, req *AdminSetGroupStatusReq) (*AdminSetGroupStatusResp, error)
	StatsOverview(ctx context.Context, req *StatsOverviewReq) (*StatsOverviewResp, error)
	StatsDaily(ctx context.Context, req *StatsDailyReq) (*StatsDailyResp, error)
	ListConfigs(ctx context.Context, req *ListConfigsReq) (*ListConfigsResp, error)
	GetConfigs(ctx context.Context, req *GetConfigsReq) (*GetConfigsResp, error)
	SetConfig(ctx context.Context, req *SetConfigReq) (*SetConfigResp, error)
	DeleteConfig(ctx context.Context, req *DeleteConfigReq) (*DeleteConfigResp, error)
	ListAnnouncements(ctx context.Context, req *ListAnnouncementsReq) (*ListAnnouncementsResp, error)
	CreateAnnouncement(ctx context.Context, req *CreateAnnouncementReq) (*CreateAnnouncementResp, error)
	UpdateAnnouncement(ctx context.Context, req *UpdateAnnouncementReq) (*UpdateAnnouncementResp, error)
	PublishAnnouncement(ctx context.Context, req *AnnouncementActionReq) (*PublishAnnouncementResp, error)
	OfflineAnnouncement(ctx context.Context, req *AnnouncementActionReq) (*OfflineAnnouncementResp, error)
	DeleteAnnouncement(ctx context.Context, req *AnnouncementActionReq) (*DeleteAnnouncementResp, error)
	ActiveAnnouncements(ctx context.Context, req *ActiveAnnouncementsReq) (*ActiveAnnouncementsResp, error)
}

// RegisterSystemServer registers srv on the gRPC server.
func RegisterSystemServer(s grpc.ServiceRegistrar, srv SystemServer) {
	s.RegisterService(&SystemServiceDesc, srv)
}

// SystemServiceDesc is the hand-written grpc.ServiceDesc for fim.system.System.
var SystemServiceDesc = grpc.ServiceDesc{
	ServiceName: "fim.system.System",
	HandlerType: (*SystemServer)(nil),
	Methods: []grpc.MethodDesc{
		{MethodName: "AdminLogin", Handler: rpcx.UnaryHandler(newAdminLoginResp, SystemServer.AdminLogin)},
		{MethodName: "AdminChangePassword", Handler: rpcx.UnaryHandler(newAdminChangePasswordResp, SystemServer.AdminChangePassword)},
		{MethodName: "AdminListUsers", Handler: rpcx.UnaryHandler(newAdminListUsersResp, SystemServer.AdminListUsers)},
		{MethodName: "AdminSetUserStatus", Handler: rpcx.UnaryHandler(newAdminSetUserStatusResp, SystemServer.AdminSetUserStatus)},
		{MethodName: "AdminListGroups", Handler: rpcx.UnaryHandler(newAdminListGroupsResp, SystemServer.AdminListGroups)},
		{MethodName: "AdminSetGroupStatus", Handler: rpcx.UnaryHandler(newAdminSetGroupStatusResp, SystemServer.AdminSetGroupStatus)},
		{MethodName: "StatsOverview", Handler: rpcx.UnaryHandler(newStatsOverviewResp, SystemServer.StatsOverview)},
		{MethodName: "StatsDaily", Handler: rpcx.UnaryHandler(newStatsDailyResp, SystemServer.StatsDaily)},
		{MethodName: "ListConfigs", Handler: rpcx.UnaryHandler(newListConfigsResp, SystemServer.ListConfigs)},
		{MethodName: "GetConfigs", Handler: rpcx.UnaryHandler(newGetConfigsResp, SystemServer.GetConfigs)},
		{MethodName: "SetConfig", Handler: rpcx.UnaryHandler(newSetConfigResp, SystemServer.SetConfig)},
		{MethodName: "DeleteConfig", Handler: rpcx.UnaryHandler(newDeleteConfigResp, SystemServer.DeleteConfig)},
		{MethodName: "ListAnnouncements", Handler: rpcx.UnaryHandler(newListAnnouncementsResp, SystemServer.ListAnnouncements)},
		{MethodName: "CreateAnnouncement", Handler: rpcx.UnaryHandler(newCreateAnnouncementResp, SystemServer.CreateAnnouncement)},
		{MethodName: "UpdateAnnouncement", Handler: rpcx.UnaryHandler(newUpdateAnnouncementResp, SystemServer.UpdateAnnouncement)},
		{MethodName: "PublishAnnouncement", Handler: rpcx.UnaryHandler(newPublishAnnouncementResp, SystemServer.PublishAnnouncement)},
		{MethodName: "OfflineAnnouncement", Handler: rpcx.UnaryHandler(newOfflineAnnouncementResp, SystemServer.OfflineAnnouncement)},
		{MethodName: "DeleteAnnouncement", Handler: rpcx.UnaryHandler(newDeleteAnnouncementResp, SystemServer.DeleteAnnouncement)},
		{MethodName: "ActiveAnnouncements", Handler: rpcx.UnaryHandler(newActiveAnnouncementsResp, SystemServer.ActiveAnnouncements)},
	},
	Streams:  []grpc.StreamDesc{},
	Metadata: "app/system/rpc/system.proto",
}

func newAdminLoginResp() *AdminLoginResp                   { return &AdminLoginResp{} }
func newAdminChangePasswordResp() *AdminChangePasswordResp { return &AdminChangePasswordResp{} }
func newAdminListUsersResp() *AdminListUsersResp           { return &AdminListUsersResp{} }
func newAdminSetUserStatusResp() *AdminSetUserStatusResp   { return &AdminSetUserStatusResp{} }
func newAdminListGroupsResp() *AdminListGroupsResp         { return &AdminListGroupsResp{} }
func newAdminSetGroupStatusResp() *AdminSetGroupStatusResp { return &AdminSetGroupStatusResp{} }
func newStatsOverviewResp() *StatsOverviewResp             { return &StatsOverviewResp{} }
func newStatsDailyResp() *StatsDailyResp                   { return &StatsDailyResp{} }
func newListConfigsResp() *ListConfigsResp                 { return &ListConfigsResp{} }
func newGetConfigsResp() *GetConfigsResp                   { return &GetConfigsResp{} }
func newSetConfigResp() *SetConfigResp                     { return &SetConfigResp{} }
func newDeleteConfigResp() *DeleteConfigResp               { return &DeleteConfigResp{} }
func newListAnnouncementsResp() *ListAnnouncementsResp     { return &ListAnnouncementsResp{} }
func newCreateAnnouncementResp() *CreateAnnouncementResp   { return &CreateAnnouncementResp{} }
func newUpdateAnnouncementResp() *UpdateAnnouncementResp   { return &UpdateAnnouncementResp{} }
func newPublishAnnouncementResp() *PublishAnnouncementResp { return &PublishAnnouncementResp{} }
func newOfflineAnnouncementResp() *OfflineAnnouncementResp { return &OfflineAnnouncementResp{} }
func newDeleteAnnouncementResp() *DeleteAnnouncementResp   { return &DeleteAnnouncementResp{} }
func newActiveAnnouncementsResp() *ActiveAnnouncementsResp { return &ActiveAnnouncementsResp{} }
