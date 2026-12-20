package gateway_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"fim/app/gateway/push"
	"fim/app/gateway/rpcapi"
)

type hubPeer struct {
	uid  int64
	did  string
	conn *websocket.Conn
}

func dialHubTicket(h *hubHarness, ticket string) (*websocket.Conn, error) {
	conn, resp, err := websocket.DefaultDialer.Dial(h.wsURL(ticket), nil)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	return conn, err
}

func connectHubPeers(t *testing.T, h *hubHarness, users int) []hubPeer {
	t.Helper()
	peers := make(chan hubPeer, users)
	errs := make(chan error, users)
	var wg sync.WaitGroup
	for i := 0; i < users; i++ {
		uid := int64(100 + i)
		did := fmt.Sprintf("dev-%d", i)
		sid := int64(1000 + i)
		ticket := fmt.Sprintf("shard-ticket-%d", i)
		h.issueTicket(ticket, uid, did, sid)
		h.markSession(sid)
		wg.Add(1)
		go func() {
			defer wg.Done()
			conn, err := dialHubTicket(h, ticket)
			if err != nil {
				errs <- fmt.Errorf("user %d dial: %w", uid, err)
				return
			}
			peers <- hubPeer{uid: uid, did: did, conn: conn}
		}()
	}
	wg.Wait()
	close(errs)
	close(peers)
	for err := range errs {
		t.Fatal(err)
	}
	list := make([]hubPeer, 0, users)
	for p := range peers {
		list = append(list, p)
	}
	return list
}

func assertPeerRegistryState(t *testing.T, h *hubHarness, peers []hubPeer, online, deliver bool) {
	t.Helper()
	for _, p := range peers {
		devices := h.hub.OnlineDevices(p.uid)
		if online && (len(devices) != 1 || devices[0] != p.did) {
			t.Fatalf("user %d devices=%v want %s", p.uid, devices, p.did)
		}
		if !online && len(devices) != 0 {
			t.Fatalf("user %d still online devices=%v", p.uid, devices)
		}
		if deliver {
			if err := h.hub.LocalDeliver(p.uid, p.did, []byte(`{"cmd":"ping"}`)); err != nil {
				t.Fatalf("local deliver user %d: %v", p.uid, err)
			}
		}
	}
}

func TestHubShardedRegistryConcurrentConnections(t *testing.T) {
	cfg := testWSConfig()
	cfg.MaxConnsPerUser = 2
	h := newHubHarness(t, cfg, 1000)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		h.hub.Shutdown(ctx)
	})
	const users = 24
	list := connectHubPeers(t, h, users)
	waitFor(t, 3*time.Second, func() bool {
		return h.hub.ConnCount() == users && h.hub.UserCount() == users
	})
	assertPeerRegistryState(t, h, list, true, true)

	half := users / 2
	for _, p := range list[:half] {
		_ = p.conn.Close()
	}
	waitFor(t, 3*time.Second, func() bool {
		return h.hub.ConnCount() == users-half && h.hub.UserCount() == users-half
	})
	assertPeerRegistryState(t, h, list[:half], false, false)
	assertPeerRegistryState(t, h, list[half:], true, true)
	for _, p := range list[half:] {
		_ = p.conn.Close()
	}
	waitFor(t, 3*time.Second, func() bool {
		return h.hub.ConnCount() == 0 && h.hub.UserCount() == 0
	})
}

func TestPeerSetCloseBlocksLookupsConcurrently(t *testing.T) {
	ps, err := push.NewPeerSet(map[string]string{"gw-x": "127.0.0.1:1"}, time.Second)
	if err != nil {
		t.Fatalf("NewPeerSet: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = ps.Push(ctx, "gw-x", &rpcapi.PushReq{UserID: 1})
			_ = ps.Kick(ctx, "missing", &rpcapi.KickReq{UserID: 1})
		}()
	}
	ps.Close()
	ps.Close()
	wg.Wait()
	if err := ps.Push(ctx, "gw-x", &rpcapi.PushReq{UserID: 1}); !errors.Is(err, push.ErrNoPeer) {
		t.Fatalf("push after close err=%v want ErrNoPeer", err)
	}
	if err := ps.Kick(ctx, "gw-x", &rpcapi.KickReq{UserID: 1}); !errors.Is(err, push.ErrNoPeer) {
		t.Fatalf("kick after close err=%v want ErrNoPeer", err)
	}
	ps2, err := push.NewPeerSet(nil, time.Millisecond)
	if err != nil {
		t.Fatalf("empty NewPeerSet: %v", err)
	}
	defer ps2.Close()
	if err := ps2.Push(ctx, "any", &rpcapi.PushReq{}); !errors.Is(err, push.ErrNoPeer) {
		t.Fatalf("empty peer push err=%v want ErrNoPeer", err)
	}
}
