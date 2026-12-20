package conversation_test

import (
	"testing"
	"time"
)

func TestHotRecallWindow(t *testing.T) {
	svc, _, _, _ := newService(t, nil)
	if got := svc.CurrentRecallWindow(); got != baseLimits().RecallWindow {
		t.Fatalf("initial recall window=%v", got)
	}
	if !svc.SetRecallWindow(2 * time.Hour) {
		t.Fatal("SetRecallWindow positive should succeed")
	}
	if got := svc.CurrentRecallWindow(); got != 2*time.Hour {
		t.Fatalf("recall window=%v", got)
	}
	if svc.SetRecallWindow(0) || svc.SetRecallWindow(-time.Second) {
		t.Fatal("non-positive recall window must be rejected")
	}
	if got := svc.CurrentRecallWindow(); got != 2*time.Hour {
		t.Fatalf("rejected update changed value: %v", got)
	}
}
