package middleware

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"hash/fnv"
	"os"
	"strconv"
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

// NewTraceContext creates a fresh trace context whose sampled flag follows
// FIM_TRACE_SAMPLE_RATIO (default 0.01, i.e. 1% head-based sampling). The
// decision is deterministic for a trace id so every hop agrees on it.
func NewTraceContext() TraceContext {
	tc := TraceContext{TraceID: randomHex(16), SpanID: randomHex(8)}
	tc.Flags = sampleFlags(tc.TraceID)
	return tc
}

// Sampled reports whether the trace's sampled bit is set.
func Sampled(tc TraceContext) bool {
	return len(tc.Flags) == 2 && strings.HasSuffix(strings.ToLower(tc.Flags), "1")
}

// TraceSampleRatio returns the configured head sampling ratio, clamped to [0,1].
func TraceSampleRatio() float64 {
	raw := strings.TrimSpace(os.Getenv("FIM_TRACE_SAMPLE_RATIO"))
	if raw == "" {
		return 0.01
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v < 0 {
		return 0.01
	}
	if v > 1 {
		return 1
	}
	return v
}

// SampleFlags returns the sampled flag ("01"/"00") for a trace id using
// the configured head sampling ratio.
func SampleFlags(traceID string) string { return sampleFlags(traceID) }

func sampleFlags(traceID string) string {
	ratio := TraceSampleRatio()
	if ratio <= 0 {
		return "00"
	}
	if ratio >= 1 {
		return "01"
	}
	// Derive a stable [0,1) bucket from the trace id bytes.
	h := fnv.New64a()
	_, _ = h.Write([]byte(traceID))
	bucket := float64(h.Sum64()>>11) / float64(uint64(1)<<53)
	if bucket < ratio {
		return "01"
	}
	return "00"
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
