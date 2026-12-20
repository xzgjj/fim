package push

import (
	"context"

	"fim/app/gateway/rpcapi"
	rpcclient "fim/app/gateway/rpcapi/client"
)

// OnlineCount sums local connection counts across all configured peer gateways.
// Unreachable peers are skipped; zero is returned when none respond.
func (p *PeerSet) OnlineCount(ctx context.Context) int64 {
	if p == nil {
		return 0
	}
	clientsMap := p.clients.Load()
	if clientsMap == nil {
		return 0
	}
	clients := make([]*rpcclient.Client, 0, len(*clientsMap))
	for _, cl := range *clientsMap {
		clients = append(clients, cl)
	}
	var total int64
	for _, cl := range clients {
		resp, err := cl.OnlineCount(ctx, &rpcapi.OnlineCountReq{})
		if err == nil && resp != nil {
			total += int64(resp.Connections)
		}
	}
	return total
}
