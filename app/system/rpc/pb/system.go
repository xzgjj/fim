// Package pb defines the hand-written System RPC contract (spec5-2).
package pb

import (
	"encoding/json"

	grouppb "fim/app/group/rpc/pb"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/rpcx"
)

// System RPC method paths.
const (
	MethodAdminLogin          = "/fim.system.System/AdminLogin"
	MethodAdminChangePassword = "/fim.system.System/AdminChangePassword"
	MethodAdminListUsers      = "/fim.system.System/AdminListUsers"
	MethodAdminSetUserStatus  = "/fim.system.System/AdminSetUserStatus"
	MethodAdminListGroups     = "/fim.system.System/AdminListGroups"
	MethodAdminSetGroupStatus = "/fim.system.System/AdminSetGroupStatus"
	MethodStatsOverview       = "/fim.system.System/StatsOverview"
	MethodStatsDaily          = "/fim.system.System/StatsDaily"
	MethodListConfigs         = "/fim.system.System/ListConfigs"
	MethodGetConfigs          = "/fim.system.System/GetConfigs"
	MethodSetConfig           = "/fim.system.System/SetConfig"
	MethodDeleteConfig        = "/fim.system.System/DeleteConfig"
	MethodListAnnouncements   = "/fim.system.System/ListAnnouncements"
	MethodCreateAnnouncement  = "/fim.system.System/CreateAnnouncement"
	MethodUpdateAnnouncement  = "/fim.system.System/UpdateAnnouncement"
	MethodPublishAnnouncement = "/fim.system.System/PublishAnnouncement"
	MethodOfflineAnnouncement = "/fim.system.System/OfflineAnnouncement"
	MethodDeleteAnnouncement  = "/fim.system.System/DeleteAnnouncement"
	MethodActiveAnnouncements = "/fim.system.System/ActiveAnnouncements"
)

// AdminLoginReq authenticates an administrator by username/password.
type AdminLoginReq struct {
	Username  string `json:"username"`
	Password  string `json:"password"`
	IP        string `json:"ip"`
	UserAgent string `json:"userAgent"`
}

// AdminInfo is the public administrator projection.
type AdminInfo struct {
	AdminID            int64  `json:"adminId"`
	Username           string `json:"username"`
	Role               string `json:"role"`
	MustChangePassword bool   `json:"mustChangePassword,omitempty"`
}

// AdminChangePasswordReq rotates the current administrator's password.
type AdminChangePasswordReq struct {
	OldPassword string `json:"oldPassword"`
	NewPassword string `json:"newPassword"`
}

// AdminChangePasswordResp carries a refreshed token without the change flag.
type AdminChangePasswordResp struct {
	rpcx.Base
	Token     string     `json:"token"`
	ExpiresIn int64      `json:"expiresIn"`
	Admin     *AdminInfo `json:"admin,omitempty"`
}

// RespBase implements rpcx.Envelope.
func (r *AdminChangePasswordResp) RespBase() *rpcx.Base { return &r.Base }

// AdminLoginResp carries the admin JWT.
type AdminLoginResp struct {
	rpcx.Base
	Token     string     `json:"token"`
	ExpiresIn int64      `json:"expiresIn"`
	Admin     *AdminInfo `json:"admin,omitempty"`
}

// RespBase implements rpcx.Envelope.
func (r *AdminLoginResp) RespBase() *rpcx.Base { return &r.Base }

// AdminListUsersReq proxies the user AdminListUsers RPC.
type AdminListUsersReq struct {
	Keyword  string `json:"keyword"`
	Status   *int32 `json:"status,omitempty"`
	Page     int32  `json:"page"`
	PageSize int32  `json:"pageSize"`
}

// AdminListUsersResp carries user profiles.
type AdminListUsersResp struct {
	rpcx.Base
	Items   []*userpb.UserDTO `json:"items"`
	Total   int64             `json:"total"`
	HasMore bool              `json:"hasMore"`
}

// RespBase implements rpcx.Envelope.
func (r *AdminListUsersResp) RespBase() *rpcx.Base { return &r.Base }

// AdminSetUserStatusReq bans (status=1) or restores (status=0) a user.
type AdminSetUserStatusReq struct {
	UserID int64  `json:"userId"`
	Status int32  `json:"status"`
	Reason string `json:"reason"`
}

