package push

import (
	"context"
	"errors"
	"sync"
	"time"

	"fim/app/gateway/rpcapi"
	rpcclient "fim/app/gateway/rpcapi/client"
)

// ErrNoPeer means no endpoint is configured for the target gateway id.
var ErrNoPeer = errors.New("push: peer gateway not configured")

// PeerSet maps gateway ids to PushRPC clients.
type PeerSet struct {
	mu      sync.RWMutex
	clients map[string]*rpcclient.Client
}

// NewPeerSet dials every configured peer endpoint.
func NewPeerSet(endpoints map[string]string, timeout time.Duration) (*PeerSet, error) {
	ps := &PeerSet{clients: make(map[string]*rpcclient.Client, len(endpoints))}
	for id, endpoint := range endpoints {
		cl, err := rpcclient.New(endpoint, timeout)
		if err != nil {
			ps.Close()
			return nil, err
		}
		ps.clients[id] = cl
	}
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
	p.mu.RLock()
	defer p.mu.RUnlock()
	cl := p.clients[gatewayID]
	if cl == nil {
		return nil, ErrNoPeer
	}
	return cl, nil
}

// Close closes all peer connections.
func (p *PeerSet) Close() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, cl := range p.clients {
		_ = cl.Close()
		delete(p.clients, id)
	}
}
