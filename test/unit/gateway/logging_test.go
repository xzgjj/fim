package gateway_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fim/pkg/logging"
)

func TestServiceLoggerWritesStdoutAndFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FIM_LOG_DIR", dir)
	logger, closer := logging.NewService("fim-test", "debug", "json")
	logger.Debug("structured event", slog.Int("n", 1))
	if err := closer.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "fim-test.log"))
	if err != nil {
		t.Fatalf("read log file: %v", err)
	}
	var rec map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(data), &rec); err != nil {
		t.Fatalf("non-JSON log: %v (%s)", err, data)
	}
	if rec["service"] != "fim-test" || rec["msg"] != "structured event" {
		t.Fatalf("unexpected record: %v", rec)
	}
}

func TestNewWithWriterTextAndLevels(t *testing.T) {
	var buf bytes.Buffer
	logger := logging.NewWithWriter(&buf, "warn", "text")
	logger.Info("hidden")
	logger.Warn("shown")
	out := buf.String()
	if strings.Contains(out, "hidden") || !strings.Contains(out, "shown") {
		t.Fatalf("level filtering failed: %q", out)
	}
}

func TestFileWriterRotatesAndEnforcesBackupLimit(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(1700000000, 0)
	opts := logging.DefaultRotateOptions(dir, "svc")
	opts.MaxBytes = 50
	opts.MaxBackups = 2
	opts.MaxTotalBytes = 1000
	opts.Now = func() time.Time { return now }
	fw, err := logging.NewFileWriter(opts)
	if err != nil {
		t.Fatalf("new writer: %v", err)
	}
	for i := 0; i < 10; i++ {
		_, _ = fmt.Fprintf(fw, "line-%d-abcdefghij\n", i)
	}
	if err := fw.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	entries, _ := os.ReadDir(dir)
	backups := 0
	var total int64
	for _, ent := range entries {
		info, _ := ent.Info()
		total += info.Size()
		if ent.Name() != "svc.log" {
			backups++
		}
	}
	if backups > 2 || backups == 0 {
		t.Fatalf("backups=%d want 1..2; entries=%v", backups, entries)
	}
	if total > opts.MaxTotalBytes {
		t.Fatalf("total=%d exceeds cap %d", total, opts.MaxTotalBytes)
	}
}

func TestFileWriterTotalCapAndAgeCleanup(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "svc-20200101-000000.log")
	if err := os.WriteFile(old, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-8 * 24 * time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	opts := logging.DefaultRotateOptions(dir, "svc")
	opts.MaxBytes = 30
	opts.MaxBackups = 5
	opts.MaxTotalBytes = 40
	fw, err := logging.NewFileWriter(opts)
	if err != nil {
		t.Fatalf("new writer: %v", err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("expired backup was not removed: %v", err)
	}
	for i := 0; i < 6; i++ {
		_, _ = fmt.Fprintf(fw, "0123456789abcdefghi\n")
	}
	_ = fw.Close()
	entries, _ := os.ReadDir(dir)
	var total int64
	for _, ent := range entries {
		info, _ := ent.Info()
		total += info.Size()
	}
	if total > opts.MaxTotalBytes {
		t.Fatalf("total=%d exceeds cap %d entries=%v", total, opts.MaxTotalBytes, entries)
	}
}

func TestFileWriterRejectsBadOptionsAndFallsBack(t *testing.T) {
	if _, err := logging.NewFileWriter(logging.DefaultRotateOptions(t.TempDir(), "../escape")); err == nil {
		t.Fatal("path-like service name must fail")
	}
	if _, err := logging.NewFileWriter(logging.RotateOptions{Dir: "", Service: "svc"}); err == nil {
		t.Fatal("empty dir must fail")
	}
	file := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FIM_LOG_DIR", file)
	logger, closer := logging.NewService("fim-fallback", "info", "json")
	if logger == nil {
		t.Fatal("fallback logger must not be nil")
	}
	logger.Info("fallback works")
	if err := closer.Close(); err != nil {
		t.Fatalf("fallback close: %v", err)
	}
}
