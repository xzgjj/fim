package pb

import "fim/pkg/rpcx"

// User RPC method paths used by clients.
const (
	MethodCreateUser          = "/fim.user.User/CreateUser"
	MethodGetUser             = "/fim.user.User/GetUser"
	MethodGetUsers            = "/fim.user.User/GetUsers"
	MethodUpdateUser          = "/fim.user.User/UpdateUser"
	MethodSearchUsers         = "/fim.user.User/SearchUsers"
	MethodListFriendIDs       = "/fim.user.User/ListFriendIDs"
	MethodApplyFriend         = "/fim.user.User/ApplyFriend"
	MethodHandleFriendRequest = "/fim.user.User/HandleFriendRequest"
	MethodListFriendRequests  = "/fim.user.User/ListFriendRequests"
	MethodCancelFriendRequest = "/fim.user.User/CancelFriendRequest"
	MethodDeleteFriend        = "/fim.user.User/DeleteFriend"
	MethodListFriends         = "/fim.user.User/ListFriends"
	MethodBlockUser           = "/fim.user.User/BlockUser"
	MethodUnblockUser         = "/fim.user.User/UnblockUser"
	MethodIsBlocked           = "/fim.user.User/IsBlocked"
	MethodIsBlockedBatch      = "/fim.user.User/IsBlockedBatch"
	MethodIsFriend            = "/fim.user.User/IsFriend"
	MethodAdminSetUserStatus  = "/fim.user.User/AdminSetUserStatus"
	MethodAdminListUsers      = "/fim.user.User/AdminListUsers"
)

// CreateUserReq creates the user profile for a freshly registered account.
type CreateUserReq struct {
	UserID   int64  `json:"userId"`
	Account  string `json:"account"`
	Nickname string `json:"nickname"`
}

// CreateUserResp is empty on success.
type CreateUserResp struct {
	rpcx.Base
}

// RespBase implements rpcx.Envelope.
func (r *CreateUserResp) RespBase() *rpcx.Base { return &r.Base }

// UserDTO is the full user profile projection (self/admin view).
type UserDTO struct {
	UserID       int64  `json:"userId"`
	Account      string `json:"account"`
	Nickname     string `json:"nickname"`
	AvatarFileID int64  `json:"avatarFileId"`
	Signature    string `json:"signature"`
	Gender       int32  `json:"gender"`
	Status       int32  `json:"status"`
	CreatedAt    int64  `json:"createdAt"`
}

// PublicUserDTO is the desensitized profile returned by search and public lookup.
type PublicUserDTO struct {
	UserID       int64  `json:"userId"`
	Account      string `json:"account"`
	Nickname     string `json:"nickname"`
	AvatarFileID int64  `json:"avatarFileId"`
	Signature    string `json:"signature"`
}

// GetUserReq fetches one profile by user id.
type GetUserReq struct {
	UserID int64 `json:"userId"`
}

// GetUserResp carries the profile.
type GetUserResp struct {
	rpcx.Base
	User *UserDTO `json:"user,omitempty"`
}

// RespBase implements rpcx.Envelope.
func (r *GetUserResp) RespBase() *rpcx.Base { return &r.Base }

// GetUsersReq batch-loads profiles (missing ids are omitted).
type GetUsersReq struct {
	UserIDs []int64 `json:"userIds"`
}

// GetUsersResp carries profiles.
type GetUsersResp struct {
	rpcx.Base
	Users []*UserDTO `json:"users"`
}

// RespBase implements rpcx.Envelope.
func (r *GetUsersResp) RespBase() *rpcx.Base { return &r.Base }

// UpdateUserReq applies optional profile field updates for one user.
type UpdateUserReq struct {
	UserID       int64   `json:"userId"`
	Nickname     *string `json:"nickname,omitempty"`
	Signature    *string `json:"signature,omitempty"`
	AvatarFileID *int64  `json:"avatarFileId,omitempty"`
	Gender       *int32  `json:"gender,omitempty"`
}

// UpdateUserResp carries the updated profile.
type UpdateUserResp struct {
	rpcx.Base
	User *UserDTO `json:"user,omitempty"`
}

// RespBase implements rpcx.Envelope.
func (r *UpdateUserResp) RespBase() *rpcx.Base { return &r.Base }

