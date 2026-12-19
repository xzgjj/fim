// Package logging builds the structured logger shared by all FIM services.
package logging

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
)

// New creates a slog.Logger writing JSON (default) or text to stdout.
func New(level, format string) *slog.Logger {
	return NewWithWriter(os.Stdout, level, format)
}

// NewWithWriter is New with an explicit writer (used by tests).
func NewWithWriter(w io.Writer, level, format string) *slog.Logger {
	return slog.New(buildHandler(w, level, format))
}

func buildHandler(w io.Writer, level, format string) slog.Handler {
	var lv slog.Level
	switch strings.ToLower(level) {
	case "debug":
		lv = slog.LevelDebug
	case "warn", "warning":
		lv = slog.LevelWarn
	case "error":
		lv = slog.LevelError
	default:
		lv = slog.LevelInfo
	}
	opts := &slog.HandlerOptions{Level: lv}
	if strings.ToLower(format) == "text" {
		return slog.NewTextHandler(w, opts)
	}
	return slog.NewJSONHandler(w, opts)
}

type serviceHandler struct {
	inner   slog.Handler
	service string
}

func (h *serviceHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.inner.Enabled(ctx, level)
}

func (h *serviceHandler) Handle(ctx context.Context, r slog.Record) error {
	r.AddAttrs(slog.String("service", h.service))
	return h.inner.Handle(ctx, r)
}

func (h *serviceHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &serviceHandler{inner: h.inner.WithAttrs(attrs), service: h.service}
}

func (h *serviceHandler) WithGroup(name string) slog.Handler {
	return &serviceHandler{inner: h.inner.WithGroup(name), service: h.service}
}

type nopCloser struct{}

func (nopCloser) Close() error { return nil }

// NewService mirrors structured logs to stdout and logs/<service>.log (or
// FIM_LOG_DIR/<service>.log). It returns a closer for the file sink. If the log
// file cannot be opened it degrades to stdout only so startup is never blocked.
func NewService(service, level, format string) (*slog.Logger, io.Closer) {
	dir := os.Getenv("FIM_LOG_DIR")
	if dir == "" {
		dir = "logs"
	}
	fw, err := NewFileWriter(DefaultRotateOptions(dir, service))
	if err != nil {
		logger := NewWithWriter(os.Stdout, level, format)
		logger.Warn("log file unavailable, stdout only", slog.String("service", service), slog.Any("error", err))
		return logger, nopCloser{}
	}
	w := io.MultiWriter(os.Stdout, fw)
	h := &serviceHandler{inner: buildHandler(w, level, format), service: service}
	remoteHandler, remoteCloser := enableRemoteLogging(service, h)
	return slog.New(remoteHandler), multiCloser{fw, remoteCloser}
}