// AdminSetUserStatusResp carries the updated profile.
type AdminSetUserStatusResp struct {
	rpcx.Base
	User *userpb.UserDTO `json:"user,omitempty"`
}

// RespBase implements rpcx.Envelope.
func (r *AdminSetUserStatusResp) RespBase() *rpcx.Base { return &r.Base }

// AdminListGroupsReq proxies the group AdminListGroups RPC.
type AdminListGroupsReq struct {
	Keyword  string `json:"keyword"`
	Status   *int32 `json:"status,omitempty"`
	Page     int32  `json:"page"`
	PageSize int32  `json:"pageSize"`
}

// AdminListGroupsResp carries group profiles.
type AdminListGroupsResp struct {
	rpcx.Base
	Items   []*grouppb.GroupDTO `json:"items"`
	Total   int64               `json:"total"`
	HasMore bool                `json:"hasMore"`
}

// RespBase implements rpcx.Envelope.
func (r *AdminListGroupsResp) RespBase() *rpcx.Base { return &r.Base }

// AdminSetGroupStatusReq bans (status=2) or restores (status=0) a group.
type AdminSetGroupStatusReq struct {
	GroupID int64  `json:"groupId"`
	Status  int32  `json:"status"`
	Reason  string `json:"reason"`
}

// AdminSetGroupStatusResp carries the updated group.
type AdminSetGroupStatusResp struct {
	rpcx.Base
	Group *grouppb.GroupDTO `json:"group,omitempty"`
}

// RespBase implements rpcx.Envelope.
func (r *AdminSetGroupStatusResp) RespBase() *rpcx.Base { return &r.Base }

// StatsOverviewReq requests the dashboard summary.
type StatsOverviewReq struct {
	OnlineConnections int64 `json:"onlineConnections"`
}

// StatsOverviewResp carries the dashboard summary.
type StatsOverviewResp struct {
	rpcx.Base
	TotalUsers        int64 `json:"totalUsers"`
	TotalGroups       int64 `json:"totalGroups"`
	TodayNewUsers     int64 `json:"todayNewUsers"`
	TodayActiveUsers  int64 `json:"todayActiveUsers"`
	TodayMessages     int64 `json:"todayMessages"`
	TodayFiles        int64 `json:"todayFiles"`
	TodayRecalls      int64 `json:"todayRecalls"`
	OnlineConnections int64 `json:"onlineConnections"`
}

// RespBase implements rpcx.Envelope.
func (r *StatsOverviewResp) RespBase() *rpcx.Base { return &r.Base }

// StatsDailyReq requests a date range of daily statistics.
type StatsDailyReq struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// StatDailyItem is one day's counters.
type StatDailyItem struct {
	Date        string `json:"date"`
	NewUsers    int64  `json:"newUsers"`
	ActiveUsers int64  `json:"activeUsers"`
	Messages    int64  `json:"messages"`
	Groups      int64  `json:"groups"`
	Files       int64  `json:"files"`
	Recalls     int64  `json:"recalls"`
}

// StatsDailyResp carries daily rows.
type StatsDailyResp struct {
	rpcx.Base
	Items []*StatDailyItem `json:"items"`
}

// RespBase implements rpcx.Envelope.
func (r *StatsDailyResp) RespBase() *rpcx.Base { return &r.Base }

// ConfigItem is one sys_config row.
type ConfigItem struct {
	Key         string          `json:"key"`
	Value       json.RawMessage `json:"value"`
	Description string          `json:"description"`
	UpdatedBy   int64           `json:"updatedBy"`
	UpdatedAt   int64           `json:"updatedAt"`
}

// ListConfigsReq lists all system configs.
type ListConfigsReq struct{}

// ListConfigsResp carries config rows.
type ListConfigsResp struct {
	rpcx.Base
	Items []*ConfigItem `json:"items"`
}

// RespBase implements rpcx.Envelope.
func (r *ListConfigsResp) RespBase() *rpcx.Base { return &r.Base }

// GetConfigsReq selects config keys for service-side hot refresh.
type GetConfigsReq struct {
	Keys []string `json:"keys"`
}

// GetConfigsResp carries found config rows; missing keys are omitted.
type GetConfigsResp struct {
	rpcx.Base
	Items []*ConfigItem `json:"items"`
}

