package gateway_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

func TestLoggingNewServiceAttrsGroupsAndCloseSafety(t *testing.T) {
	if logging.New("info", "json") == nil {
		t.Fatal("New logger is nil")
	}
	dir := t.TempDir()
	t.Setenv("FIM_LOG_DIR", dir)
	logger, closer := logging.NewService("svc-attrs", "info", "json")
	logger.With("k", "v").WithGroup("g").Info("grouped")
	var fw *logging.FileWriter
	fw, err := logging.NewFileWriter(func() logging.RotateOptions {
		o := logging.DefaultRotateOptions(dir, "svc-bad")
		o.MaxBytes = 25
		o.Now = func() time.Time { return time.Unix(1700000000, 0) }
		return o
	}())
	if err != nil {
		t.Fatal(err)
	}
	// Two rotations at the same timestamp must produce unique backup names.
	_, _ = fw.Write([]byte("012345678901234567890"))
	_, _ = fw.Write([]byte("abcdefghijklmnopqrstuv"))
	_, _ = fw.Write([]byte("uvwxyz"))
	if err := fw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := fw.Close(); err != nil {
		t.Fatalf("double close: %v", err)
	}
	if _, err := fw.Write([]byte("x")); err == nil {
		t.Fatal("write after close should fail")
	}
	if err := closer.Close(); err != nil {
		t.Fatal(err)
	}
	// Directory path occupied by a regular file makes MkdirAll fail.
	blocker := filepath.Join(dir, "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := logging.NewFileWriter(func() logging.RotateOptions {
		o := logging.DefaultRotateOptions(blocker, "svc")
		return o
	}()); err == nil {
		t.Fatal("non-directory log dir should fail")
	}
}

func TestFileWriterDefaultOptionsOpenErrorsAndScanBranches(t *testing.T) {
	dir := t.TempDir()
	// Zero optional fields must fall back to defaults.
	fw, err := logging.NewFileWriter(logging.RotateOptions{Dir: dir, Service: "defaults"})
	if err != nil {
		t.Fatalf("default options: %v", err)
	}
	_, _ = fw.Write([]byte("hello\n"))
	if err := fw.Close(); err != nil {
		t.Fatal(err)
	}
	// A directory occupying the log filename makes OpenFile fail.
	badDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(badDir, "occupied.log"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := logging.NewFileWriter(logging.DefaultRotateOptions(badDir, "occupied")); err == nil {
		t.Fatal("directory at log filename should fail open")
	}
	// Scan ignores subdirectories and non-.log files while honoring age/count limits.
	scanDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(scanDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(scanDir, "note.txt"), []byte("txt"), 0o644)
	_ = os.WriteFile(filepath.Join(scanDir, "svc-20200101-000000.log"), []byte("old"), 0o644)
	_ = os.WriteFile(filepath.Join(scanDir, "svc-20200101-000001-1.log"), []byte("old2"), 0o644)
	past := time.Now().Add(-40 * 24 * time.Hour)
	_ = os.Chtimes(filepath.Join(scanDir, "svc-20200101-000000.log"), past, past)
	_ = os.Chtimes(filepath.Join(scanDir, "svc-20200101-000001-1.log"), past, past)
	opts := logging.DefaultRotateOptions(scanDir, "svc")
	opts.MaxAge = time.Hour
	opts.MaxBackups = 0
	opts.MaxTotalBytes = 1
	fw2, err := logging.NewFileWriter(opts)
	if err != nil {
		t.Fatalf("scan writer: %v", err)
	}
	_ = fw2.Close()
	if _, err := os.Stat(filepath.Join(scanDir, "svc-20200101-000000.log")); !os.IsNotExist(err) {
		t.Fatalf("old backup not pruned: %v", err)
	}
}

func TestLoggingWarningAliasDefaultDirAndNegativeBackups(t *testing.T) {
	var buf bytes.Buffer
	l := logging.NewWithWriter(&buf, "warning", "json")
	l.Info("hidden-info")
	l.Warn("visible-warn")
	if strings.Contains(buf.String(), "hidden-info") || !strings.Contains(buf.String(), "visible-warn") {
		t.Fatalf("warning alias filtering failed: %s", buf.String())
	}
	t.Setenv("FIM_LOG_DIR", "")
	t.Chdir(t.TempDir())
	lg, closer := logging.NewService("default-dir", "info", "json")
	lg.Info("hello")
	if err := closer.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join("logs", "default-dir.log")); err != nil {
		t.Fatalf("default logs dir file missing: %v", err)
	}
	opts := logging.DefaultRotateOptions(t.TempDir(), "neg")
	opts.MaxBackups = -1
	fw, err := logging.NewFileWriter(opts)
	if err != nil {
		t.Fatal(err)
	}
	_ = fw.Close()
}

type dropSender struct{}

func (dropSender) Send(context.Context, string, string, []byte) error { return nil }

// TestRemotePublisherCloseConcurrentEnqueueNeverPanics is the regression test
// for PKG-001: Enqueue after/concurrent with Close used to panic with
// "send on closed channel" during shutdown/reload windows.
func TestRemotePublisherCloseConcurrentEnqueueNeverPanics(t *testing.T) {
	for round := 0; round < 200; round++ {
		p := logging.NewRemotePublisher(dropSender{}, "im.log.service", 4)
		var wg sync.WaitGroup
		for w := 0; w < 4; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := 0; i < 50; i++ {
					p.Enqueue([]byte("record"))
				}
			}()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.Close()
		}()
		wg.Wait()
		p.Close() // idempotent
		before := p.Dropped()
		p.Enqueue([]byte("after-close"))
		if p.Dropped() != before+1 {
			t.Fatalf("enqueue after close not counted as dropped: before=%d after=%d", before, p.Dropped())
		}
	}
}
