package auth_test

import (
	"context"
	"testing"

	"fim/pkg/errno"
	"fim/pkg/outbox"
)

func TestOutboxEnqueueValidation(t *testing.T) {
	if err := outbox.Enqueue(nil, outbox.Event{Topic: "t", EventType: "e"}); errno.CodeOf(err) != errno.InternalError {
		t.Fatalf("nil tx code=%d want 80001", errno.CodeOf(err))
	}
	if err := outbox.Enqueue(nil, outbox.Event{}); errno.CodeOf(err) != errno.InternalError {
		t.Fatalf("nil tx without fields code=%d", errno.CodeOf(err))
	}
	if _, err := (&outbox.Relayer{}).RelayOnce(context.Background()); err == nil {
		t.Fatal("unconfigured relayer should fail")
	}
	if (outbox.Row{}).TableName() != "outbox_event" {
		t.Fatal("unexpected outbox table name")
	}
}
