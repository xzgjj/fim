// Package pb defines the hand-written Group RPC contract (spec3-2).
package pb

import "fim/pkg/rpcx"

// Group RPC method paths.
const (
	MethodCreateGroup         = "/fim.group.Group/CreateGroup"
	MethodGetGroup            = "/fim.group.Group/GetGroup"
	MethodGetGroups           = "/fim.group.Group/GetGroups"
	MethodUpdateGroup         = "/fim.group.Group/UpdateGroup"
	MethodSearchGroups        = "/fim.group.Group/SearchGroups"
	MethodListMyGroups        = "/fim.group.Group/ListMyGroups"
	MethodListMembers         = "/fim.group.Group/ListMembers"
	MethodInviteMembers       = "/fim.group.Group/InviteMembers"
	MethodApplyJoin           = "/fim.group.Group/ApplyJoin"
	MethodHandleJoinRequest   = "/fim.group.Group/HandleJoinRequest"
	MethodListJoinRequests    = "/fim.group.Group/ListJoinRequests"
	MethodKickMember          = "/fim.group.Group/KickMember"
	MethodLeaveGroup          = "/fim.group.Group/LeaveGroup"
	MethodSetMemberRole       = "/fim.group.Group/SetMemberRole"
	MethodMuteMember          = "/fim.group.Group/MuteMember"
	MethodSetMuteAll          = "/fim.group.Group/SetMuteAll"
	MethodPublishNotice       = "/fim.group.Group/PublishNotice"
	MethodUpdateNotice        = "/fim.group.Group/UpdateNotice"
	MethodDeleteNotice        = "/fim.group.Group/DeleteNotice"
	MethodListNotices         = "/fim.group.Group/ListNotices"
	MethodDisbandGroup        = "/fim.group.Group/DisbandGroup"
	MethodCheckSendPermission = "/fim.group.Group/CheckSendPermission"
	MethodListMemberIDs       = "/fim.group.Group/ListMemberIDs"
	MethodAdminSetGroupStatus = "/fim.group.Group/AdminSetGroupStatus"
	MethodAdminListGroups     = "/fim.group.Group/AdminListGroups"
)

// GroupDTO is the group profile plus viewer-specific fields.
type GroupDTO struct {
	GroupID        int64  `json:"groupId"`
	GroupNo        string `json:"groupNo"`
	ConversationID int64  `json:"conversationId"`
	Name           string `json:"name"`
	AvatarFileID   int64  `json:"avatarFileId"`
	OwnerID        int64  `json:"ownerId"`
	MemberCount    int32  `json:"memberCount"`
	MaxMember      int32  `json:"maxMember"`
	MyRole         int32  `json:"myRole"`
	MuteUntil      int64  `json:"muteUntil"`
	MuteAll        bool   `json:"muteAll"`
	Status         int32  `json:"status"`
	BanReason      string `json:"banReason,omitempty"`
	CreatedAt      int64  `json:"createdAt"`
}

// GroupMemberDTO is one member entry enriched with user profile.
type GroupMemberDTO struct {
	GroupID         int64  `json:"groupId"`
	UserID          int64  `json:"userId"`
	Account         string `json:"account"`
	Nickname        string `json:"nickname"`
	AvatarFileID    int64  `json:"avatarFileId"`
	Role            int32  `json:"role"`
	Status          int32  `json:"status"`
	MuteUntil       int64  `json:"muteUntil"`
	NicknameInGroup string `json:"nicknameInGroup"`
	JoinedAt        int64  `json:"joinedAt"`
}

// GroupNoticeDTO is one notice entry.
type GroupNoticeDTO struct {
	NoticeID    int64  `json:"noticeId"`
	GroupID     int64  `json:"groupId"`
	PublisherID int64  `json:"publisherId"`
	Content     string `json:"content"`
	CreatedAt   int64  `json:"createdAt"`
}

// JoinRequestDTO is one group join request with applicant profile.
type JoinRequestDTO struct {
	RequestID int64  `json:"requestId"`
	GroupID   int64  `json:"groupId"`
	GroupName string `json:"groupName"`
	UserID    int64  `json:"userId"`
	Nickname  string `json:"nickname"`
	Account   string `json:"account"`
	InviterID int64  `json:"inviterId"`
	Message   string `json:"message"`
	Status    int32  `json:"status"`
	CreatedAt int64  `json:"createdAt"`
	HandledAt int64  `json:"handledAt"`
}

