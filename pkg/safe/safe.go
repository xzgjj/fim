// Package safe isolates panic recovery for long-lived goroutines and message
// handlers so one bad frame or record never crashes the whole process.
package safe

import (
	"fmt"
	"log/slog"
	"runtime/debug"
)

// Capture runs fn and converts a panic into an error. The stack is logged
// when logger is non-nil.
func Capture(logger *slog.Logger, label string, fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			if logger != nil {
				logger.Error("panic recovered",
					slog.String("label", label), slog.Any("panic", r), slog.String("stack", string(debug.Stack())))
			}
			err = fmt.Errorf("%s: panic recovered: %v", label, r)
		}
	}()
	return fn()
}

// Call runs fn for a background goroutine and logs (but never re-panics) any
// panic.
func Call(logger *slog.Logger, label string, fn func()) {
	_ = Capture(logger, label, func() error {
		fn()
		return nil
	})
}
