package group_test

import "testing"

func TestHotMaxMember(t *testing.T) {
	h := newHarness(t)
	if got := h.svc.CurrentMaxMember(); got != 5 {
		t.Fatalf("initial max member=%d", got)
	}
	if !h.svc.SetMaxMember(8) {
		t.Fatal("SetMaxMember positive should succeed")
	}
	if got := h.svc.CurrentMaxMember(); got != 8 {
		t.Fatalf("max member=%d", got)
	}
	if h.svc.SetMaxMember(0) || h.svc.SetMaxMember(-1) {
		t.Fatal("non-positive max member must be rejected")
	}
	if got := h.svc.CurrentMaxMember(); got != 8 {
		t.Fatalf("rejected update changed value: %d", got)
	}
}
