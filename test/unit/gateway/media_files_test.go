package gateway_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	filepb "fim/app/file/rpc/pb"
	"fim/app/gateway/config"
	"fim/app/gateway/server"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/ratelimit"
	"fim/pkg/wsproto"
	"fim/test/helpers/fakes"

	"log/slog"
)

type fakeFileClient struct {
	mu         sync.Mutex
	metas      map[int64]*filepb.FileMeta
	metaErr    error
	metaReqs   []int64
	uploadResp *filepb.UploadResp
	uploadErr  error
	lastMeta   *filepb.UploadMeta
	uploaded   []byte
	chunkSize  int
	getResp    *filepb.GetFileResp
	getErr     error
	getReq     *filepb.GetFileReq
	delReq     *filepb.DeleteFileReq
	delErr     error
}

func (f *fakeFileClient) Upload(_ context.Context, meta *filepb.UploadMeta, r io.Reader, chunkSize int) (*filepb.UploadResp, error) {
	data, err := io.ReadAll(r)
	f.mu.Lock()
	f.lastMeta = meta
	f.uploaded = data
	f.chunkSize = chunkSize
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if f.uploadErr != nil {
		return nil, f.uploadErr
	}
	if f.uploadResp != nil {
		return f.uploadResp, nil
	}
	return &filepb.UploadResp{FileID: 42, Name: meta.Filename, Size: int64(len(data)), Mime: meta.DeclaredMime,
		Category: meta.Category, URL: "https://oss.test/signed", ExpiresAt: 1700000600000}, nil
}

func (f *fakeFileClient) GetFile(_ context.Context, req *filepb.GetFileReq) (*filepb.GetFileResp, error) {
	f.mu.Lock()
	f.getReq = req
	f.mu.Unlock()
	if f.getErr != nil {
		return nil, f.getErr
	}
	if f.getResp != nil {
		return f.getResp, nil
	}
	return &filepb.GetFileResp{FileID: req.FileID, Name: "a.png", Size: 10, Mime: "image/png",
		Category: 1, UploaderID: 7, URL: "https://oss.test/url", ExpiresAt: 1700000600000}, nil
}

func (f *fakeFileClient) GetFileMeta(_ context.Context, req *filepb.GetFileMetaReq) (*filepb.GetFileMetaResp, error) {
	f.mu.Lock()
	f.metaReqs = append(f.metaReqs, req.FileID)
	meta := f.metas[req.FileID]
	err := f.metaErr
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if meta == nil {
		return nil, errno.New(errno.FileNotFound, "")
	}
	return &filepb.GetFileMetaResp{Meta: meta}, nil
}

func (f *fakeFileClient) DeleteFile(_ context.Context, req *filepb.DeleteFileReq) (*filepb.DeleteFileResp, error) {
	f.mu.Lock()
	f.delReq = req
	f.mu.Unlock()
	if f.delErr != nil {
		return nil, f.delErr
	}
	return &filepb.DeleteFileResp{}, nil
}

func (f *fakeFileClient) GetFiles(_ context.Context, _ *filepb.GetFilesReq) (*filepb.GetFilesResp, error) {
	return &filepb.GetFilesResp{}, nil
}

type fakeCallSignaler struct {
	mu     sync.Mutex
	frame  *wsproto.Frame
	userID int64
	device string
	out    [][]byte
}

func (f *fakeCallSignaler) HandleFrame(_ context.Context, userID int64, deviceID string, frame *wsproto.Frame) [][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.userID, f.device, f.frame = userID, deviceID, frame
	return f.out
}

