package log_test

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"fim/app/log/rpc/logic"
	"fim/app/log/rpc/model"
	logpb "fim/app/log/rpc/pb"
	"fim/pkg/adminauth"
	"fim/pkg/errno"
)

type fakeStore struct {
	mu        sync.Mutex
	rows      []model.LogEvent
	insertErr error
	queryErr  error
	delErr    error
	deleted   int64
	filters   []model.QueryFilter
}

func (f *fakeStore) InsertBatch(_ context.Context, rows []model.LogEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.insertErr != nil {
		return f.insertErr
	}
	f.rows = append(f.rows, rows...)
	return nil
}
func (f *fakeStore) Query(_ context.Context, q model.QueryFilter) ([]model.LogEvent, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.filters = append(f.filters, q)
	if f.queryErr != nil {
		return nil, 0, f.queryErr
	}
	return f.rows, int64(len(f.rows)), nil
}
func (f *fakeStore) ErrorRate(_ context.Context, _, _ time.Time) ([]model.ErrorRateItem, error) {
	return []model.ErrorRateItem{{EventType: "message.created", Total: 4, Errors: 1}}, nil
}
func (f *fakeStore) DeleteBefore(_ context.Context, _ time.Time) (int64, error) {
	if f.delErr != nil {
		return 0, f.delErr
	}
	return f.deleted, nil
}

type fakeDedup struct {
	seen map[string]bool
}

func (d *fakeDedup) Seen(_ context.Context, key string) (bool, error) {
	return d.seen[key], nil
}

func (d *fakeDedup) Mark(_ context.Context, key string, _ time.Duration) (bool, error) {
	if d.seen == nil {
		d.seen = map[string]bool{}
	}
	if d.seen[key] {
		return false, nil
	}
	d.seen[key] = true
	return true, nil
}

func newSvc(t *testing.T, store model.Store, opts ...func(*logic.Options)) *logic.Service {
	t.Helper()
	o := logic.Options{Store: store, AdminToken: "tok", BatchSize: 2, DetailMaxBytes: 64, Now: func() time.Time { return time.UnixMilli(1_700_000_000_000) }}
	for _, fn := range opts {
		fn(&o)
	}
	svc, err := logic.New(o)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return svc
}

func adminCtx() context.Context {
	return adminauth.WithIncoming(context.Background(), "tok", 1, adminauth.RoleAdmin)
}

func TestRedactAndCategorize(t *testing.T) {
	in := map[string]any{"password": "p", "nested": map[string]any{"accessToken": "x", "ok": "v"}, "list": []any{map[string]any{"secret": "s"}}}
	out := logic.Redact(in)
	if out["password"] != "***" {
		t.Fatalf("password not masked: %v", out)
	}
	nested := out["nested"].(map[string]any)
	if nested["accessToken"] != "***" || nested["ok"] != "v" {
		t.Fatalf("nested mask wrong: %v", nested)
	}
	if in["password"] != "p" {
		t.Fatal("Redact mutated input")
	}
	cases := map[[2]string]string{
		{"log.client", "client"}:           "client",
		{"user.login", "service"}:          "login",
		{"group.member.kicked", "service"}: "audit",
		{"log.error", "service"}:           "service",
		{"message.created", "service"}:     "service",
	}
	for k, want := range cases {
		if got := logic.Categorize(k[0], k[1]); got != want {
			t.Fatalf("Categorize(%q,%q)=%q want %q", k[0], k[1], got, want)
		}
	}
}

func TestConsumeRawBatchFlushRedactAndDedup(t *testing.T) {
	store := &fakeStore{}
	dedup := &fakeDedup{}
	svc := newSvc(t, store, func(o *logic.Options) { o.Dedup = dedup })
	raw := `{"eventId":"e1","eventType":"user.login","service":"auth","detail":{"password":"x","ok":1},"occurredAt":1700000000000}`
	if err := svc.ConsumeRaw(context.Background(), []byte(raw)); err != nil {
		t.Fatalf("consume: %v", err)
	}
	if err := svc.ConsumeRaw(context.Background(), []byte(raw)); err != nil {
		t.Fatalf("dup consume: %v", err)
	}
	if svc.BufferLen() != 1 {
		t.Fatalf("buffer=%d want 1", svc.BufferLen())
	}
	if err := svc.ConsumeRaw(context.Background(), []byte(`{"eventId":"e2","eventType":"log.error","level":"ERROR","detail":{"msg":"x"}}`)); err != nil {
		t.Fatalf("consume2: %v", err)
	}
	if len(store.rows) != 2 {
		t.Fatalf("rows=%d want 2", len(store.rows))
	}
	if store.rows[0].Category != "login" || store.rows[0].Level != "info" {
		t.Fatalf("unexpected row: %+v", store.rows[0])
	}
	var d map[string]any
	if err := json.Unmarshal(store.rows[0].Detail, &d); err != nil || d["password"] != "***" {
		t.Fatalf("detail not redacted: %s", store.rows[0].Detail)
	}
	if store.rows[1].Level != "error" || store.rows[1].Category != "service" {
		t.Fatalf("unexpected row2: %+v", store.rows[1])
	}
	if err := svc.ConsumeRaw(context.Background(), []byte(`{}`)); errno.CodeOf(err) != errno.InvalidParam {
		t.Fatalf("missing eventType code=%v", errno.CodeOf(err))
	}
	if err := svc.ConsumeRaw(context.Background(), []byte(`not-json`)); errno.CodeOf(err) != errno.InvalidParam {
		t.Fatalf("bad json code=%v", errno.CodeOf(err))
	}
}

