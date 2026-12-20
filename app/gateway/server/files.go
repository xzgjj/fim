package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	filepb "fim/app/file/rpc/pb"
	"fim/app/gateway/response"
	"fim/pkg/errno"
)

// handleUploadFile streams POST /api/v1/files/upload (multipart: category field
// must precede file part, or be supplied as ?category=) to the file service.
func (a *App) handleUploadFile(w http.ResponseWriter, r *http.Request) {
	caller, err := a.caller(r)
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	if a.file == nil {
		response.Write(w, r, nil, errno.New(errno.InternalError, "文件服务未接入"))
		return
	}
	if !a.limiter.Allow(r.Context(), "upload:user", strconv.FormatInt(caller.UserID, 10)) {
		response.Write(w, r, nil, errno.New(errno.RateLimited, ""))
		return
	}
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
		response.Write(w, r, nil, errno.New(errno.InvalidParam, "需要 multipart/form-data 请求"))
		return
	}
	mr, err := r.MultipartReader()
	if err != nil {
		response.Write(w, r, nil, errno.New(errno.InvalidParam, "multipart 解析失败"))
		return
	}
	category, hasCategory := parseCategory(r.URL.Query().Get("category"))
	timeout := a.cfg.File.UploadTimeout
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	uploadCtx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	a.consumeUploadParts(w, r, uploadCtx, mr, category, hasCategory, caller.UserID)
}

func (a *App) consumeUploadParts(w http.ResponseWriter, r *http.Request, ctx context.Context, mr *multipart.Reader, category int32, hasCategory bool, userID int64) {
	for {
		part, perr := mr.NextPart()
		if errors.Is(perr, io.EOF) {
			response.Write(w, r, nil, errno.New(errno.InvalidParam, "缺少 file 字段"))
			return
		}
		if perr != nil {
			response.Write(w, r, nil, multipartErr(perr))
			return
		}
		switch part.FormName() {
		case "category":
			if !hasCategory {
				var ok bool
				category, ok = readCategoryPart(w, r, part)
				if !ok {
					_ = part.Close()
					return
				}
				hasCategory = true
			}
			_ = part.Close()
		case "file":
			if !hasCategory {
				_ = part.Close()
				response.Write(w, r, nil, errno.New(errno.InvalidParam, "缺少 category 字段（须位于 file 之前）"))
				return
			}
			a.streamUpload(w, r, ctx, part, userID, category)
			_ = part.Close()
			return
		default:
			_ = part.Close()
		}
	}
}

func readCategoryPart(w http.ResponseWriter, r *http.Request, part *multipart.Part) (int32, bool) {
	raw, rerr := io.ReadAll(io.LimitReader(part, 16))
	if rerr != nil {
		response.Write(w, r, nil, multipartErr(rerr))
		return 0, false
	}
	category, ok := parseCategory(strings.TrimSpace(string(raw)))
	if !ok {
		response.Write(w, r, nil, errno.New(errno.InvalidParam, "文件分类无效"))
		return 0, false
	}
	return category, true
}

func (a *App) streamUpload(w http.ResponseWriter, r *http.Request, ctx context.Context, part *multipart.Part, userID int64, category int32) {
	meta := &filepb.UploadMeta{
		Filename: part.FileName(), DeclaredMime: part.Header.Get("Content-Type"),
		Category: category, UploaderID: userID,
	}
	chunkSize := a.cfg.File.ChunkSize
	if chunkSize <= 0 {
		chunkSize = 64 * 1024
	}
	resp, err := a.file.Upload(ctx, meta, part, chunkSize)
	if err != nil {
		a.writeRPCError(w, r, "file.Upload", err)
		return
	}
	response.Write(w, r, map[string]any{
		"fileId": resp.FileID, "name": resp.Name, "size": resp.Size,
		"mime": resp.Mime, "category": resp.Category,
		"url": resp.URL, "expiresAt": resp.ExpiresAt,
	}, nil)
}

func parseCategory(raw string) (int32, bool) {
	if raw == "" {
		return 0, false
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 1 || v > 5 {
		return 0, false
	}
	return int32(v), true
}

func multipartErr(err error) error {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		return errno.New(errno.PayloadTooLarge, "")
	}
	return errno.New(errno.InvalidParam, "上传请求体无效")
}

// handleGetFile serves GET /api/v1/files/{id}.
func (a *App) handleGetFile(w http.ResponseWriter, r *http.Request) {
	caller, err := a.caller(r)
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	if a.file == nil {
		response.Write(w, r, nil, errno.New(errno.InternalError, "文件服务未接入"))
		return
	}
	id, ok := pathIDOrWrite(w, r)
	if !ok {
		return
	}
	download := r.URL.Query().Get("download") == "1" || strings.EqualFold(r.URL.Query().Get("download"), "true")
	resp, rpcErr := a.file.GetFile(r.Context(), &filepb.GetFileReq{UserID: caller.UserID, FileID: id, Download: download})
	if a.rpcFailed(w, r, "file.GetFile", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{
		"fileId": resp.FileID, "name": resp.Name, "size": resp.Size,
		"mime": resp.Mime, "category": resp.Category, "uploaderId": resp.UploaderID,
		"url": resp.URL, "expiresAt": resp.ExpiresAt,
	}, nil)
}