// SearchUsersReq searches users visible to ViewerID.
type SearchUsersReq struct {
	ViewerID int64  `json:"viewerId"`
	Keyword  string `json:"keyword"`
	Limit    int32  `json:"limit"`
}

// SearchUsersResp carries desensitized profiles.
type SearchUsersResp struct {
	rpcx.Base
	Users []*PublicUserDTO `json:"users"`
}

// RespBase implements rpcx.Envelope.
func (r *SearchUsersResp) RespBase() *rpcx.Base { return &r.Base }

// ListFriendIDsReq asks for accepted friend ids of a user (presence fan-out).
type ListFriendIDsReq struct {
	UserID int64 `json:"userId"`
}

// ListFriendIDsResp carries friend user ids.
type ListFriendIDsResp struct {
	rpcx.Base
	UserIDs []int64 `json:"userIds"`
}

// RespBase implements rpcx.Envelope.
func (r *ListFriendIDsResp) RespBase() *rpcx.Base { return &r.Base }

// ApplyFriendReq sends a friend request.
type ApplyFriendReq struct {
	FromUserID int64  `json:"fromUserId"`
	ToUserID   int64  `json:"toUserId"`
	Message    string `json:"message"`
}

// ApplyFriendResp carries the (possibly pre-existing) request id.
type ApplyFriendResp struct {
	rpcx.Base
	RequestID int64 `json:"requestId"`
}

// RespBase implements rpcx.Envelope.
func (r *ApplyFriendResp) RespBase() *rpcx.Base { return &r.Base }

// HandleFriendRequestReq accepts or rejects a received request.
type HandleFriendRequestReq struct {
	UserID    int64  `json:"userId"`
	RequestID int64  `json:"requestId"`
	Action    string `json:"action"`
}

// HandleFriendRequestResp carries the new request status.
type HandleFriendRequestResp struct {
	rpcx.Base
	RequestID int64 `json:"requestId"`
	Status    int32 `json:"status"`
}

// RespBase implements rpcx.Envelope.
func (r *HandleFriendRequestResp) RespBase() *rpcx.Base { return &r.Base }

// ListFriendRequestsReq lists sent or received requests.
type ListFriendRequestsReq struct {
	UserID   int64  `json:"userId"`
	Type     string `json:"type"`
	Status   *int32 `json:"status,omitempty"`
	Page     int32  `json:"page"`
	PageSize int32  `json:"pageSize"`
}

// FriendRequestDTO is one request with brief profile fields.
type FriendRequestDTO struct {
	RequestID    int64  `json:"requestId"`
	FromUserID   int64  `json:"fromUserId"`
	ToUserID     int64  `json:"toUserId"`
	Message      string `json:"message"`
	Status       int32  `json:"status"`
	CreatedAt    int64  `json:"createdAt"`
	HandledAt    int64  `json:"handledAt"`
	FromNickname string `json:"fromNickname"`
	FromAccount  string `json:"fromAccount"`
	ToNickname   string `json:"toNickname"`
	ToAccount    string `json:"toAccount"`
}

// ListFriendRequestsResp carries a page of requests.
type ListFriendRequestsResp struct {
	rpcx.Base
	Items   []*FriendRequestDTO `json:"items"`
	HasMore bool                `json:"hasMore"`
}

// RespBase implements rpcx.Envelope.
func (r *ListFriendRequestsResp) RespBase() *rpcx.Base { return &r.Base }

// CancelFriendRequestReq withdraws a pending sent request.
type CancelFriendRequestReq struct {
	UserID    int64 `json:"userId"`
	RequestID int64 `json:"requestId"`
}

// CancelFriendRequestResp is empty on success.
type CancelFriendRequestResp struct {
	rpcx.Base
}

// RespBase implements rpcx.Envelope.
func (r *CancelFriendRequestResp) RespBase() *rpcx.Base { return &r.Base }

// DeleteFriendReq removes a friendship in both directions.
type DeleteFriendReq struct {
	UserID   int64 `json:"userId"`
	FriendID int64 `json:"friendId"`
}

// DeleteFriendResp is empty on success.
type DeleteFriendResp struct {
	rpcx.Base
}

// RespBase implements rpcx.Envelope.
func (r *DeleteFriendResp) RespBase() *rpcx.Base { return &r.Base }

