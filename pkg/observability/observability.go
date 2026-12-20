// Package observability provides lightweight Prometheus text metrics and
// W3C trace context propagation shared by the gateway and RPC services.
// It keeps label cardinality bounded (route patterns, gRPC full methods,
// status classes) and has no external dependencies.
package observability

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"fim/pkg/middleware"
)

// MetricsAddrEnv enables a dedicated loopback /metrics listener for services
// (for example 127.0.0.1:9101). Empty disables the listener.
const MetricsAddrEnv = "FIM_METRICS_LISTEN"

const metricsShards = 32

// Metrics is a small thread-safe Prometheus-text registry. Series are spread
// across shards by full metric key so per-request Inc/Observe calls rarely
// contend on one mutex, while Render merges a consistent sorted view.
type Metrics struct {
	shards [metricsShards]metricShard
}

type metricShard struct {
	mu        sync.Mutex
	counters  map[string]float64
	histogram map[metricKey]*histogram
	gauges    map[string]float64
}

type metricKey struct {
	name   string
	labels string
}

type histogram struct {
	buckets []float64
	counts  []uint64
	count   uint64
	sum     float64
}

type histogramSample struct {
	counts []uint64
	count  uint64
	sum    float64
}

var (
	defaultOnce sync.Once
	defaultM    *Metrics
)

// Default returns the process-wide metrics registry.
func Default() *Metrics {
	defaultOnce.Do(func() { defaultM = NewMetrics() })
	return defaultM
}

// NewMetrics creates an isolated registry (used by tests).
func NewMetrics() *Metrics {
	m := &Metrics{}
	for i := range m.shards {
		m.shards[i].counters = map[string]float64{}
		m.shards[i].histogram = map[metricKey]*histogram{}
		m.shards[i].gauges = map[string]float64{}
	}
	return m
}

func (m *Metrics) shardFor(key string) *metricShard {
	var h uint64 = 14695981039346656037
	for i := 0; i < len(key); i++ {
		h ^= uint64(key[i])
		h *= 1099511628211
	}
	return &m.shards[h%metricsShards]
}

func labelString(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(k)
		b.WriteString(`="`)
		b.WriteString(escapeLabel(labels[k]))
		b.WriteString(`"`)
	}
	b.WriteByte('}')
	return b.String()
}

func escapeLabel(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, "\n", `\n`)
	return strings.ReplaceAll(v, `"`, `\"`)
}

func fullName(name string, labels map[string]string) string { return name + labelString(labels) }

// Inc increments a counter by 1.
func (m *Metrics) Inc(name string, labels map[string]string) { m.Add(name, labels, 1) }

// Add adds delta to a counter.
func (m *Metrics) Add(name string, labels map[string]string, delta float64) {
	key := fullName(name, labels)
	sh := m.shardFor(key)
	sh.mu.Lock()
	sh.counters[key] += delta
	sh.mu.Unlock()
}

// Set sets a gauge.
func (m *Metrics) Set(name string, labels map[string]string, v float64) {
	key := fullName(name, labels)
	sh := m.shardFor(key)
	sh.mu.Lock()
	sh.gauges[key] = v
	sh.mu.Unlock()
}

var durationBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

// Observe records a histogram observation in seconds.
func (m *Metrics) Observe(name string, labels map[string]string, seconds float64) {
	key := metricKey{name: name, labels: labelString(labels)}
	sh := m.shardFor(key.name + "\x00" + key.labels)
	sh.mu.Lock()
	h := sh.histogram[key]
	if h == nil {
		h = &histogram{buckets: durationBuckets, counts: make([]uint64, len(durationBuckets)+1)}
		sh.histogram[key] = h
	}
	h.count++
	h.sum += seconds
	for i, b := range h.buckets {
		if seconds <= b {
			h.counts[i]++
		}
	}
	h.counts[len(h.buckets)]++
	sh.mu.Unlock()
}

// Handler serves the registry in Prometheus text exposition format.
func (m *Metrics) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = w.Write([]byte(m.Render()))
	})
}

// Render renders all metrics deterministically for scraping/tests.
func (m *Metrics) Render() string {
	counters := make(map[string]float64)
	gauges := make(map[string]float64)
	histograms := make(map[metricKey]histogramSample)
	for i := range m.shards {
		sh := &m.shards[i]
		sh.mu.Lock()
		for k, v := range sh.counters {
			counters[k] = v
		}
		for k, v := range sh.gauges {
			gauges[k] = v
		}
		for k, h := range sh.histogram {
			histograms[k] = histogramSample{
				counts: append([]uint64(nil), h.counts...),
				count:  h.count,
				sum:    h.sum,
			}
		}
		sh.mu.Unlock()
	}
	var b strings.Builder
	keys := make([]string, 0, len(counters))
	for k := range counters {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, "%s %s\n", k, strconv.FormatFloat(counters[k], 'f', -1, 64))
	}
	gkeys := make([]string, 0, len(gauges))
	for k := range gauges {
		gkeys = append(gkeys, k)
	}
	sort.Strings(gkeys)
	for _, k := range gkeys {
		fmt.Fprintf(&b, "%s %s\n", k, strconv.FormatFloat(gauges[k], 'f', -1, 64))
	}
	hkeys := make([]metricKey, 0, len(histograms))
	for k := range histograms {
		hkeys = append(hkeys, k)
	}
	sort.Slice(hkeys, func(i, j int) bool { return hkeys[i].name+hkeys[i].labels < hkeys[j].name+hkeys[j].labels })
	for _, k := range hkeys {
		h := histograms[k]
		for i, bound := range durationBuckets {
			fmt.Fprintf(&b, "%s_bucket%s %d\n", k.name, addLabel(k.labels, "le", strconv.FormatFloat(bound, 'f', -1, 64)), h.counts[i])
		}
		fmt.Fprintf(&b, "%s_bucket%s %d\n", k.name, addLabel(k.labels, "le", "+Inf"), h.counts[len(durationBuckets)])
		fmt.Fprintf(&b, "%s_sum%s %s\n", k.name, k.labels, strconv.FormatFloat(h.sum, 'f', -1, 64))
		fmt.Fprintf(&b, "%s_count%s %d\n", k.name, k.labels, h.count)
	}
	return b.String()
}

