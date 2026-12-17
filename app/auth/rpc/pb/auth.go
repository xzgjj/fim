// Package pb defines the Auth RPC request/response contract. See auth.proto.
package pb

import "fim/pkg/rpcx"

// Auth RPC method paths used by clients.
const (
	MethodRegister       = "/fim.auth.Auth/Register"
	MethodLogin          = "/fim.auth.Auth/Login"
	MethodRefresh        = "/fim.auth.Auth/Refresh"
	MethodLogout         = "/fim.auth.Auth/Logout"
	MethodListSessions   = "/fim.auth.Auth/ListSessions"
	MethodKickSession    = "/fim.auth.Auth/KickSession"
	MethodCreateWsTicket = "/fim.auth.Auth/CreateWsTicket"
	MethodCheckToken     = "/fim.auth.Auth/CheckToken"
	MethodBanAccount     = "/fim.auth.Auth/BanAccount"
)

// RegisterReq is the registration input.
type RegisterReq struct {
	Account  string `json:"account"`
	Password string `json:"password"`
	Nickname string `json:"nickname"`
}

// RegisterResp carries the new user id.
type RegisterResp struct {
	rpcx.Base
	UserID int64 `json:"userId"`
}

// RespBase implements rpcx.Envelope.
func (r *RegisterResp) RespBase() *rpcx.Base { return &r.Base }

// LoginReq is the login input with client device metadata.
type LoginReq struct {
	Account    string `json:"account"`
	Password   string `json:"password"`
	DeviceID   string `json:"deviceId"`
	DeviceName string `json:"deviceName"`
	IP         string `json:"ip"`
	UserAgent  string `json:"userAgent"`
}

// UserInfo is the profile snapshot returned after login.
type UserInfo struct {
	UserID       int64  `json:"userId"`
	Account      string `json:"account"`
	Nickname     string `json:"nickname"`
	AvatarFileID int64  `json:"avatarFileId"`
	Signature    string `json:"signature"`
	Gender       int32  `json:"gender"`
}

// LoginResp carries the token pair and profile.
type LoginResp struct {
	rpcx.Base
	AccessToken  string    `json:"accessToken"`
	RefreshToken string    `json:"refreshToken"`
	ExpiresIn    int64     `json:"expiresIn"`
	User         *UserInfo `json:"user,omitempty"`
}

// RespBase implements rpcx.Envelope.
func (r *LoginResp) RespBase() *rpcx.Base { return &r.Base }

// RefreshReq exchanges a refresh token for a new pair.
type RefreshReq struct {
	RefreshToken string `json:"refreshToken"`
	DeviceID     string `json:"deviceId"`
	IP           string `json:"ip"`
	UserAgent    string `json:"userAgent"`
}

// RefreshResp carries the rotated token pair.
type RefreshResp struct {
	rpcx.Base
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
	ExpiresIn    int64  `json:"expiresIn"`
}

// RespBase implements rpcx.Envelope.
func (r *RefreshResp) RespBase() *rpcx.Base { return &r.Base }

// LogoutReq logs out the caller's current device session.
type LogoutReq struct {
	UserID    int64  `json:"userId"`
	DeviceID  string `json:"deviceId"`
	SessionID int64  `json:"sessionId"`
}

// LogoutResp is empty on success.
type LogoutResp struct {
	rpcx.Base
}

// RespBase implements rpcx.Envelope.
func (r *LogoutResp) RespBase() *rpcx.Base { return &r.Base }

// ListSessionsReq lists active sessions of a user.
type ListSessionsReq struct {
	UserID          int64  `json:"userId"`
	CurrentDeviceID string `json:"currentDeviceId"`
}

// SessionItem describes one active device session.
type SessionItem struct {
	DeviceID     string `json:"deviceId"`
	DeviceName   string `json:"deviceName"`
	IP           string `json:"ip"`
	LastActiveAt int64  `json:"lastActiveAt"`
	Current      bool   `json:"current"`
}

// ListSessionsResp carries active sessions.
type ListSessionsResp struct {
	rpcx.Base
	Items []SessionItem `json:"items"`
}

// RespBase implements rpcx.Envelope.
func (r *ListSessionsResp) RespBase() *rpcx.Base { return &r.Base }

// KickSessionReq revokes all sessions of a target device.
type KickSessionReq struct {
	UserID         int64  `json:"userId"`
	TargetDeviceID string `json:"targetDeviceId"`
	Reason         string `json:"reason"`
}

// KickSessionResp is empty on success.
type KickSessionResp struct {
	rpcx.Base
}

// RespBase implements rpcx.Envelope.
func (r *KickSessionResp) RespBase() *rpcx.Base { return &r.Base }

// CreateWsTicketReq issues a one-time WS ticket bound to the session.
type CreateWsTicketReq struct {
	UserID    int64  `json:"userId"`
	DeviceID  string `json:"deviceId"`
	SessionID int64  `json:"sessionId"`
}

// CreateWsTicketResp carries the one-time ticket.
type CreateWsTicketResp struct {
	rpcx.Base
	Ticket    string `json:"ticket"`
	ExpiresIn int64  `json:"expiresIn"`
}

// RespBase implements rpcx.Envelope.
func (r *CreateWsTicketResp) RespBase() *rpcx.Base { return &r.Base }

// CheckTokenReq asks whether a session id is still active.
type CheckTokenReq struct {
	SessionID int64 `json:"sessionId"`
}

// CheckTokenResp is the fallback session check result.
type CheckTokenResp struct {
	rpcx.Base
	Valid     bool   `json:"valid"`
	UserID    int64  `json:"userId"`
	DeviceID  string `json:"deviceId"`
	ExpiresAt int64  `json:"expiresAt"`
}

// RespBase implements rpcx.Envelope.
func (r *CheckTokenResp) RespBase() *rpcx.Base { return &r.Base }

// BanAccountReq bans (status=1) or unbans (status=0) an account.
type BanAccountReq struct {
	UserID int64  `json:"userId"`
	Status int32  `json:"status"`
	Reason string `json:"reason"`
}

// BanAccountResp reports how many sessions were revoked.
type BanAccountResp struct {
	rpcx.Base
	RevokedCount int32 `json:"revokedCount"`
}

// RespBase implements rpcx.Envelope.
func (r *BanAccountResp) RespBase() *rpcx.Base { return &r.Base }