// CreateGroupReq creates a group; MemberIDs excludes the owner.
type CreateGroupReq struct {
	OwnerID   int64   `json:"ownerId"`
	Name      string  `json:"name"`
	Avatar    int64   `json:"avatarFileId"`
	MemberIDs []int64 `json:"memberIds"`
}

// CreateGroupResp carries the created group.
type CreateGroupResp struct {
	rpcx.Base
	Group *GroupDTO `json:"group,omitempty"`
}

// RespBase implements rpcx.Envelope.
func (r *CreateGroupResp) RespBase() *rpcx.Base { return &r.Base }

// GetGroupReq reads group detail for a viewer.
type GetGroupReq struct {
	ViewerID int64 `json:"viewerId"`
	GroupID  int64 `json:"groupId"`
}

// GetGroupResp carries group detail.
type GetGroupResp struct {
	rpcx.Base
	Group *GroupDTO `json:"group,omitempty"`
}

// RespBase implements rpcx.Envelope.
func (r *GetGroupResp) RespBase() *rpcx.Base { return &r.Base }

// GetGroupsReq batch-loads groups.
type GetGroupsReq struct {
	GroupIDs []int64 `json:"groupIds"`
}

// GetGroupsResp carries group profiles.
type GetGroupsResp struct {
	rpcx.Base
	Groups []*GroupDTO `json:"groups"`
}

// RespBase implements rpcx.Envelope.
func (r *GetGroupsResp) RespBase() *rpcx.Base { return &r.Base }

// UpdateGroupReq updates name/avatar (owner or admin).
type UpdateGroupReq struct {
	OperatorID int64   `json:"operatorId"`
	GroupID    int64   `json:"groupId"`
	Name       *string `json:"name,omitempty"`
	Avatar     *int64  `json:"avatarFileId,omitempty"`
}

// UpdateGroupResp carries the updated group.
type UpdateGroupResp struct {
	rpcx.Base
	Group *GroupDTO `json:"group,omitempty"`
}

// RespBase implements rpcx.Envelope.
func (r *UpdateGroupResp) RespBase() *rpcx.Base { return &r.Base }

// SearchGroupsReq searches active groups.
type SearchGroupsReq struct {
	ViewerID int64  `json:"viewerId"`
	Keyword  string `json:"keyword"`
	Limit    int32  `json:"limit"`
}

// SearchGroupsResp carries matched groups.
type SearchGroupsResp struct {
	rpcx.Base
	Items []*GroupDTO `json:"items"`
}

// RespBase implements rpcx.Envelope.
func (r *SearchGroupsResp) RespBase() *rpcx.Base { return &r.Base }

// ListMyGroupsReq lists created or joined groups.
type ListMyGroupsReq struct {
	UserID   int64  `json:"userId"`
	Type     string `json:"type"`
	Page     int32  `json:"page"`
	PageSize int32  `json:"pageSize"`
}

// ListMyGroupsResp carries a page of groups.
type ListMyGroupsResp struct {
	rpcx.Base
	Items   []*GroupDTO `json:"items"`
	HasMore bool        `json:"hasMore"`
}

// RespBase implements rpcx.Envelope.
func (r *ListMyGroupsResp) RespBase() *rpcx.Base { return &r.Base }

// ListMembersReq pages active group members.
type ListMembersReq struct {
	ViewerID int64  `json:"viewerId"`
	GroupID  int64  `json:"groupId"`
	Keyword  string `json:"keyword"`
	Page     int32  `json:"page"`
	PageSize int32  `json:"pageSize"`
}

// ListMembersResp carries a page of members.
type ListMembersResp struct {
	rpcx.Base
	Items   []*GroupMemberDTO `json:"items"`
	HasMore bool              `json:"hasMore"`
}

// RespBase implements rpcx.Envelope.
func (r *ListMembersResp) RespBase() *rpcx.Base { return &r.Base }

// InviteMembersReq invites users into a group.
type InviteMembersReq struct {
	OperatorID int64   `json:"operatorId"`
	GroupID    int64   `json:"groupId"`
	UserIDs    []int64 `json:"userIds"`
}

// InviteMembersResp reports how many new members were added.
type InviteMembersResp struct {
	rpcx.Base
	Added int32 `json:"added"`
}

// RespBase implements rpcx.Envelope.
func (r *InviteMembersResp) RespBase() *rpcx.Base { return &r.Base }

// ApplyJoinReq applies to join a group.
type ApplyJoinReq struct {
	UserID  int64  `json:"userId"`
	GroupID int64  `json:"groupId"`
	Message string `json:"message"`
}

