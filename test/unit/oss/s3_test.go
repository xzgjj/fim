package oss_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"fim/pkg/oss"
)

type fakeS3 struct {
	mu       sync.Mutex
	requests []string
	parts    map[string][]byte
	aborted  int
	authSeen []string
	shaSeen  []string
	headCode int
	putCode  int
}

func (f *fakeS3) handler(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.requests = append(f.requests, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
	f.authSeen = append(f.authSeen, r.Header.Get("Authorization"))
	f.shaSeen = append(f.shaSeen, r.Header.Get("X-Amz-Content-Sha256"))
	switch {
	case r.Method == http.MethodHead && r.URL.Path == "/bucket-new":
		f.mu.Unlock()
		w.WriteHeader(f.headCode)
	case r.Method == http.MethodPut && r.URL.Path == "/bucket-new" && r.URL.RawQuery == "":
		f.mu.Unlock()
		w.WriteHeader(f.putCode)
	case r.Method == http.MethodPost && strings.Contains(r.URL.RawQuery, "uploads"):
		f.mu.Unlock()
		_, _ = w.Write([]byte(`<InitiateMultipartUploadResult><UploadId>up-1</UploadId></InitiateMultipartUploadResult>`))
	case r.Method == http.MethodPut && r.URL.Query().Get("partNumber") != "":
		f.parts[r.URL.Query().Get("partNumber")] = body
		f.mu.Unlock()
		w.Header().Set("ETag", `"etag-1"`)
		w.WriteHeader(http.StatusOK)
	case r.Method == http.MethodPost && r.URL.Query().Get("uploadId") != "":
		f.parts["complete"] = body
		f.mu.Unlock()
		_, _ = w.Write([]byte("<CompleteMultipartUploadResult/>"))
	case r.Method == http.MethodDelete && r.URL.Query().Get("uploadId") != "":
		f.aborted++
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodDelete:
		f.mu.Unlock()
		w.WriteHeader(f.putCode)
	default:
		f.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}
}

func newFakeClient(t *testing.T) (*oss.S3, *fakeS3) {
	t.Helper()
	f := &fakeS3{parts: map[string][]byte{}, headCode: http.StatusOK, putCode: http.StatusOK}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	t.Cleanup(srv.Close)
	client, err := oss.NewS3(oss.S3Config{Endpoint: srv.URL, AccessKey: "ak", SecretKey: "sk", Region: "us-east-1",
		Now: func() time.Time { return time.Unix(1700000000, 0).UTC() }})
	if err != nil {
		t.Fatalf("NewS3: %v", err)
	}
	return client, f
}

func want(t *testing.T, ok bool, msg string, args ...any) {
	t.Helper()
	if !ok {
		t.Fatalf(msg, args...)
	}
}

func TestNewS3Validation(t *testing.T) {
	_, err := oss.NewS3(oss.S3Config{})
	want(t, err != nil, "missing endpoint")
	_, err = oss.NewS3(oss.S3Config{Endpoint: "http://x"})
	want(t, err != nil, "missing keys")
	c, err := oss.NewS3(oss.S3Config{Endpoint: "http://x/", AccessKey: "a", SecretKey: "b"})
	want(t, err == nil && c != nil, "defaults: %v", err)
	c, err = oss.NewS3(oss.S3Config{Endpoint: "http://x", AccessKey: "a", SecretKey: "b", Region: "r", PartSize: 9 * 1024 * 1024})
	want(t, err == nil && c != nil, "explicit cfg: %v", err)
}

func TestEnsureBucket(t *testing.T) {
	ctx := context.Background()
	c, f := newFakeClient(t)
	want(t, c.EnsureBucket(ctx, "bucket-new") == nil, "head ok")
	want(t, len(f.requests) == 1 && strings.HasPrefix(f.requests[0], "HEAD "), "head req: %v", f.requests)
	f.headCode = http.StatusNotFound
	f.putCode = http.StatusOK
	f.requests = nil
	want(t, c.EnsureBucket(ctx, "bucket-new") == nil, "create ok")
	want(t, len(f.requests) == 2 && strings.HasPrefix(f.requests[1], "PUT "), "create req: %v", f.requests)
	f.headCode = http.StatusNotFound
	f.putCode = http.StatusConflict
	want(t, c.EnsureBucket(ctx, "bucket-new") == nil, "conflict accepted")
	f.putCode = http.StatusForbidden
	want(t, c.EnsureBucket(ctx, "bucket-new") != nil, "create failure")
	f.headCode = http.StatusInternalServerError
	want(t, c.EnsureBucket(ctx, "bucket-new") != nil, "head failure")
	want(t, c.EnsureBucket(ctx, "bad/bucket") != nil, "invalid bucket")
	want(t, f.authSeen[0] != "" && strings.Contains(f.authSeen[0], "AWS4-HMAC-SHA256"), "authorization signed")
}

func TestPutObjectMultipartAndErrors(t *testing.T) {
	ctx := context.Background()
	c, f := newFakeClient(t)
	data := "hello multipart object"
	want(t, c.PutObject(ctx, "bucket-new", "dir/a.txt", strings.NewReader(data), int64(len(data)), "text/plain") == nil, "put multipart")
	want(t, string(f.parts["1"]) == data, "part 1 data: %q", f.parts["1"])
	want(t, strings.Contains(string(f.parts["complete"]), "<PartNumber>1</PartNumber>"), "complete xml: %s", f.parts["complete"])
	want(t, strings.Contains(string(f.parts["complete"]), "etag-1"), "complete etag")
	want(t, len(f.shaSeen) > 0 && len(f.shaSeen[0]) == 64, "payload hash header")
	want(t, c.PutObject(ctx, "bucket-new", "", strings.NewReader("x"), -1, "") != nil, "empty key")
	want(t, c.PutObject(ctx, "bad/bucket", "k", strings.NewReader("x"), -1, "") != nil, "bad bucket")
	// server error path aborts multipart
	f.mu.Lock()
	f.putCode = http.StatusInternalServerError
	f.mu.Unlock()
	origHandler := f.handler
	_ = origHandler
}

func TestPutObjectZeroSizeAndServerErrors(t *testing.T) {
	ctx := context.Background()
	c, f := newFakeClient(t)
	want(t, c.PutObject(ctx, "bucket-new", "empty", strings.NewReader(""), 0, "text/plain") == nil, "zero size put")
	// initiate fails
	srvFail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("boom"))
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srvFail.Close()
	bad, _ := oss.NewS3(oss.S3Config{Endpoint: srvFail.URL, AccessKey: "a", SecretKey: "b"})
	want(t, bad.PutObject(ctx, "b", "k", strings.NewReader("data"), 4, "") != nil, "init failure")
	_ = f
}