func TestConsumeRawTruncatesOversizedDetail(t *testing.T) {
	store := &fakeStore{}
	svc := newSvc(t, store, func(o *logic.Options) { o.BatchSize = 1 })
	big := strings.Repeat("a", 200)
	if err := svc.ConsumeRaw(context.Background(), []byte(`{"eventType":"log.info","detail":{"msg":"`+big+`"}}`)); err != nil {
		t.Fatalf("consume: %v", err)
	}
	if len(store.rows) != 1 || string(store.rows[0].Detail) != `{"truncated":true}` {
		t.Fatalf("detail=%s", store.rows[0].Detail)
	}
}

func TestQueryLogsAndWriteBatchAuthorizationAndValidation(t *testing.T) {
	store := &fakeStore{}
	svc := newSvc(t, store)
	if _, err := svc.QueryLogs(context.Background(), &logpb.QueryLogsReq{}); errno.CodeOf(err) != errno.Unauthorized {
		t.Fatalf("want unauthorized got %v", err)
	}
	badRole := adminauth.WithIncoming(context.Background(), "tok", 1, "operator")
	if _, err := svc.QueryLogs(badRole, &logpb.QueryLogsReq{}); errno.CodeOf(err) != errno.Forbidden {
		t.Fatalf("want forbidden got %v", err)
	}
	badTok := adminauth.WithIncoming(context.Background(), "wrong", 1, adminauth.RoleAdmin)
	if _, err := svc.QueryLogs(badTok, &logpb.QueryLogsReq{}); errno.CodeOf(err) != errno.Unauthorized {
		t.Fatalf("want unauthorized got %v", err)
	}
	store.queryErr = errors.New("db down")
	if _, err := svc.QueryLogs(adminCtx(), &logpb.QueryLogsReq{}); errno.CodeOf(err) != errno.InternalError {
		t.Fatalf("want internal got %v", errno.CodeOf(err))
	}
	store.queryErr = nil
	if _, err := svc.QueryLogs(adminCtx(), &logpb.QueryLogsReq{From: 2000, To: 1000}); errno.CodeOf(err) != errno.InvalidParam {
		t.Fatalf("want invalid range got %v", errno.CodeOf(err))
	}
	resp, err := svc.QueryLogs(adminCtx(), &logpb.QueryLogsReq{Page: 1, PageSize: 999})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if resp.Total != 0 || store.filters[len(store.filters)-1].PageSize != 200 {
		t.Fatalf("filter=%+v", store.filters[len(store.filters)-1])
	}
	if _, err := svc.WriteBatch(adminCtx(), &logpb.WriteBatchReq{Events: []*logpb.LogItem{{}}}); errno.CodeOf(err) != errno.InvalidParam {
		t.Fatalf("want invalid item got %v", errno.CodeOf(err))
	}
	wb, err := svc.WriteBatch(adminCtx(), &logpb.WriteBatchReq{Events: []*logpb.LogItem{{EventType: "log.info", Level: "info"}}})
	if err != nil || wb.Written != 1 {
		t.Fatalf("write: %v %+v", err, wb)
	}
}

func TestWriteBatchLimit(t *testing.T) {
	store := &fakeStore{}
	svc := newSvc(t, store)
	events := make([]*logpb.LogItem, 1001)
	for i := range events {
		events[i] = &logpb.LogItem{EventType: "log.info", Level: "info"}
	}
	if _, err := svc.WriteBatch(adminCtx(), &logpb.WriteBatchReq{Events: events}); errno.CodeOf(err) != errno.InvalidParam {
		t.Fatalf("oversized WriteBatch code=%v want InvalidParam", errno.CodeOf(err))
	}
}