func newMediaGW(t *testing.T, mutate func(*config.Config), file server.FileClient, signaler server.CallSignaler) (*gwHarness, *fakeConvClient) {
	t.Helper()
	mr := newMiniredis(t)
	rdb := newRedisClient(t, mr)
	cfg := testGatewayConfig()
	cfg.File = config.FileConfig{MaxSize: 1024, ChunkSize: 16, UploadTimeout: 5 * time.Second}
	cfg.Voice = config.VoiceConfig{MaxDuration: 10}
	cfg.Call = config.CallConfig{
		RingTimeout: 30 * time.Second, StateTTL: time.Minute, MaxDuration: time.Hour,
		SweepInterval: 5 * time.Second, TurnURLs: []string{"stun:turn.test:3478", "turn:turn.test:3478"},
		TurnCredentialTTL: 10 * time.Minute, TurnSecret: "top-secret-turn-key",
	}
	cfg.RateLimit.UploadUser = ratelimit.Rule{Limit: 100, Window: time.Minute}
	if mutate != nil {
		mutate(&cfg)
	}
	key := testKey(t)
	auth := &fakes.GatewayAuth{}
	users := &fakes.GatewayUsers{}
	conv := &fakeConvClient{}
	app, err := server.New(server.Options{
		Config: cfg, Redis: rdb, Auth: auth, Users: users, Conv: conv, File: file, Call: signaler,
		PublicKey: &key.PublicKey,
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	return &gwHarness{t: t, app: app, auth: auth, users: users, mr: mr, rdb: rdb, key: key}, conv
}

func multipartBody(t *testing.T, parts []struct {
	name, filename, contentType string
	data                        []byte
}) (*bytes.Buffer, string) {
	t.Helper()
	buf := &bytes.Buffer{}
	mw := multipart.NewWriter(buf)
	for _, p := range parts {
		if p.filename != "" {
			h := make(map[string][]string)
			h["Content-Disposition"] = []string{fmt.Sprintf(`form-data; name=%q; filename=%q`, p.name, p.filename)}
			h["Content-Type"] = []string{p.contentType}
			part, err := mw.CreatePart(h)
			if err != nil {
				t.Fatalf("create part: %v", err)
			}
			_, _ = part.Write(p.data)
		} else {
			if err := mw.WriteField(p.name, string(p.data)); err != nil {
				t.Fatalf("write field: %v", err)
			}
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}
	return buf, mw.FormDataContentType()
}

func (h *gwHarness) uploadDo(t *testing.T, body *bytes.Buffer, contentType string, setup func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/files/upload", body)
	req.Header.Set("Content-Type", contentType)
	if setup != nil {
		setup(req)
	}
	rec := httptest.NewRecorder()
	h.app.Handler().ServeHTTP(rec, req)
	return rec
}

type mpPart = struct {
	name, filename, contentType string
	data                        []byte
}

func (h *gwHarness) expectUpload(t *testing.T, auth func(*http.Request), parts []mpPart, code errno.Code, what string) envelope {
	t.Helper()
	body, ct := multipartBody(t, parts)
	env := parseEnv(t, h.uploadDo(t, body, ct, auth))
	ck(t, env.Code == int(code), "%s: %+v", what, env)
	return env
}

func TestGatewayUploadFileREST(t *testing.T) {
	file := &fakeFileClient{metas: map[int64]*filepb.FileMeta{}}
	h, _ := newMediaGW(t, nil, file, nil)
	auth := h.authed(t, 7, 77)

	// happy path: field category precedes file
	env := h.expectUpload(t, auth, []mpPart{
		{name: "category", data: []byte("1")},
		{name: "file", filename: "a.png", contentType: "image/png", data: bytes.Repeat([]byte("a"), 40)},
	}, 0, "upload")
	var resp map[string]any
	decodeData(t, env, &resp)
	ck(t, all(resp["fileId"].(float64) == 42, resp["name"] == "a.png", resp["size"].(float64) == 40,
		resp["url"] == "https://oss.test/signed"), "upload data: %+v", resp)
	ck(t, all(file.lastMeta != nil, file.lastMeta.UploaderID == 7, file.lastMeta.Category == 1,
		file.lastMeta.Filename == "a.png"), "upload meta: %+v", file.lastMeta)
	ck(t, all(string(file.uploaded) == strings.Repeat("a", 40), file.chunkSize == 16), "upload body/chunk")

	// Videos may exceed MaxSize up to VideoMaxSize; the gateway body limit
	// follows the larger ceiling.
	videoFile := &fakeFileClient{metas: map[int64]*filepb.FileMeta{}}
	hVideo, _ := newMediaGW(t, func(c *config.Config) { c.File.VideoMaxSize = 4096 }, videoFile, nil)
	authVideo := hVideo.authed(t, 7, 77)
	hVideo.expectUpload(t, authVideo, []mpPart{
		{name: "category", data: []byte("4")},
		{name: "file", filename: "clip.mp4", contentType: "video/mp4", data: bytes.Repeat([]byte("v"), 2048)},
	}, 0, "video upload within videoMaxSize")
	ck(t, videoFile.lastMeta != nil && videoFile.lastMeta.Category == 4, "video upload meta: %+v", videoFile.lastMeta)

	// category via query, no field needed
	body, ct := multipartBody(t, []mpPart{{name: "file", filename: "b.png", contentType: "image/png", data: []byte("xyz")}})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/files/upload?category=5", body)
	req.Header.Set("Content-Type", ct)
	auth(req)
	rec := httptest.NewRecorder()
	h.app.Handler().ServeHTTP(rec, req)
	ck(t, parseEnv(t, rec).Code == 0, "query category upload: %s", rec.Body.String())
	ck(t, file.lastMeta.Category == 5, "query category meta: %+v", file.lastMeta)

	// validation and error mapping
	h.expectUpload(t, auth, []mpPart{
		{name: "file", filename: "a.png", contentType: "image/png", data: []byte("x")},
		{name: "category", data: []byte("1")},
	}, errno.InvalidParam, "file before category")
	h.expectUpload(t, auth, []mpPart{{name: "category", data: []byte("9")}}, errno.InvalidParam, "bad category")
	h.expectUpload(t, auth, []mpPart{{name: "category", data: []byte("1")}}, errno.InvalidParam, "missing file")
	env = parseEnv(t, h.do(http.MethodPost, "/api/v1/files/upload", map[string]any{}, auth))
	ck(t, env.Code == int(errno.InvalidParam), "non multipart: %+v", env)
	h.expectUpload(t, auth, []mpPart{
		{name: "category", data: []byte("1")},
		{name: "file", filename: "big.png", contentType: "image/png", data: bytes.Repeat([]byte("x"), 70*1024)},
	}, errno.PayloadTooLarge, "upload body too large")
	file.uploadErr = errno.New(errno.FileTooLarge, "too big")
	h.expectUpload(t, auth, []mpPart{
		{name: "category", data: []byte("1")},
		{name: "file", filename: "a.png", contentType: "image/png", data: []byte("x")},
	}, errno.FileTooLarge, "upload rpc err")
	file.uploadErr = nil

	hNil, _ := newMediaGW(t, nil, nil, nil)
	hNil.expectUpload(t, hNil.authed(t, 7, 78), []mpPart{
		{name: "category", data: []byte("1")},
		{name: "file", filename: "a.png", contentType: "image/png", data: []byte("x")},
	}, errno.InternalError, "nil file upload")
}

func TestGatewayUploadRateLimitAndGetDeleteFile(t *testing.T) {
	file := &fakeFileClient{metas: map[int64]*filepb.FileMeta{}}
	h, _ := newMediaGW(t, func(c *config.Config) {
		c.RateLimit.UploadUser = ratelimit.Rule{Limit: 1, Window: time.Minute}
	}, file, nil)
	auth := h.authed(t, 7, 77)
	parts := []mpPart{
		{name: "category", data: []byte("1")},
		{name: "file", filename: "a.png", contentType: "image/png", data: []byte("x")},
	}
	h.expectUpload(t, auth, parts, 0, "first upload")
	h.expectUpload(t, h.authed(t, 7, 77), parts, errno.RateLimited, "rate limited upload")

	// GET
	env := parseEnv(t, h.do(http.MethodGet, "/api/v1/files/42", nil, auth))
	ck(t, env.Code == 0, "get file: %+v", env)
	var data map[string]any
	decodeData(t, env, &data)
	ck(t, all(data["fileId"].(float64) == 42, data["uploaderId"].(float64) == 7,
		data["url"] == "https://oss.test/url", data["expiresAt"].(float64) == 1700000600000), "get file data: %+v", data)
	ck(t, all(file.getReq.UserID == 7, file.getReq.FileID == 42), "get file req: %+v", file.getReq)
	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/files/42?download=1", nil, auth))
	ck(t, env.Code == 0, "get download file: %+v", env)
	ck(t, all(file.getReq.UserID == 7, file.getReq.FileID == 42, file.getReq.Download), "get download req: %+v", file.getReq)
	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/files/abc", nil, auth))
	ck(t, env.Code == int(errno.InvalidParam), "bad id get: %+v", env)
	file.getErr = errno.New(errno.FileNotFound, "")
	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/files/42", nil, auth))
	ck(t, env.Code == int(errno.FileNotFound), "get not found: %+v", env)
	file.getErr = nil

	// DELETE
	env = parseEnv(t, h.do(http.MethodDelete, "/api/v1/files/42", nil, auth))
	ck(t, env.Code == 0, "delete file: %+v", env)
	ck(t, all(file.delReq != nil, file.delReq.UserID == 7, file.delReq.FileID == 42), "delete req: %+v", file.delReq)
	decodeData(t, env, &data)
	ck(t, data["fileId"].(float64) == 42, "delete data: %+v", data)
	file.delErr = errno.New(errno.Forbidden, "文件已被引用，无法删除")
	env = parseEnv(t, h.do(http.MethodDelete, "/api/v1/files/42", nil, auth))
	ck(t, env.Code == int(errno.Forbidden), "delete referenced: %+v", env)
	env = parseEnv(t, h.do(http.MethodDelete, "/api/v1/files/abc", nil, auth))
	ck(t, env.Code == int(errno.InvalidParam), "bad id delete: %+v", env)

	// nil file service get/delete
	hNil, _ := newMediaGW(t, nil, nil, nil)
	authNil := hNil.authed(t, 7, 78)
	env = parseEnv(t, hNil.do(http.MethodGet, "/api/v1/files/1", nil, authNil))
	ck(t, env.Code == int(errno.InternalError), "nil file get: %+v", env)
	env = parseEnv(t, hNil.do(http.MethodDelete, "/api/v1/files/1", nil, authNil))
	ck(t, env.Code == int(errno.InternalError), "nil file delete: %+v", env)
}

func TestGatewayFileDownloadProxy(t *testing.T) {
	pdfBytes := []byte("%PDF-1.7\nquarterly report")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/object" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(pdfBytes)))
		_, _ = w.Write(pdfBytes)
	}))
	defer upstream.Close()

	file := &fakeFileClient{getResp: &filepb.GetFileResp{
		FileID: 42, Name: "季度报告.pdf", Size: int64(len(pdfBytes)), Mime: "application/pdf",
		URL: upstream.URL + "/object",
	}}
	h, _ := newMediaGW(t, nil, file, nil)
	auth := h.authed(t, 7, 77)
	rec := h.do(http.MethodGet, "/api/v1/files/42/download", nil, auth)
	ck(t, rec.Code == http.StatusOK, "download status: %d", rec.Code)
	ck(t, bytes.Equal(rec.Body.Bytes(), pdfBytes), "download bytes mismatch")
	ck(t, rec.Header().Get("Content-Type") == "application/pdf", "content-type: %q", rec.Header().Get("Content-Type"))
	wantCD := mime.FormatMediaType("attachment", map[string]string{"filename": "季度报告.pdf"})
	ck(t, rec.Header().Get("Content-Disposition") == wantCD, "content-disposition: %q want %q",
		rec.Header().Get("Content-Disposition"), wantCD)
	ck(t, rec.Header().Get("X-Content-Type-Options") == "nosniff", "nosniff header")
	ck(t, all(file.getReq.UserID == 7, file.getReq.FileID == 42, file.getReq.Download), "download req: %+v", file.getReq)

	// Bad id and RPC failure keep the unified JSON envelope.
	env := parseEnv(t, h.do(http.MethodGet, "/api/v1/files/abc/download", nil, auth))
	ck(t, env.Code == int(errno.InvalidParam), "bad id: %+v", env)
	file.getErr = errno.New(errno.FileNotFound, "")
	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/files/42/download", nil, auth))
	ck(t, env.Code == int(errno.FileNotFound), "rpc not found: %+v", env)

	// Empty or failing upstream URL is reported as an internal error before streaming.
	file.getErr = nil
	file.getResp.URL = upstream.URL + "/missing"
	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/files/42/download", nil, auth))
	ck(t, env.Code == int(errno.InternalError), "upstream error: %+v", env)
	file.getResp.URL = ""
	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/files/42/download", nil, auth))
	ck(t, env.Code == int(errno.InternalError), "empty url: %+v", env)

	hNil, _ := newMediaGW(t, nil, nil, nil)
	env = parseEnv(t, hNil.do(http.MethodGet, "/api/v1/files/1/download", nil, hNil.authed(t, 7, 78)))
	ck(t, env.Code == int(errno.InternalError), "nil file download: %+v", env)
}

