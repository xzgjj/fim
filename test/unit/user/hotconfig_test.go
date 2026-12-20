package user_test

import "testing"

func TestHotSearchMax(t *testing.T) {
	h := newHarness(t)
	if !h.svc.SetSearchMax(7) {
		t.Fatal("SetSearchMax positive should succeed")
	}
	if got := h.svc.CurrentSearchMax(); got != 7 {
		t.Fatalf("search max=%d", got)
	}
	if h.svc.SetSearchMax(0) || h.svc.SetSearchMax(-1) {
		t.Fatal("non-positive search max must be rejected")
	}
	if got := h.svc.CurrentSearchMax(); got != 7 {
		t.Fatalf("rejected update changed value: %d", got)
	}
}