// TestConsumeRawBufferBoundedUnderPersistentStoreFailure is the regression
// test for AUX-001: with the DB failing, the buffer must stop growing at the
// configured hard cap and count dropped events.
func TestConsumeRawBufferBoundedUnderPersistentStoreFailure(t *testing.T) {
	store := &fakeStore{insertErr: errors.New("db down")}
	svc := newSvc(t, store, func(o *logic.Options) {
		o.BatchSize = 2
		o.MaxBufferRows = 4
		o.Dedup = &fakeDedup{}
	})
	for i := 0; i < 20; i++ {
		raw := `{"eventId":"e` + strconv.Itoa(i) + `","eventType":"log.info","detail":{"msg":"x"}}`
		_ = svc.ConsumeRaw(context.Background(), []byte(raw))
		if svc.BufferLen() > 4 {
			t.Fatalf("buffer grew past cap: %d", svc.BufferLen())
		}
	}
	if svc.BufferLen() != 4 {
		t.Fatalf("buffer=%d want cap 4", svc.BufferLen())
	}
	if svc.Dropped() != 16 {
		t.Fatalf("dropped=%d want 16", svc.Dropped())
	}
	// After recovery the buffered rows persist and dedup markers are written.
	store.mu.Lock()
	store.insertErr = nil
	store.mu.Unlock()
	for svc.BufferLen() > 0 {
		if err := svc.Flush(context.Background()); err != nil {
			t.Fatalf("flush after recovery: %v", err)
		}
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.rows) != 4 {
		t.Fatalf("persisted rows=%d want 4", len(store.rows))
	}
}

// TestConsumeRawRedeliveryRetriesPersistAndDedupAfterSuccess guards the
// ordering fix: an event still buffered after a failed flush is retried on
// redelivery instead of being acknowledged, and dedup is only marked after
// the insert succeeds.
func TestConsumeRawRedeliveryRetriesPersistAndDedupAfterSuccess(t *testing.T) {
	store := &fakeStore{insertErr: errors.New("db down")}
	dedup := &fakeDedup{}
	svc := newSvc(t, store, func(o *logic.Options) {
		o.BatchSize = 1
		o.Dedup = dedup
	})
	raw := []byte(`{"eventId":"e-retry","eventType":"log.info"}`)
	if err := svc.ConsumeRaw(context.Background(), raw); err == nil {
		t.Fatal("expected flush error while store down")
	}
	if seen, _ := dedup.Seen(context.Background(), "im:consumed:e-retry"); seen {
		t.Fatal("dedup marked before successful insert")
	}
	if svc.BufferLen() != 1 {
		t.Fatalf("buffer=%d want 1", svc.BufferLen())
	}
	store.mu.Lock()
	store.insertErr = nil
	store.mu.Unlock()
	if err := svc.ConsumeRaw(context.Background(), raw); err != nil {
		t.Fatalf("redelivery should persist buffered event: %v", err)
	}
	if svc.BufferLen() != 0 || len(store.rows) != 1 {
		t.Fatalf("buffer=%d rows=%d want 0/1", svc.BufferLen(), len(store.rows))
	}
	seen, _ := dedup.Seen(context.Background(), "im:consumed:e-retry")
	if !seen {
		t.Fatal("dedup not marked after successful insert")
	}
	if err := svc.ConsumeRaw(context.Background(), raw); err != nil || len(store.rows) != 1 {
		t.Fatalf("duplicate after success: err=%v rows=%d", err, len(store.rows))
	}
}

func TestStatsErrorRateAndCleanup(t *testing.T) {
	store := &fakeStore{deleted: 1000}
	svc := newSvc(t, store)
	if _, err := svc.StatsErrorRate(adminCtx(), &logpb.StatsErrorRateReq{From: 0}); errno.CodeOf(err) != errno.InvalidParam {
		t.Fatalf("want invalid got %v", errno.CodeOf(err))
	}
	if _, err := svc.StatsErrorRate(adminCtx(), &logpb.StatsErrorRateReq{From: 1, To: 1 + 40*24*3600*1000}); errno.CodeOf(err) != errno.InvalidParam {
		t.Fatalf("too large range want invalid got %v", errno.CodeOf(err))
	}
	resp, err := svc.StatsErrorRate(adminCtx(), &logpb.StatsErrorRateReq{From: 1, To: 1000})
	if err != nil || len(resp.Items) != 1 || resp.Items[0].Errors != 1 {
		t.Fatalf("errRate: %v %+v", err, resp)
	}
	n, err := svc.Cleanup(context.Background(), 30)
	if err != nil || n != 10000 {
		t.Fatalf("cleanup=%d err=%v want 10000 (bounded to 10 loops)", n, err)
	}
	store.delErr = errors.New("boom")
	if _, err := svc.Cleanup(context.Background(), 0); err == nil {
		t.Fatal("want cleanup error")
	}
}