func addLabel(labels, k, v string) string {
	extra := k + `="` + escapeLabel(v) + `"`
	if labels == "" {
		return "{" + extra + "}"
	}
	return strings.TrimSuffix(labels, "}") + "," + extra + "}"
}

// HTTPHandler records HTTP metrics into the default registry.
func HTTPHandler(route string, h http.Handler) http.Handler {
	return Default().HTTPHandler(route, h)
}

// HTTPHandler wraps h recording low-cardinality request count and latency
// metrics labeled by route pattern, method and status class/code.
func (m *Metrics) HTTPHandler(route string, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		h.ServeHTTP(rec, r)
		statusCode := strconv.Itoa(rec.status)
		m.Inc("fim_http_requests_total", map[string]string{"route": route, "method": r.Method, "status": statusCode})
		m.Observe("fim_http_request_duration_seconds", map[string]string{"route": route, "method": r.Method}, time.Since(start).Seconds())
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// Unwrap exposes the underlying writer to http.ResponseController (WS/CDN).
func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// UnaryServerInterceptor propagates incoming trace context into the handler
// context and records RPC server metrics with bounded labels.
func UnaryServerInterceptor(service string) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		ctx = ExtractIncoming(ctx)
		start := time.Now()
		resp, err := handler(ctx, req)
		code := "OK"
		if err != nil {
			code = status.Code(err).String()
		}
		Default().Inc("fim_rpc_requests_total", map[string]string{"service": service, "method": info.FullMethod, "code": code})
		Default().Observe("fim_rpc_request_duration_seconds", map[string]string{"service": service, "method": info.FullMethod}, time.Since(start).Seconds())
		return resp, err
	}
}

// ExtractIncoming reads traceparent / x-trace-id from incoming gRPC metadata
// and stores both trace context and request id in ctx.
func ExtractIncoming(ctx context.Context) context.Context {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return middleware.EnsureTrace(ctx)
	}
	var tc middleware.TraceContext
	hasTrace := false
	if vals := md.Get("traceparent"); len(vals) > 0 {
		tc, hasTrace = middleware.ParseTraceparent(vals[0])
	}
	requestID := ""
	if vals := md.Get("x-trace-id"); len(vals) > 0 {
		requestID = strings.TrimSpace(vals[0])
	}
	if !hasTrace {
		traceID := requestID
		if !middleware.IsTraceID(traceID) {
			traceID = middleware.NewTraceContext().TraceID
		}
		tc = middleware.TraceContext{TraceID: traceID, SpanID: middleware.NewSpanID(), Flags: middleware.SampleFlags(traceID)}
	}
	if requestID == "" {
		requestID = tc.TraceID
	}
	ctx = middleware.WithRequestID(ctx, requestID)
	return middleware.WithTrace(ctx, tc)
}

// InjectOutgoing attaches traceparent and x-trace-id to outgoing gRPC context.
func InjectOutgoing(ctx context.Context) context.Context {
	tc, ok := middleware.TraceFrom(ctx)
	if !ok {
		return ctx
	}
	child := middleware.TraceContext{TraceID: tc.TraceID, SpanID: middleware.NewSpanID(), Flags: tc.Flags}
	ctx = middleware.WithTrace(ctx, child)
	return metadata.AppendToOutgoingContext(ctx, "traceparent", middleware.FormatTraceparent(child), "x-trace-id", tc.TraceID)
}

// ObserveClientCall records one outgoing RPC call (used by pkg/rpcx).
func ObserveClientCall(method string, d time.Duration, failed bool) {
	code := "OK"
	if failed {
		code = "ERROR"
	}
	Default().Inc("fim_rpc_client_calls_total", map[string]string{"method": method, "code": code})
	Default().Observe("fim_rpc_client_call_duration_seconds", map[string]string{"method": method}, d.Seconds())
}

// StartMetricsServer serves /metrics on addr with explicit timeouts. It
// returns a no-op when addr is empty (metrics disabled).
func StartMetricsServer(ctx context.Context, addr string, logger *slog.Logger) func() {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return func() {}
	}
	mux := http.NewServeMux()
	mux.Handle("/metrics", Default().Handler())
	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadTimeout:       5 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
	}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			if logger != nil {
				logger.Warn("metrics server failed", slog.String("addr", addr), slog.Any("error", err))
			}
		}
	}()
	if logger != nil {
		logger.Info("metrics listening", slog.String("addr", addr))
	}
	return func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}
}

// StartFromEnv starts the metrics listener when FIM_METRICS_LISTEN is set.
func StartFromEnv(logger *slog.Logger) func() {
	addr := strings.TrimSpace(os.Getenv(MetricsAddrEnv))
	if addr == "" {
		return func() {}
	}
	// Refuse non-loopback bind addresses unless explicitly prefixed with ":".
	if !strings.HasPrefix(addr, ":") {
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			if logger != nil {
				logger.Warn("invalid metrics listen address, disabled", slog.String("addr", addr))
			}
			return func() {}
		}
		if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			if logger != nil {
				logger.Warn("metrics address must be loopback, disabled", slog.String("addr", addr))
			}
			return func() {}
		}
	}
	return StartMetricsServer(context.Background(), addr, logger)
}
