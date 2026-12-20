package middleware

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
)

// TraceContext is a minimal W3C Trace Context (traceparent) carrier.
type TraceContext struct {
	TraceID string
	SpanID  string
	Flags   string
}

type traceCtxKey struct{}

// WithTrace stores the trace context in ctx.
func WithTrace(ctx context.Context, tc TraceContext) context.Context {
	return context.WithValue(ctx, traceCtxKey{}, tc)
}

// TraceFrom extracts the trace context written by RequestID or the RPC
// server interceptor.
func TraceFrom(ctx context.Context) (TraceContext, bool) {
	tc, ok := ctx.Value(traceCtxKey{}).(TraceContext)
	return tc, ok
}

// ParseTraceparent parses a W3C traceparent header (version 00).
func ParseTraceparent(raw string) (TraceContext, bool) {
	parts := strings.Split(strings.TrimSpace(raw), "-")
	if len(parts) != 4 || parts[0] != "00" {
		return TraceContext{}, false
	}
	if !isHexLen(parts[1], 32) || !isHexLen(parts[2], 16) || !isHexLen(parts[3], 2) {
		return TraceContext{}, false
	}
	if isAllZero(parts[1]) || isAllZero(parts[2]) {
		return TraceContext{}, false
	}
	return TraceContext{TraceID: strings.ToLower(parts[1]), SpanID: strings.ToLower(parts[2]), Flags: strings.ToLower(parts[3])}, true
}

// FormatTraceparent renders tc in W3C traceparent format.
func FormatTraceparent(tc TraceContext) string {
	version := "00"
	if tc.TraceID == "" || tc.SpanID == "" {
		return ""
	}
	flags := tc.Flags
	if flags == "" {
		flags = "01"
	}
	return version + "-" + tc.TraceID + "-" + tc.SpanID + "-" + flags
}

// NewTraceContext creates a fresh sampled trace context.
func NewTraceContext() TraceContext {
	return TraceContext{TraceID: randomHex(16), SpanID: randomHex(8), Flags: "01"}
}

// NewSpanID returns a fresh 16-hex-character span id.
func NewSpanID() string { return randomHex(8) }

// IsTraceID reports whether s is a 32-hex-character trace id.
func IsTraceID(s string) bool { return isHexLen(s, 32) && !isAllZero(s) }

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand failure is unrecoverable; fall back to fixed non-zero
		// pattern rather than panicking in the request path.
		for i := range b {
			b[i] = byte(i + 1)
		}
	}
	return hex.EncodeToString(b)
}

func isHexLen(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isDigit := c >= '0' && c <= '9'
		isLowerHex := c >= 'a' && c <= 'f'
		isUpperHex := c >= 'A' && c <= 'F'
		if !isDigit && !isLowerHex && !isUpperHex {
			return false
		}
	}
	return true
}

func isAllZero(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != '0' {
			return false
		}
	}
	return true
}
