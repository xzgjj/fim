package platform_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"fim/pkg/outbox"
)

func TestReplayDLQRequiresDatabase(t *testing.T) {
	if _, err := outbox.ReplayDLQ(context.Background(), nil, nil, 10, time.Now()); !errors.Is(err, outbox.ErrReplayNotConfigured) {
		t.Fatalf("nil db error=%v want ErrReplayNotConfigured", err)
	}
}
