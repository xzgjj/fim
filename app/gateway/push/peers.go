package push

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"fim/app/gateway/rpcapi"
	rpcclient "fim/app/gateway/rpcapi/client"
)

// ErrNoPeer means no endpoint is configured for the target gateway id.
var ErrNoPeer = errors.New("push: peer gateway not configured")

// PeerSet maps gateway ids to PushRPC clients. The map is immutable after
// construction and published through an atomic pointer (copy-on-write), so
// cross-gateway pushes look up peers without taking a lock.
type PeerSet struct {
	clients atomic.Pointer[map[string]*rpcclient.Client]
}

// NewPeerSet dials every configured peer endpoint.
func NewPeerSet(endpoints map[string]string, timeout time.Duration) (*PeerSet, error) {
	clients := make(map[string]*rpcclient.Client, len(endpoints))
	closeAll := func() {
		for _, cl := range clients {
			_ = cl.Close()
		}
	}
	for id, endpoint := range endpoints {
		cl, err := rpcclient.New(endpoint, timeout)
		if err != nil {
			closeAll()
			return nil, err
		}
		clients[id] = cl
	}
	ps := &PeerSet{}
	ps.clients.Store(&clients)
	return ps, nil
}

// Push forwards a frame to a peer gateway.
func (p *PeerSet) Push(ctx context.Context, gatewayID string, req *rpcapi.PushReq) error {
	cl, err := p.lookup(gatewayID)
	if err != nil {
		return err
	}
	_, err = cl.Push(ctx, req)
	return err
}

// Kick forwards a kick request to a peer gateway.
func (p *PeerSet) Kick(ctx context.Context, gatewayID string, req *rpcapi.KickReq) error {
	cl, err := p.lookup(gatewayID)
	if err != nil {
		return err
	}
	_, err = cl.Kick(ctx, req)
	return err
}

func (p *PeerSet) lookup(gatewayID string) (*rpcclient.Client, error) {
	clients := p.clients.Load()
	if clients == nil {
		return nil, ErrNoPeer
	}
	cl := (*clients)[gatewayID]
	if cl == nil {
		return nil, ErrNoPeer
	}
	return cl, nil
}

// Close closes all peer connections. The published map is atomically cleared
// so subsequent lookups fail with ErrNoPeer; concurrent Close calls are safe.
func (p *PeerSet) Close() {
	if p == nil {
		return
	}
	clients := p.clients.Swap(nil)
	if clients == nil {
		return
	}
	for _, cl := range *clients {
		_ = cl.Close()
	}
}
