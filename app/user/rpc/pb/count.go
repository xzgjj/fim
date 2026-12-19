package pb

import "fim/pkg/rpcx"

// MethodCountUsers is the RPC path for admin statistics.
const MethodCountUsers = "/fim.user.User/CountUsers"

// CountUsersReq asks for the total number of non-deleted users.
type CountUsersReq struct{}

// CountUsersResp carries the total user count.
type CountUsersResp struct {
	rpcx.Base
	Total int64 `json:"total"`
}

// RespBase implements rpcx.Envelope.
func (r *CountUsersResp) RespBase() *rpcx.Base { return &r.Base }
