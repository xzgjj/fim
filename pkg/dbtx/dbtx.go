// Package dbtx provides bounded retries for transient MySQL transaction
// failures such as deadlocks and lock wait timeouts.
package dbtx

import (
	"context"
	"errors"
	"time"

	mysqldriver "github.com/go-sql-driver/mysql"
)

// DefaultAttempts is the default total number of attempts per transaction.
const DefaultAttempts = 3

// IsRetryable reports whether err is a MySQL deadlock (1213) or lock wait
// timeout (1205), including wrapped errors.
func IsRetryable(err error) bool {
	var mysqlErr *mysqldriver.MySQLError
	if !errors.As(err, &mysqlErr) {
		return false
	}
	return mysqlErr.Number == 1213 || mysqlErr.Number == 1205
}

// Retry runs fn up to attempts times with linear backoff while the error is
// retryable and ctx is alive. Non-retryable errors and context cancellation
// return immediately.
func Retry(ctx context.Context, attempts int, fn func() error) error {
	if attempts <= 0 {
		attempts = 1
	}
	var err error
	for attempt := 0; attempt < attempts; attempt++ {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		err = fn()
		if err == nil || !IsRetryable(err) || attempt == attempts-1 {
			return err
		}
		delay := time.Duration(attempt+1) * 20 * time.Millisecond
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return err
}
