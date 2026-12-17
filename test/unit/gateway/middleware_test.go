package gateway_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"fim/pkg/errno"
	"fim/pkg/middleware"
)

func TestRequestIDUsesHeaderOrGenerates(t *testing.T) {
	var gotID string
	h := middleware.RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotID = middleware.TraceID(r.Context())
	}))
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set(middleware.RequestIDHeader, "req-abc")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if gotID != "req-abc" || rec.Header().Get(middleware.RequestIDHeader) != "req-abc" {
		t.Fatalf("id=%q header=%q", gotID, rec.Header().Get(middleware.RequestIDHeader))
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if gotID == "" || rec.Header().Get(middleware.RequestIDHeader) != gotID {
		t.Fatalf("generated id=%q header=%q", gotID, rec.Header().Get(middleware.RequestIDHeader))
	}
}

func TestAccessLogDoesNotLeakSensitiveData(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	h := middleware.Chain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("secret-response-body"))
	}), middleware.RequestID, func(next http.Handler) http.Handler {
		return middleware.AccessLog(logger, next)
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader("secret-request-body"))
	req.Header.Set("Authorization", "Bearer super-secret-token")
	req.Header.Set("Cookie", "sid=secret-cookie")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	logged := buf.String()
	for _, forbidden := range []string{"super-secret-token", "secret-request-body", "secret-cookie", "secret-response-body", "Authorization", "Cookie"} {
		if strings.Contains(logged, forbidden) {
			t.Fatalf("access log leaked %q: %s", forbidden, logged)
		}
	}
	for _, required := range []string{`"method":"POST"`, `"path":"/api/v1/auth/login"`, `"status":201`, `"requestId"`} {
		if !strings.Contains(logged, required) {
			t.Fatalf("access log missing %s: %s", required, logged)
		}
	}
}

func TestRecoveryWritesUnifiedInternalError(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	h := middleware.Chain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom-secret")
	}), middleware.RequestID, func(next http.Handler) http.Handler {
		return middleware.Recovery(logger, next)
	})
	req := httptest.NewRequest(http.MethodGet, "/panic", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d want 500", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"code":80001`) || !strings.Contains(body, `"traceId"`) {
		t.Fatalf("unexpected body: %s", body)
	}
	if strings.Contains(body, "boom-secret") {
		t.Fatalf("panic value leaked to client: %s", body)
	}
	if !strings.Contains(buf.String(), "http panic recovered") {
		t.Fatalf("panic not logged: %s", buf.String())
	}
}

func TestCallerContext(t *testing.T) {
	ctx := middleware.WithCaller(context.Background(), middleware.Caller{UserID: 7, DeviceID: "d1", SessionID: 9})
	caller, ok := middleware.CallerFrom(ctx)
	if !ok || caller.UserID != 7 || caller.DeviceID != "d1" || caller.SessionID != 9 {
		t.Fatalf("caller=%+v ok=%v", caller, ok)
	}
	if _, ok := middleware.CallerFrom(context.Background()); ok {
		t.Fatal("empty ctx should not have caller")
	}
	order := ""
	base := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { order += "H" })
	wrap := func(tag string) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order += tag
				next.ServeHTTP(w, r)
			})
		}
	}
	middleware.Chain(base, wrap("A"), wrap("B")).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if order != "ABH" {
		t.Fatalf("chain order=%q want ABH", order)
	}
	if errno.CodeOf(nil) != errno.OK {
		t.Fatal("CodeOf(nil) must be OK")
	}
}
