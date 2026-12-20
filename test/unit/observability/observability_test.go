//go:build unit

package observability_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"fim/pkg/middleware"
	"fim/pkg/observability"
)

func TestMetricsRenderAndHTTPHandler(t *testing.T) {
	m := observability.NewMetrics()
	h := m.HTTPHandler("/ping", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ping", nil))
	if rec.Code != http.StatusTeapot {
		t.Fatalf("status = %d", rec.Code)
	}
	out := m.Render()
	if !strings.Contains(out, `fim_http_requests_total{method="GET",route="/ping",status="418"} 1`) {
		t.Fatalf("counter missing in:\n%s", out)
	}
	if !strings.Contains(out, `fim_http_request_duration_seconds_bucket{method="GET",route="/ping",le="+Inf"} 1`) {
		t.Fatalf("histogram missing in:\n%s", out)
	}
}

func TestHistogramCumulativeAndScrape(t *testing.T) {
	m := observability.NewMetrics()
	m.Observe("demo_seconds", map[string]string{"a": "b"}, 0.02)
	m.Observe("demo_seconds", map[string]string{"a": "b"}, 3)
	m.Set("demo_gauge", nil, 2.5)
	out := m.Render()
	for _, want := range []string{
		`demo_seconds_bucket{a="b",le="0.005"} 0`,
		`demo_seconds_bucket{a="b",le="0.025"} 1`,
		`demo_seconds_bucket{a="b",le="5"} 2`,
		`demo_seconds_count{a="b"} 2`,
		"demo_gauge 2.5",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if !strings.Contains(rec.Header().Get("Content-Type"), "text/plain") {
		t.Fatalf("content-type = %q", rec.Header().Get("Content-Type"))
	}
}

func TestServerInterceptorTraceExtractionAndMetrics(t *testing.T) {
	// Reset the default registry between runs by only asserting deltas.
	before := observability.Default().Render()
	inCtx := metadata.NewIncomingContext(context.Background(), metadata.Pairs(
		"traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01",
		"x-trace-id", "req-1",
	))
	var gotTrace, gotReq string
	interceptor := observability.UnaryServerInterceptor("svc")
	_, err := interceptor(inCtx, nil, &grpc.UnaryServerInfo{FullMethod: "/demo.Svc/Err"}, func(ctx context.Context, _ any) (any, error) {
		if tc, ok := middleware.TraceFrom(ctx); ok {
			gotTrace = tc.TraceID
		}
		gotReq = middleware.TraceID(ctx)
		return nil, status.Error(codes.PermissionDenied, "no")
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if gotTrace != "4bf92f3577b34da6a3ce929d0e0e4736" || gotReq != "req-1" {
		t.Fatalf("trace=%q req=%q", gotTrace, gotReq)
	}
	after := observability.Default().Render()
	if after == before || !strings.Contains(after, `fim_rpc_requests_total{code="PermissionDenied",method="/demo.Svc/Err",service="svc"} 1`) {
		t.Fatalf("server metric missing:\n%s", after)
	}
}

func TestInjectAndExtractOutgoing(t *testing.T) {
	tc := middleware.TraceContext{TraceID: "4bf92f3577b34da6a3ce929d0e0e4736", SpanID: middleware.NewSpanID(), Flags: "01"}
	ctx := middleware.WithTrace(middleware.WithRequestID(context.Background(), "req-9"), tc)
	out := observability.InjectOutgoing(ctx)
	// Simulate the receiving server: metadata keys are lowercased by gRPC.
	md, ok := metadata.FromOutgoingContext(out)
	if !ok {
		t.Fatal("missing outgoing metadata")
	}
	inCtx := metadata.NewIncomingContext(context.Background(), md)
	got := observability.ExtractIncoming(inCtx)
	tc2, ok := middleware.TraceFrom(got)
	if !ok || tc2.TraceID != tc.TraceID || tc2.SpanID == tc.SpanID {
		t.Fatalf("trace not propagated correctly: %+v", tc2)
	}
	if middleware.TraceID(got) != tc.TraceID {
		t.Fatalf("request id = %q", middleware.TraceID(got))
	}
	// No outgoing trace: InjectOutgoing is a passthrough.
	plain := observability.InjectOutgoing(context.Background())
	if _, ok := metadata.FromOutgoingContext(plain); ok {
		t.Fatal("unexpected metadata")
	}
}

func TestObserveClientCallAndStartMetricsServer(t *testing.T) {
	observability.ObserveClientCall("/a.B/C", time.Millisecond, false)
	observability.ObserveClientCall("/a.B/C", time.Millisecond, true)
	out := observability.Default().Render()
	if !strings.Contains(out, `code="ERROR",method="/a.B/C"`) {
		t.Fatalf("client error metric missing:\n%s", out)
	}
	stop := observability.StartMetricsServer(context.Background(), "127.0.0.1:0", nil)
	stop()
	// Empty address is a no-op.
	observability.StartMetricsServer(context.Background(), "", nil)()
}

func TestStartFromEnvRejectsNonLoopback(t *testing.T) {
	t.Setenv(observability.MetricsAddrEnv, "0.0.0.0:9100")
	stop := observability.StartFromEnv(nil)
	stop() // disabled for non-loopback binds
	t.Setenv(observability.MetricsAddrEnv, "")
	stop = observability.StartFromEnv(nil)
	stop()
}