func TestGatewayGetUserAvatar(t *testing.T) {
	file := &fakeFileClient{metas: map[int64]*filepb.FileMeta{}}
	h, _ := newMediaGW(t, nil, file, nil)
	auth := h.authed(t, 7, 77)
	h.users.GetResp = &userpb.GetUserResp{User: &userpb.UserDTO{UserID: 8, Account: "bob", AvatarFileID: 42}}
	file.getResp = &filepb.GetFileResp{FileID: 42, UploaderID: 8, Category: 1, URL: "https://oss.test/avatar", ExpiresAt: 1700000600000}

	env := parseEnv(t, h.do(http.MethodGet, "/api/v1/users/8/avatar", nil, auth))
	ck(t, env.Code == 0, "avatar ok: %+v", env)
	var data map[string]any
	decodeData(t, env, &data)
	ck(t, all(data["fileId"].(float64) == 42, data["url"] == "https://oss.test/avatar",
		data["expiresAt"].(float64) == 1700000600000), "avatar data: %+v", data)
	ck(t, all(file.getReq != nil && file.getReq.UserID == 8 && file.getReq.FileID == 42), "avatar file req: %+v", file.getReq)

	// The avatar file must belong to the target user and be an image.
	file.getResp = &filepb.GetFileResp{FileID: 42, UploaderID: 99, Category: 1, URL: "https://oss.test/x"}
	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/users/8/avatar", nil, auth))
	ck(t, env.Code == int(errno.FileNotFound), "avatar uploader mismatch: %+v", env)
	file.getResp = &filepb.GetFileResp{FileID: 42, UploaderID: 8, Category: 2, URL: "https://oss.test/x"}
	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/users/8/avatar", nil, auth))
	ck(t, env.Code == int(errno.FileNotFound), "avatar category mismatch: %+v", env)

	// No avatar configured returns an empty view and does not call the file service.
	h.users.GetResp = &userpb.GetUserResp{User: &userpb.UserDTO{UserID: 8, Account: "bob"}}
	file.getReq = nil
	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/users/8/avatar", nil, auth))
	ck(t, env.Code == 0, "no avatar: %+v", env)
	decodeData(t, env, &data)
	ck(t, all(data["fileId"].(float64) == 0, data["url"] == ""), "no avatar data: %+v", data)
	ck(t, file.getReq == nil, "no avatar should skip file rpc: %+v", file.getReq)

	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/users/abc/avatar", nil, auth))
	ck(t, env.Code == int(errno.InvalidParam), "bad avatar id: %+v", env)
	h.users.GetResp = &userpb.GetUserResp{User: &userpb.UserDTO{UserID: 8, AvatarFileID: 42}}
	file.getResp = &filepb.GetFileResp{FileID: 42, UploaderID: 8, Category: 1, URL: "https://oss.test/avatar"}
	hNil, _ := newMediaGW(t, nil, nil, nil)
	hNil.users.GetResp = h.users.GetResp
	env = parseEnv(t, hNil.do(http.MethodGet, "/api/v1/users/8/avatar", nil, hNil.authed(t, 7, 78)))
	ck(t, env.Code == int(errno.InternalError), "nil file avatar: %+v", env)
}

