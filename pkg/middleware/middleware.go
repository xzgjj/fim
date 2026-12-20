// Package middleware provides transport-agnostic HTTP middleware and the
// caller/request-id context helpers shared by gateway and tests.
package middleware

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"fim/pkg/errno"
)

type ctxKey int

const (
	ctxKeyRequestID ctxKey = iota + 1
	ctxKeyCaller
)

// RequestIDHeader is the client/gateway correlation header.
const RequestIDHeader = "X-Request-Id"

// Caller is the authenticated identity injected by the JWT middleware.
type Caller struct {
	UserID    int64
	DeviceID  string
	SessionID int64
}

// WithRequestID stores the request/trace id in ctx.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, ctxKeyRequestID, id)
}

func traceIDOf(ctx context.Context) string {
	if tc, ok := TraceFrom(ctx); ok {
		return tc.TraceID
	}
	return ""
}

// TraceID returns the request/trace id stored in ctx, or "".
func TraceID(ctx context.Context) string {
	id, _ := ctx.Value(ctxKeyRequestID).(string)
	return id
}

// WithCaller stores the authenticated caller in ctx.
func WithCaller(ctx context.Context, caller Caller) context.Context {
	return context.WithValue(ctx, ctxKeyCaller, caller)
}

// CallerFrom returns the authenticated caller in ctx.
func CallerFrom(ctx context.Context) (Caller, bool) {
	caller, ok := ctx.Value(ctxKeyCaller).(Caller)
	return caller, ok
}

// Chain applies middleware in order: Chain(h, a, b) runs a(b(h)).
func Chain(h http.Handler, mws ...func(http.Handler) http.Handler) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}

// RequestID reads X-Request-Id (generating a UUID when absent), honors an
// incoming W3C traceparent for the trace id, writes X-Request-Id and
// traceparent response headers and stores both in the request context.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.Header.Get(RequestIDHeader))
		tc, hasTrace := ParseTraceparent(r.Header.Get("traceparent"))
		if id == "" {
			if hasTrace {
				id = tc.TraceID
			} else {
				id = uuid.NewString()
			}
		}
		if !hasTrace {
			traceID := id
			if !IsTraceID(traceID) {
				traceID = NewTraceContext().TraceID
			}
			tc = TraceContext{TraceID: traceID, SpanID: NewSpanID(), Flags: SampleFlags(traceID)}
		}
		w.Header().Set(RequestIDHeader, id)
		w.Header().Set("traceparent", FormatTraceparent(tc))
		ctx := WithTrace(WithRequestID(r.Context(), id), tc)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// EnsureTrace returns the context carrying a trace context, generating one
// when absent (used by non-HTTP entry points such as RPC handlers).
func EnsureTrace(ctx context.Context) context.Context {
	if _, ok := TraceFrom(ctx); ok {
		return ctx
	}
	return WithTrace(ctx, NewTraceContext())
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// Hijack forwards to the underlying ResponseWriter so WebSocket upgrades work
// through the logging middleware (gorilla asserts http.Hijacker directly).
func (s *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := s.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("middleware: hijack not supported")
	}
	return h.Hijack()
}

// Unwrap exposes the underlying ResponseWriter to http.ResponseController.
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// AccessLog records method, path, status, duration and request id. It never
// logs request bodies, Authorization or cookies (R-03).
func AccessLog(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		if logger != nil {
			logger.Info("http access",
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", rec.status),
				slog.Int64("durationMs", time.Since(start).Milliseconds()),
				slog.String("requestId", TraceID(r.Context())),
				slog.String("traceId", traceIDOf(r.Context())),
			)
		}
	})
}

// Recovery converts panics into the unified 80001 envelope (HTTP 200 per
// spec1-2) and logs the panic value without leaking it to the client.
func Recovery(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				if logger != nil {
					logger.Error("http panic recovered",
						slog.Any("panic", recovered),
						slog.String("path", r.URL.Path),
						slog.String("requestId", TraceID(r.Context())),
					)
				}
				writeInternalError(w, r.Context())
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func writeInternalError(w http.ResponseWriter, ctx context.Context) {
	e := errno.New(errno.InternalError, "")
	body, _ := json.Marshal(map[string]any{
		"code":    int(e.Code),
		"message": e.Msg,
		"data":    nil,
		"traceId": TraceID(ctx),
	})
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}