// ApplyJoinResp carries the (possibly existing) request id.
type ApplyJoinResp struct {
	rpcx.Base
	RequestID int64 `json:"requestId"`
}

// RespBase implements rpcx.Envelope.
func (r *ApplyJoinResp) RespBase() *rpcx.Base { return &r.Base }

// HandleJoinRequestReq accepts or rejects a join request.
type HandleJoinRequestReq struct {
	OperatorID int64  `json:"operatorId"`
	RequestID  int64  `json:"requestId"`
	Action     string `json:"action"`
}

// HandleJoinRequestResp carries the new request status.
type HandleJoinRequestResp struct {
	rpcx.Base
	RequestID int64 `json:"requestId"`
	Status    int32 `json:"status"`
}

// RespBase implements rpcx.Envelope.
func (r *HandleJoinRequestResp) RespBase() *rpcx.Base { return &r.Base }

// ListJoinRequestsReq lists received or sent join requests.
type ListJoinRequestsReq struct {
	UserID   int64  `json:"userId"`
	Type     string `json:"type"`
	Status   *int32 `json:"status,omitempty"`
	Page     int32  `json:"page"`
	PageSize int32  `json:"pageSize"`
}

// ListJoinRequestsResp carries a page of join requests.
type ListJoinRequestsResp struct {
	rpcx.Base
	Items   []*JoinRequestDTO `json:"items"`
	HasMore bool              `json:"hasMore"`
}

// RespBase implements rpcx.Envelope.
func (r *ListJoinRequestsResp) RespBase() *rpcx.Base { return &r.Base }

// KickMemberReq removes a member.
type KickMemberReq struct {
	OperatorID int64 `json:"operatorId"`
	GroupID    int64 `json:"groupId"`
	TargetID   int64 `json:"targetId"`
}

// KickMemberResp is empty on success.
type KickMemberResp struct {
	rpcx.Base
}

// RespBase implements rpcx.Envelope.
func (r *KickMemberResp) RespBase() *rpcx.Base { return &r.Base }

// LeaveGroupReq leaves a group.
type LeaveGroupReq struct {
	UserID  int64 `json:"userId"`
	GroupID int64 `json:"groupId"`
}

// LeaveGroupResp is empty on success.
type LeaveGroupResp struct {
	rpcx.Base
}

// RespBase implements rpcx.Envelope.
func (r *LeaveGroupResp) RespBase() *rpcx.Base { return &r.Base }

// SetMemberRoleReq promotes/demotes admins (owner only).
type SetMemberRoleReq struct {
	OperatorID int64 `json:"operatorId"`
	GroupID    int64 `json:"groupId"`
	TargetID   int64 `json:"targetId"`
	Role       int32 `json:"role"`
}

// SetMemberRoleResp is empty on success.
type SetMemberRoleResp struct {
	rpcx.Base
}

// RespBase implements rpcx.Envelope.
func (r *SetMemberRoleResp) RespBase() *rpcx.Base { return &r.Base }

// MuteMemberReq mutes/unmutes one member.
type MuteMemberReq struct {
	OperatorID int64 `json:"operatorId"`
	GroupID    int64 `json:"groupId"`
	TargetID   int64 `json:"targetId"`
	Muted      bool  `json:"muted"`
	Minutes    int32 `json:"minutes"`
}

// MuteMemberResp is empty on success.
type MuteMemberResp struct {
	rpcx.Base
}

// RespBase implements rpcx.Envelope.
func (r *MuteMemberResp) RespBase() *rpcx.Base { return &r.Base }

// SetMuteAllReq toggles all-member mute.
type SetMuteAllReq struct {
	OperatorID int64 `json:"operatorId"`
	GroupID    int64 `json:"groupId"`
	Enabled    bool  `json:"enabled"`
}

// SetMuteAllResp is empty on success.
type SetMuteAllResp struct {
	rpcx.Base
}

// RespBase implements rpcx.Envelope.
func (r *SetMuteAllResp) RespBase() *rpcx.Base { return &r.Base }

// PublishNoticeReq publishes a group notice.
type PublishNoticeReq struct {
	OperatorID int64  `json:"operatorId"`
	GroupID    int64  `json:"groupId"`
	Content    string `json:"content"`
}

// PublishNoticeResp carries the created notice.
type PublishNoticeResp struct {
	rpcx.Base
	Notice *GroupNoticeDTO `json:"notice,omitempty"`
}

// RespBase implements rpcx.Envelope.
func (r *PublishNoticeResp) RespBase() *rpcx.Base { return &r.Base }