func richFileMetas() map[int64]*filepb.FileMeta {
	return map[int64]*filepb.FileMeta{
		10: {ID: 10, UploaderID: 7, Name: "trusted.png", Size: 99, Mime: "image/png", Category: 1, Status: 0},
		11: {ID: 11, UploaderID: 8, Name: "other.png", Size: 99, Mime: "image/png", Category: 1, Status: 0},
		12: {ID: 12, UploaderID: 7, Name: "deleted.png", Size: 99, Mime: "image/png", Category: 1, Status: 1},
		13: {ID: 13, UploaderID: 7, Name: "voice.webm", Size: 5, Mime: "audio/webm", Category: 3, Status: 0},
		14: {ID: 14, UploaderID: 7, Name: "video.mp4", Size: 500, Mime: "video/mp4", Category: 4, Status: 0},
		15: {ID: 15, UploaderID: 7, Name: "doc.pdf", Size: 30, Mime: "application/pdf", Category: 2, Status: 0},
		16: {ID: 16, UploaderID: 7, Name: "poster.png", Size: 50, Mime: "image/png", Category: 1, Status: 0},
	}
}

func TestGatewayMediaGuardREST(t *testing.T) {
	file := &fakeFileClient{metas: richFileMetas()}
	h, conv := newMediaGW(t, nil, file, nil)
	auth := h.authed(t, 7, 77)
	send := func(msgType int32, content any) envelope {
		t.Helper()
		return parseEnv(t, h.do(http.MethodPost, "/api/v1/conversations/5/messages", map[string]any{
			"clientMsgId": "m1", "msgType": msgType, "content": content,
		}, auth))
	}
	// image success + rewrite
	env := send(2, map[string]any{"fileId": 10, "width": 100, "height": 50})
	ck(t, env.Code == 0, "image send: %+v", env)
	var got map[string]any
	_ = json.Unmarshal(conv.lastSend.Content, &got)
	ck(t, all(got["fileId"].(float64) == 10, got["name"] == "trusted.png", got["size"].(float64) == 99,
		got["mime"] == "image/png", got["width"].(float64) == 100, got["height"].(float64) == 50),
		"image rewritten: %s", conv.lastSend.Content)
	// file: unknown field rejected, then success
	env = send(3, map[string]any{"fileId": 15, "extra": "ignored"})
	ck(t, env.Code == int(errno.InvalidParam), "unknown field: %+v", env)
	env = send(3, map[string]any{"fileId": 15})
	ck(t, env.Code == 0, "file send: %+v", env)
	got = nil
	_ = json.Unmarshal(conv.lastSend.Content, &got)
	ck(t, all(got["name"] == "doc.pdf", got["size"].(float64) == 30, got["mime"] == "application/pdf"), "file rewritten")
	// voice success
	env = send(4, map[string]any{"fileId": 13, "duration": 10})
	ck(t, env.Code == 0, "voice send: %+v", env)
	got = nil
	_ = json.Unmarshal(conv.lastSend.Content, &got)
	ck(t, all(got["duration"].(float64) == 10, got["name"] == "voice.webm"), "voice rewritten")
	// video success with poster
	env = send(5, map[string]any{"fileId": 14, "duration": 30, "width": 640, "height": 480, "posterFileId": 16})
	ck(t, env.Code == 0, "video send: %+v", env)
	got = nil
	_ = json.Unmarshal(conv.lastSend.Content, &got)
	ck(t, all(got["posterFileId"].(float64) == 16, got["duration"].(float64) == 30, got["width"].(float64) == 640), "video rewritten")

	badCases := []struct {
		name    string
		msgType int32
		content any
		code    errno.Code
	}{
		{"text passthrough", 1, map[string]any{"text": "hello"}, 0},
		{"msgType 6", 6, map[string]any{"text": "x"}, errno.InvalidParam},
		{"msgType 7", 7, map[string]any{"text": "x"}, errno.InvalidParam},
		{"msgType 8", 8, map[string]any{"callId": "c"}, errno.InvalidParam},
		{"msgType 9", 9, map[string]any{}, errno.InvalidParam},
		{"missing fileId", 2, map[string]any{"width": 1}, errno.InvalidParam},
		{"negative width", 2, map[string]any{"fileId": 10, "width": -1}, errno.InvalidParam},
		{"image duration", 2, map[string]any{"fileId": 10, "duration": 1}, errno.InvalidParam},
		{"image poster", 2, map[string]any{"fileId": 10, "posterFileId": 16}, errno.InvalidParam},
		{"file extras", 3, map[string]any{"fileId": 15, "width": 10}, errno.InvalidParam},
		{"file duration", 3, map[string]any{"fileId": 15, "duration": 1}, errno.InvalidParam},
		{"voice zero duration", 4, map[string]any{"fileId": 13}, errno.InvalidParam},
		{"voice too long", 4, map[string]any{"fileId": 13, "duration": 11}, errno.InvalidParam},
		{"voice width", 4, map[string]any{"fileId": 13, "duration": 2, "width": 1}, errno.InvalidParam},
		{"other user's file", 2, map[string]any{"fileId": 11}, errno.FileNotFound},
		{"deleted file", 2, map[string]any{"fileId": 12}, errno.FileNotFound},
		{"unknown file", 2, map[string]any{"fileId": 999}, errno.FileNotFound},
		{"category mismatch", 2, map[string]any{"fileId": 15}, errno.InvalidParam},
		{"voice mismatch", 4, map[string]any{"fileId": 14, "duration": 1}, errno.InvalidParam},
		{"video poster wrong category", 5, map[string]any{"fileId": 14, "posterFileId": 15}, errno.InvalidParam},
		{"video poster missing", 5, map[string]any{"fileId": 14, "posterFileId": 999}, errno.InvalidParam},
		{"video poster other", 5, map[string]any{"fileId": 14, "posterFileId": 11}, errno.InvalidParam},
	}
	for _, tc := range badCases {
		env = send(tc.msgType, tc.content)
		ck(t, env.Code == int(tc.code), "%s: code=%d want=%d (%+v)", tc.name, env.Code, tc.code, env)
	}
	checkGuardEdgeCases(t, h, send)
}

