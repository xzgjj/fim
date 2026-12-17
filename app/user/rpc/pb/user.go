// Package pb defines the minimal User RPC contract (see user.proto).
package pb

import "fim/pkg/rpcx"

// User RPC method paths used by clients.
const (
	MethodCreateUser    = "/fim.user.User/CreateUser"
	MethodGetUser       = "/fim.user.User/GetUser"
	MethodUpdateUser    = "/fim.user.User/UpdateUser"
	MethodListFriendIDs = "/fim.user.User/ListFriendIDs"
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

// UserDTO is the public user profile projection.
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

// ListFriendIDsReq asks for accepted friend ids of a user (spec2-2 presence).
type ListFriendIDsReq struct {
	UserID int64 `json:"userId"`
}

// ListFriendIDsResp carries friend user ids; M2 returns an empty list until
// friend tables arrive in spec3-1.
type ListFriendIDsResp struct {
	rpcx.Base
	UserIDs []int64 `json:"userIds"`
}

// RespBase implements rpcx.Envelope.
func (r *ListFriendIDsResp) RespBase() *rpcx.Base { return &r.Base }