// UpdateNoticeReq replaces the content of an existing group notice.
type UpdateNoticeReq struct {
	OperatorID int64  `json:"operatorId"`
	GroupID    int64  `json:"groupId"`
	NoticeID   int64  `json:"noticeId"`
	Content    string `json:"content"`
}

// UpdateNoticeResp carries the updated notice.
type UpdateNoticeResp struct {
	rpcx.Base
	Notice *GroupNoticeDTO `json:"notice,omitempty"`
}

// RespBase implements rpcx.Envelope.
func (r *UpdateNoticeResp) RespBase() *rpcx.Base { return &r.Base }

// DeleteNoticeReq removes one group notice.
type DeleteNoticeReq struct {
	OperatorID int64 `json:"operatorId"`
	GroupID    int64 `json:"groupId"`
	NoticeID   int64 `json:"noticeId"`
}

// DeleteNoticeResp is empty on success.
type DeleteNoticeResp struct {
	rpcx.Base
}

// RespBase implements rpcx.Envelope.
func (r *DeleteNoticeResp) RespBase() *rpcx.Base { return &r.Base }

// ListNoticesReq pages notices.
type ListNoticesReq struct {
	ViewerID int64 `json:"viewerId"`
	GroupID  int64 `json:"groupId"`
	Page     int32 `json:"page"`
	PageSize int32 `json:"pageSize"`
}

// ListNoticesResp carries a page of notices.
type ListNoticesResp struct {
	rpcx.Base
	Items   []*GroupNoticeDTO `json:"items"`
	HasMore bool              `json:"hasMore"`
}

// RespBase implements rpcx.Envelope.
func (r *ListNoticesResp) RespBase() *rpcx.Base { return &r.Base }

// DisbandGroupReq disbands a group (owner only).
type DisbandGroupReq struct {
	OperatorID int64 `json:"operatorId"`
	GroupID    int64 `json:"groupId"`
}

// DisbandGroupResp is empty on success.
type DisbandGroupResp struct {
	rpcx.Base
}

// RespBase implements rpcx.Envelope.
func (r *DisbandGroupResp) RespBase() *rpcx.Base { return &r.Base }

// CheckSendPermissionReq is the synchronous send gate for group chats.
type CheckSendPermissionReq struct {
	GroupID int64 `json:"groupId"`
	UserID  int64 `json:"userId"`
	NowMs   int64 `json:"nowMs"`
}

// CheckSendPermissionResp reports the sender's role and mute state.
type CheckSendPermissionResp struct {
	rpcx.Base
	Allowed   bool  `json:"allowed"`
	Role      int32 `json:"role"`
	MuteUntil int64 `json:"muteUntil"`
}

// RespBase implements rpcx.Envelope.
func (r *CheckSendPermissionResp) RespBase() *rpcx.Base { return &r.Base }

// ListMemberIDsReq lists active member ids for a group.
type ListMemberIDsReq struct {
	GroupID int64 `json:"groupId"`
}

// ListMemberIDsResp carries active member ids.
type ListMemberIDsResp struct {
	rpcx.Base
	UserIDs []int64 `json:"userIds"`
}

// RespBase implements rpcx.Envelope.
func (r *ListMemberIDsResp) RespBase() *rpcx.Base { return &r.Base }

// AdminSetGroupStatusReq bans/unbans a group (spec5-2).
type AdminSetGroupStatusReq struct {
	GroupID int64  `json:"groupId"`
	Status  int32  `json:"status"`
	Reason  string `json:"reason"`
}

// AdminSetGroupStatusResp carries the updated group.
type AdminSetGroupStatusResp struct {
	rpcx.Base
	Group *GroupDTO `json:"group,omitempty"`
}

// RespBase implements rpcx.Envelope.
func (r *AdminSetGroupStatusResp) RespBase() *rpcx.Base { return &r.Base }

// AdminListGroupsReq lists groups for admin filters.
type AdminListGroupsReq struct {
	Keyword  string `json:"keyword"`
	Status   *int32 `json:"status,omitempty"`
	Page     int32  `json:"page"`
	PageSize int32  `json:"pageSize"`
}

// AdminListGroupsResp carries a page of groups.
type AdminListGroupsResp struct {
	rpcx.Base
	Items   []*GroupDTO `json:"items"`
	Total   int64       `json:"total"`
	HasMore bool        `json:"hasMore"`
}

// RespBase implements rpcx.Envelope.
func (r *AdminListGroupsResp) RespBase() *rpcx.Base { return &r.Base }