// RespBase implements rpcx.Envelope.
func (r *GetConfigsResp) RespBase() *rpcx.Base { return &r.Base }

// SetConfigReq creates or updates one config key.
type SetConfigReq struct {
	Key         string          `json:"key"`
	Value       json.RawMessage `json:"value"`
	Description string          `json:"description"`
}

// SetConfigResp carries the stored config.
type SetConfigResp struct {
	rpcx.Base
	Item *ConfigItem `json:"item,omitempty"`
}

// RespBase implements rpcx.Envelope.
func (r *SetConfigResp) RespBase() *rpcx.Base { return &r.Base }

// DeleteConfigReq removes one config key.
type DeleteConfigReq struct {
	Key string `json:"key"`
}

// DeleteConfigResp is empty on success.
type DeleteConfigResp struct {
	rpcx.Base
}

// RespBase implements rpcx.Envelope.
func (r *DeleteConfigResp) RespBase() *rpcx.Base { return &r.Base }

// AnnouncementItem is one sys_announcement row.
type AnnouncementItem struct {
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	Content     string `json:"content"`
	Status      int32  `json:"status"`
	PublisherID int64  `json:"publisherId"`
	PublishedAt int64  `json:"publishedAt"`
	CreatedAt   int64  `json:"createdAt"`
	UpdatedAt   int64  `json:"updatedAt"`
}

// ListAnnouncementsReq pages announcements.
type ListAnnouncementsReq struct {
	Page     int32 `json:"page"`
	PageSize int32 `json:"pageSize"`
}

// ListAnnouncementsResp carries one page of announcements.
type ListAnnouncementsResp struct {
	rpcx.Base
	Items   []*AnnouncementItem `json:"items"`
	Total   int64               `json:"total"`
	HasMore bool                `json:"hasMore"`
}

// RespBase implements rpcx.Envelope.
func (r *ListAnnouncementsResp) RespBase() *rpcx.Base { return &r.Base }

// CreateAnnouncementReq creates a draft announcement.
type CreateAnnouncementReq struct {
	Title   string `json:"title"`
	Content string `json:"content"`
}

// CreateAnnouncementResp carries the created row.
type CreateAnnouncementResp struct {
	rpcx.Base
	Item *AnnouncementItem `json:"item,omitempty"`
}

// RespBase implements rpcx.Envelope.
func (r *CreateAnnouncementResp) RespBase() *rpcx.Base { return &r.Base }

// UpdateAnnouncementReq edits title/content.
type UpdateAnnouncementReq struct {
	ID      int64  `json:"id"`
	Title   string `json:"title"`
	Content string `json:"content"`
}

// UpdateAnnouncementResp is empty on success.
type UpdateAnnouncementResp struct {
	rpcx.Base
}

// RespBase implements rpcx.Envelope.
func (r *UpdateAnnouncementResp) RespBase() *rpcx.Base { return &r.Base }

// AnnouncementActionReq identifies one announcement for publish/offline/delete.
type AnnouncementActionReq struct {
	ID int64 `json:"id"`
}

// PublishAnnouncementResp is empty on success.
type PublishAnnouncementResp struct {
	rpcx.Base
}

// RespBase implements rpcx.Envelope.
func (r *PublishAnnouncementResp) RespBase() *rpcx.Base { return &r.Base }

// OfflineAnnouncementResp is empty on success.
type OfflineAnnouncementResp struct {
	rpcx.Base
}

// RespBase implements rpcx.Envelope.
func (r *OfflineAnnouncementResp) RespBase() *rpcx.Base { return &r.Base }

// DeleteAnnouncementResp is empty on success.
type DeleteAnnouncementResp struct {
	rpcx.Base
}

// RespBase implements rpcx.Envelope.
func (r *DeleteAnnouncementResp) RespBase() *rpcx.Base { return &r.Base }

// ActiveAnnouncementsReq lists published announcements for end users.
type ActiveAnnouncementsReq struct{}

// ActiveAnnouncementsResp carries active announcements.
type ActiveAnnouncementsResp struct {
	rpcx.Base
	Items []*AnnouncementItem `json:"items"`
}

// RespBase implements rpcx.Envelope.
func (r *ActiveAnnouncementsResp) RespBase() *rpcx.Base { return &r.Base }