func checkGuardEdgeCases(t *testing.T, h *gwHarness, send func(int32, any) envelope) {
	auth := h.authed(t, 7, 77)
	env := parseEnv(t, h.do(http.MethodPost, "/api/v1/conversations/5/messages", map[string]any{
		"clientMsgId": "m1", "msgType": 2,
	}, auth))
	ck(t, env.Code == int(errno.InvalidParam), "empty content: %+v", env)
	env = parseEnv(t, h.do(http.MethodPost, "/api/v1/conversations/5/messages", map[string]any{
		"clientMsgId": "m1", "msgType": 2, "content": "not-json",
	}, auth))
	ck(t, env.Code == int(errno.InvalidParam), "bad json content: %+v", env)
	env = parseEnv(t, h.do(http.MethodPost, "/api/v1/conversations/5/messages", `{"clientMsgId":"m1","msgType":2,"content":{"fileId":10}}`, auth))
	ck(t, env.Code == 0, "valid json wrapper: %+v", env)
	hNil, _ := newMediaGW(t, nil, nil, nil)
	envNil := parseEnv(t, hNil.do(http.MethodPost, "/api/v1/conversations/5/messages", map[string]any{
		"clientMsgId": "m1", "msgType": 2, "content": map[string]any{"fileId": 10},
	}, hNil.authed(t, 7, 78)))
	ck(t, envNil.Code == int(errno.InternalError), "nil file guard: %+v", envNil)
	file := &fakeFileClient{metas: richFileMetas(), metaErr: errors.New("rpc down")}
	hErr, _ := newMediaGW(t, nil, file, nil)
	errEnv := parseEnv(t, hErr.do(http.MethodPost, "/api/v1/conversations/5/messages", map[string]any{
		"clientMsgId": "m1", "msgType": 2, "content": map[string]any{"fileId": 10},
	}, hErr.authed(t, 7, 77)))
	ck(t, errEnv.Code == int(errno.InternalError), "file rpc error: %+v", errEnv)
}

