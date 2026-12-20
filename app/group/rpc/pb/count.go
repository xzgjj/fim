package pb

import "fim/pkg/rpcx"

// MethodCountGroups is the RPC path for admin statistics.
const MethodCountGroups = "/fim.group.Group/CountGroups"

// CountGroupsReq asks for the total number of non-deleted groups.
type CountGroupsReq struct{}

// CountGroupsResp carries the total group count.
type CountGroupsResp struct {
	rpcx.Base
	Total int64 `json:"total"`
}

// RespBase implements rpcx.Envelope.
func (r *CountGroupsResp) RespBase() *rpcx.Base { return &r.Base }