// handleDownloadFile proxies GET /api/v1/files/{id}/download through the gateway
// so browsers receive the original filename/type via same-origin
// Content-Disposition instead of relying on cross-origin object storage headers.
func (a *App) handleDownloadFile(w http.ResponseWriter, r *http.Request) {
	caller, err := a.caller(r)
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	if a.file == nil {
		response.Write(w, r, nil, errno.New(errno.InternalError, "文件服务未接入"))
		return
	}
	id, ok := pathIDOrWrite(w, r)
	if !ok {
		return
	}
	meta, rpcErr := a.file.GetFile(r.Context(), &filepb.GetFileReq{UserID: caller.UserID, FileID: id, Download: true})
	if a.rpcFailed(w, r, "file.GetFile", rpcErr) {
		return
	}
	if meta == nil || strings.TrimSpace(meta.URL) == "" {
		response.Write(w, r, nil, a.internal(r, "file.Download", errors.New("file service returned empty download url")))
		return
	}
	if err := a.streamDownload(w, r, id, meta); err != nil {
		a.logger.Warn("gateway file download failed", slog.String("op", "file.Download"),
			slog.Int64("fileId", id), slog.Any("error", err))
		response.Write(w, r, nil, a.internal(r, "file.Download", err))
	}
}

// validateDownloadURL restricts proxied downloads to http(s) URLs whose host
// is explicitly allowlisted (defaults to loopback when unset), preventing
// SSRF via a poisoned object URL.
func (a *App) validateDownloadURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return fmt.Errorf("download url rejected: invalid scheme or host")
	}
	allowed := a.cfg.File.DownloadAllowedHosts
	if len(allowed) == 0 {
		allowed = []string{"127.0.0.1", "localhost", "::1"}
	}
	host := strings.ToLower(u.Hostname())
	for _, entry := range allowed {
		entry = strings.ToLower(strings.TrimSpace(entry))
		if entry == "" {
			continue
		}
		// Entry may be an exact host:port or a bare hostname.
		if entry == strings.ToLower(u.Host) || strings.Trim(entry, "[]") == host {
			return nil
		}
	}
	return fmt.Errorf("download url host %q not allowlisted", host)
}

func (a *App) downloadClient() *http.Client {
	timeout := a.cfg.File.DownloadTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	maxRedirects := a.cfg.File.DownloadMaxRedirects
	if maxRedirects <= 0 {
		maxRedirects = 3
	}
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return fmt.Errorf("too many redirects (%d)", len(via))
			}
			return a.validateDownloadURL(req.URL.String())
		},
	}
}

func (a *App) streamDownload(w http.ResponseWriter, r *http.Request, id int64, meta *filepb.GetFileResp) error {
	if err := a.validateDownloadURL(meta.URL); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, meta.URL, nil)
	if err != nil {
		return fmt.Errorf("build upstream request: %w", err)
	}
	upstream, err := a.downloadClient().Do(req)
	if err != nil {
		return fmt.Errorf("fetch upstream object: %w", err)
	}
	defer func() { _ = upstream.Body.Close() }()
	if upstream.StatusCode < http.StatusOK || upstream.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("upstream object status %d", upstream.StatusCode)
	}
	filename := strings.TrimSpace(meta.Name)
	if filename == "" {
		filename = fmt.Sprintf("file-%d", id)
	}
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": filename})
	if disposition == "" {
		disposition = fmt.Sprintf("attachment; filename=\"file-%d\"", id)
	}
	contentType := strings.TrimSpace(meta.Mime)
	if contentType == "" {
		contentType = upstream.Header.Get("Content-Type")
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	if upstream.ContentLength >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(upstream.ContentLength, 10))
	} else if meta.Size > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(meta.Size, 10))
	}
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, upstream.Body); err != nil {
		// Headers are already sent; record the interrupted stream without writing
		// a JSON envelope into the response body.
		a.logger.Warn("gateway file download interrupted", slog.String("op", "file.Download"),
			slog.Int64("fileId", id), slog.Any("error", err))
	}
	return nil
}

// handleDeleteFile serves DELETE /api/v1/files/{id}.
func (a *App) handleDeleteFile(w http.ResponseWriter, r *http.Request) {
	caller, err := a.caller(r)
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	if a.file == nil {
		response.Write(w, r, nil, errno.New(errno.InternalError, "文件服务未接入"))
		return
	}
	id, ok := pathIDOrWrite(w, r)
	if !ok {
		return
	}
	_, rpcErr := a.file.DeleteFile(r.Context(), &filepb.DeleteFileReq{UserID: caller.UserID, FileID: id})
	if a.rpcFailed(w, r, "file.DeleteFile", rpcErr) {
		return
	}
	response.Write(w, r, map[string]int64{"fileId": id}, nil)
}
