package dbtx_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	mysqldriver "github.com/go-sql-driver/mysql"

	"fim/pkg/dbtx"
)

func TestIsRetryable(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"deadlock", &mysqldriver.MySQLError{Number: 1213, Message: "Deadlock found"}, true},
		{"wrapped-lock-timeout", fmt.Errorf("tx: %w", &mysqldriver.MySQLError{Number: 1205, Message: "Lock wait timeout"}), true},
		{"duplicate", &mysqldriver.MySQLError{Number: 1062, Message: "Duplicate entry"}, false},
		{"plain", errors.New("boom"), false},
		{"nil", nil, false},
	}
	for _, tc := range cases {
		if got := dbtx.IsRetryable(tc.err); got != tc.want {
			t.Fatalf("%s: IsRetryable=%v want %v", tc.name, got, tc.want)
		}
	}
}

func TestRetryDeadlockThenSuccess(t *testing.T) {
	deadlock := &mysqldriver.MySQLError{Number: 1213, Message: "Deadlock found"}
	calls := 0
	err := dbtx.Retry(context.Background(), 3, func() error {
		calls++
		if calls < 3 {
			return deadlock
		}
		return nil
	})
	if err != nil || calls != 3 {
		t.Fatalf("Retry err=%v calls=%d want nil/3", err, calls)
	}
}

func TestRetryExhaustsAndDoesNotRetryBusinessErrors(t *testing.T) {
	deadlock := &mysqldriver.MySQLError{Number: 1213, Message: "Deadlock found"}
	calls := 0
	err := dbtx.Retry(context.Background(), 2, func() error {
		calls++
		return deadlock
	})
	if !errors.Is(err, deadlock) || calls != 2 {
		t.Fatalf("exhausted err=%v calls=%d want deadlock/2", err, calls)
	}
	calls = 0
	business := &mysqldriver.MySQLError{Number: 1062, Message: "Duplicate entry"}
	err = dbtx.Retry(context.Background(), 3, func() error {
		calls++
		return business
	})
	if !errors.Is(err, business) || calls != 1 {
		t.Fatalf("non-retryable err=%v calls=%d want 1", err, calls)
	}
	if err := dbtx.Retry(context.Background(), 0, func() error { return nil }); err != nil {
		t.Fatalf("zero attempts: %v", err)
	}
}

func TestRetryStopsOnContextCancel(t *testing.T) {
	deadlock := &mysqldriver.MySQLError{Number: 1213, Message: "Deadlock found"}
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	err := dbtx.Retry(ctx, 5, func() error {
		calls++
		cancel()
		return deadlock
	})
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("canceled err=%v calls=%d", err, calls)
	}
	if err := dbtx.Retry(ctx, 1, func() error { return nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled err=%v want context.Canceled", err)
	}
}