func TestGatewayMediaGuardWSAndCallFrame(t *testing.T) {
	file := &fakeFileClient{metas: richFileMetas()}
	signal := &fakeCallSignaler{out: [][]byte{[]byte(`{"cmd":"call.busy"}`)}}
	h, conv := newMediaGW(t, nil, file, signal)
	ctx := context.Background()

	mustOneFrame(t, h.app.HandleFrame(ctx, 7, "d1", wsFrame(t, wsproto.CmdMsgSend, "r1", map[string]any{
		"conversationId": 5, "clientMsgId": "c1", "msgType": 2,
		"content": map[string]any{"fileId": 10, "width": 20, "height": 30},
	})))
	if conv.lastSend == nil || conv.lastSend.MsgType != 2 {
		t.Fatalf("ws rich send not forwarded: %+v", conv.lastSend)
	}
	var got map[string]any
	_ = json.Unmarshal(conv.lastSend.Content, &got)
	if got["name"] != "trusted.png" || got["width"].(float64) != 20 {
		t.Fatalf("ws rewritten: %s", conv.lastSend.Content)
	}
	// forbidden msgType 8 over WS
	_, data := mustOneFrame(t, h.app.HandleFrame(ctx, 7, "d1", wsFrame(t, wsproto.CmdMsgSend, "r2", map[string]any{
		"conversationId": 5, "clientMsgId": "c2", "msgType": 8, "content": map[string]any{"callId": "x"},
	})))
	if data["code"].(float64) != float64(errno.InvalidParam) {
		t.Fatalf("ws msgType 8: %+v", data)
	}
	// other user's file over WS
	_, data = mustOneFrame(t, h.app.HandleFrame(ctx, 7, "d1", wsFrame(t, wsproto.CmdMsgSend, "r3", map[string]any{
		"conversationId": 5, "clientMsgId": "c3", "msgType": 2, "content": map[string]any{"fileId": 11},
	})))
	if data["code"].(float64) != float64(errno.FileNotFound) {
		t.Fatalf("ws other file: %+v", data)
	}

	// call frames are delegated to CallSignaler with caller identity
	frames := h.app.HandleFrame(ctx, 7, "d1", wsFrame(t, wsproto.CmdCallInvite, "r4", map[string]any{"callId": "c"}))
	if len(frames) != 1 || signal.userID != 7 || signal.device != "d1" || signal.frame.Cmd != wsproto.CmdCallInvite {
		t.Fatalf("call delegation: frames=%d signal=%+v", len(frames), signal)
	}
	for _, cmd := range []string{wsproto.CmdCallAccept, wsproto.CmdCallReject, wsproto.CmdCallCand, wsproto.CmdCallHangup} {
		signal.frame = nil
		_ = h.app.HandleFrame(ctx, 7, "d1", wsFrame(t, cmd, "r5", map[string]any{"callId": "c"}))
		if signal.frame == nil || signal.frame.Cmd != cmd {
			t.Fatalf("cmd %s not delegated", cmd)
		}
	}
	// nil signaler -> 80001 frame
	hNoCall, _ := newMediaGW(t, nil, file, nil)
	_, data = mustOneFrame(t, hNoCall.app.HandleFrame(ctx, 7, "d1", wsFrame(t, wsproto.CmdCallAccept, "r6", map[string]any{"callId": "c"})))
	if data["code"].(float64) != float64(errno.InternalError) {
		t.Fatalf("nil call: %+v", data)
	}
}