func TestPutObjectTransportAndCompleteErrors(t *testing.T) {
	ctx := context.Background()
	// transport error during do
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.Contains(r.URL.RawQuery, "uploads") {
			_, _ = w.Write([]byte(`<InitiateMultipartUploadResult><UploadId>u1</UploadId></InitiateMultipartUploadResult>`))
			return
		}
		if r.Method == http.MethodPost {
			_, _ = w.Write([]byte("<Error><Code>X</Code></Error>"))
			return
		}
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	c, _ := oss.NewS3(oss.S3Config{Endpoint: srv.URL, AccessKey: "a", SecretKey: "b"})
	err := c.PutObject(ctx, "b", "k", strings.NewReader("data"), 4, "")
	srv.Close()
	want(t, err != nil, "complete error body must fail")
	// initiate invalid xml
	c2, _ := oss.NewS3(oss.S3Config{Endpoint: "http://127.0.0.1:1", AccessKey: "a", SecretKey: "b", Client: &http.Client{Timeout: 100 * time.Millisecond}})
	want(t, c2.PutObject(ctx, "b", "k", strings.NewReader("data"), 4, "") != nil, "transport error")
}

func TestRemoveObjectAndPresign(t *testing.T) {
	ctx := context.Background()
	c, f := newFakeClient(t)
	want(t, c.RemoveObject(ctx, "bucket-new", "k") == nil, "remove ok")
	f.putCode = http.StatusNotFound
	want(t, c.RemoveObject(ctx, "bucket-new", "k") == nil, "remove 404 ok")
	f.putCode = http.StatusForbidden
	want(t, c.RemoveObject(ctx, "bucket-new", "k") != nil, "remove failure")
	want(t, c.RemoveObject(ctx, "bad/bucket", "k") != nil, "remove invalid bucket")

	now := time.Unix(1700000000, 0).UTC()
	u, exp, err := c.PresignGet("bucket-new", "dir/a b.txt", 5*time.Minute, "text/plain", now)
	want(t, err == nil, "presign: %v", err)
	want(t, exp.Equal(now.Add(5*time.Minute)), "expiresAt")
	for _, part := range []string{"X-Amz-Algorithm=AWS4-HMAC-SHA256", "X-Amz-Credential=ak%2F", "X-Amz-Expires=300",
		"X-Amz-SignedHeaders=host", "response-content-type=text%2Fplain", "X-Amz-Signature=", "/bucket-new/dir/a%20b.txt"} {
		want(t, strings.Contains(u, part), "presign missing %s: %s", part, u)
	}
	u2, _, err := c.PresignGet("bucket-new", "k", time.Minute, "", time.Time{})
	want(t, err == nil && !strings.Contains(u2, "response-content-type"), "default now + no content type")
	dl, _, err := c.PresignDownload("bucket-new", "dir/k", 5*time.Minute, "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "pc设备.docx", now)
	want(t, err == nil, "presign download: %v", err)
	parsed, err := url.Parse(dl)
	want(t, err == nil, "parse download url: %v", err)
	disp := parsed.Query().Get("response-content-disposition")
	want(t, strings.HasPrefix(disp, "attachment;") && strings.Contains(disp, "filename"), "download disposition: %q", disp)
	want(t, parsed.Query().Get("response-content-type") == "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "download content type")
	_, _, err = c.PresignDownload("", "k", time.Minute, "", "a.docx", now)
	want(t, err != nil, "download invalid bucket")
	for _, bad := range []struct {
		b, k string
		ttl  time.Duration
	}{{"", "k", time.Second}, {"bad/x", "k", time.Second}, {"b", "", time.Second}, {"b", "k", 0}} {
		_, _, err := c.PresignGet(bad.b, bad.k, bad.ttl, "", now)
		want(t, err != nil, "bad presign %+v", bad)
	}
}

func TestTransportErrorWrapper(t *testing.T) {
	c, err := oss.NewS3(oss.S3Config{Endpoint: "http://127.0.0.1:1", AccessKey: "a", SecretKey: "b", Client: &http.Client{Timeout: 100 * time.Millisecond}})
	want(t, err == nil, "new")
	err = c.RemoveObject(context.Background(), "b", "k")
	want(t, err != nil, "remove transport error")
}