// ListFriendsReq pages the caller's friends.
type ListFriendsReq struct {
	UserID   int64 `json:"userId"`
	Page     int32 `json:"page"`
	PageSize int32 `json:"pageSize"`
}

// FriendDTO is one friend entry with alias.
type FriendDTO struct {
	UserID       int64  `json:"userId"`
	Account      string `json:"account"`
	Nickname     string `json:"nickname"`
	AvatarFileID int64  `json:"avatarFileId"`
	Signature    string `json:"signature"`
	Alias        string `json:"alias"`
	BlockedByMe  bool   `json:"blockedByMe"`
}

// ListFriendsResp carries a page of friends.
type ListFriendsResp struct {
	rpcx.Base
	Items   []*FriendDTO `json:"items"`
	HasMore bool         `json:"hasMore"`
}

// RespBase implements rpcx.Envelope.
func (r *ListFriendsResp) RespBase() *rpcx.Base { return &r.Base }

// BlockUserReq adds a blocklist entry.
type BlockUserReq struct {
	UserID   int64 `json:"userId"`
	TargetID int64 `json:"targetId"`
}

// BlockUserResp is empty on success.
type BlockUserResp struct {
	rpcx.Base
}

// RespBase implements rpcx.Envelope.
func (r *BlockUserResp) RespBase() *rpcx.Base { return &r.Base }

// UnblockUserReq removes a blocklist entry.
type UnblockUserReq struct {
	UserID   int64 `json:"userId"`
	TargetID int64 `json:"targetId"`
}

// UnblockUserResp is empty on success.
type UnblockUserResp struct {
	rpcx.Base
}

// RespBase implements rpcx.Envelope.
func (r *UnblockUserResp) RespBase() *rpcx.Base { return &r.Base }

// IsFriendReq checks whether one user is an accepted friend of another.
type IsFriendReq struct {
	UserID   int64 `json:"userId"`
	FriendID int64 `json:"friendId"`
}

// IsFriendResp reports the friend relation.
type IsFriendResp struct {
	rpcx.Base
	IsFriend bool `json:"isFriend"`
}

// RespBase implements rpcx.Envelope.
func (r *IsFriendResp) RespBase() *rpcx.Base { return &r.Base }

// IsBlockedReq checks whether a block exists in either direction.
type IsBlockedReq struct {
	UserID  int64 `json:"userId"`
	OtherID int64 `json:"otherId"`
}

// IsBlockedResp reports the block relation.
type IsBlockedResp struct {
	rpcx.Base
	Blocked bool `json:"blocked"`
}

// RespBase implements rpcx.Envelope.
func (r *IsBlockedResp) RespBase() *rpcx.Base { return &r.Base }

// IsBlockedBatchReq checks block relations against many targets in one call.
type IsBlockedBatchReq struct {
	UserID   int64   `json:"userId"`
	OtherIDs []int64 `json:"otherIds"`
}

// IsBlockedBatchResp lists targets with a block in either direction.
type IsBlockedBatchResp struct {
	rpcx.Base
	BlockedIDs []int64 `json:"blockedIds"`
}

// RespBase implements rpcx.Envelope.
func (r *IsBlockedBatchResp) RespBase() *rpcx.Base { return &r.Base }

// AdminSetUserStatusReq updates user.status (admin ban/unban).
type AdminSetUserStatusReq struct {
	UserID int64 `json:"userId"`
	Status int32 `json:"status"`
}

// AdminSetUserStatusResp carries the updated profile.
type AdminSetUserStatusResp struct {
	rpcx.Base
	User *UserDTO `json:"user,omitempty"`
}

// RespBase implements rpcx.Envelope.
func (r *AdminSetUserStatusResp) RespBase() *rpcx.Base { return &r.Base }

// AdminListUsersReq lists profiles with filters.
type AdminListUsersReq struct {
	Keyword  string `json:"keyword"`
	Status   *int32 `json:"status,omitempty"`
	Page     int32  `json:"page"`
	PageSize int32  `json:"pageSize"`
}

// AdminListUsersResp carries a page of profiles.
type AdminListUsersResp struct {
	rpcx.Base
	Items   []*UserDTO `json:"items"`
	Total   int64      `json:"total"`
	HasMore bool       `json:"hasMore"`
}

// RespBase implements rpcx.Envelope.
func (r *AdminListUsersResp) RespBase() *rpcx.Base { return &r.Base }