func TestGatewayCallICEEndpoint(t *testing.T) {
	h, _ := newMediaGW(t, nil, nil, nil)
	auth := h.authed(t, 7, 77)
	before := time.Now().Unix()
	env := parseEnv(t, h.do(http.MethodGet, "/api/v1/call/ice", nil, auth))
	if env.Code != 0 {
		t.Fatalf("ice: %+v", env)
	}
	var data struct {
		URLs       []string `json:"urls"`
		Username   string   `json:"username"`
		Credential string   `json:"credential"`
		TTL        int64    `json:"ttl"`
	}
	decodeData(t, env, &data)
	if len(data.URLs) != 2 || data.TTL != 600 {
		t.Fatalf("ice data: %+v", data)
	}
	var expire int64
	var uid int64
	if _, err := fmt.Sscanf(data.Username, "%d:%d", &expire, &uid); err != nil || uid != 7 {
		t.Fatalf("username format: %q err=%v", data.Username, err)
	}
	if expire < before+595 || expire > before+610 {
		t.Fatalf("expiry out of range: %d vs %d", expire, before)
	}
	mac := hmac.New(sha1.New, []byte("top-secret-turn-key"))
	mac.Write([]byte(data.Username))
	want := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if data.Credential != want {
		t.Fatalf("credential mismatch: got %q want %q", data.Credential, want)
	}
	if strings.Contains(data.Credential, "top-secret-turn-key") {
		t.Fatal("secret leaked into credential")
	}

	// each call regenerates (credential deterministic for same username but secret never returned)
	for _, mutate := range []func(*config.Config){
		func(c *config.Config) { c.Call.TurnSecret = "" },
		func(c *config.Config) { c.Call.TurnURLs = nil },
		func(c *config.Config) { c.Call.TurnCredentialTTL = 0 },
	} {
		hm, _ := newMediaGW(t, mutate, nil, nil)
		env := parseEnv(t, hm.do(http.MethodGet, "/api/v1/call/ice", nil, hm.authed(t, 7, 79)))
		if env.Code != int(errno.InternalError) {
			t.Fatalf("unconfigured ice: %+v", env)
		}
	}
}
