package gateway_test

import (
	"testing"

	"fim/app/gateway/push"
)

func TestGroupActionsByUserPreservesOrderAndMerges(t *testing.T) {
	actions := []push.Action{
		{UserID: 3, DeviceID: "d1", Frame: []byte(`{"a":1}`)},
		{UserID: 1, DeviceID: "", Frame: []byte(`{"a":2}`)},
		{UserID: 3, DeviceID: "d2", Frame: []byte(`{"a":3}`)},
		{UserID: 2, KickReason: "banned"},
		{UserID: 1, KickReason: "kick"},
	}
	order, byUser := push.GroupActionsByUser(actions)
	if len(order) != 3 || order[0] != 3 || order[1] != 1 || order[2] != 2 {
		t.Fatalf("order = %v", order)
	}
	if got := byUser[3]; len(got) != 2 || string(got[0].Frame) != `{"a":1}` || string(got[1].Frame) != `{"a":3}` {
		t.Fatalf("user3 actions = %+v", got)
	}
	if got := byUser[1]; len(got) != 2 || string(got[0].Frame) != `{"a":2}` || got[1].KickReason != "kick" {
		t.Fatalf("user1 actions = %+v", got)
	}
	if got := byUser[2]; len(got) != 1 || got[0].KickReason != "banned" {
		t.Fatalf("user2 actions = %+v", got)
	}
	if empty, m := push.GroupActionsByUser(nil); len(empty) != 0 || len(m) != 0 {
		t.Fatalf("nil actions => order=%v map=%v", empty, m)
	}
}
