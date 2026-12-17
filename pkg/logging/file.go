package logging

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultMaxFileBytes is the README 10 MiB per-file rotation threshold.
	DefaultMaxFileBytes int64 = 10 << 20
	// DefaultMaxBackups is the README limit of five historical files per service.
	DefaultMaxBackups = 5
	// DefaultMaxTotalBytes is the README 60 MiB hard limit for logs/.
	DefaultMaxTotalBytes int64 = 60 << 20
	// DefaultMaxAge is the README seven-day retention for historical files.
	DefaultMaxAge = 7 * 24 * time.Hour
)

var backupNameRE = regexp.MustCompile(`^(.*)-\d{8}-\d{6}(?:-\d+)?\.log$`)

// RotateOptions configures the local rotating file logger.
type RotateOptions struct {
	Dir           string
	Service       string
	MaxBytes      int64
	MaxBackups    int
	MaxTotalBytes int64
	MaxAge        time.Duration
	Now           func() time.Time
}

// DefaultRotateOptions returns the README/spec0 defaults for logs/<service>.log.
func DefaultRotateOptions(dir, service string) RotateOptions {
	return RotateOptions{
		Dir: dir, Service: service,
		MaxBytes: DefaultMaxFileBytes, MaxBackups: DefaultMaxBackups,
		MaxTotalBytes: DefaultMaxTotalBytes, MaxAge: DefaultMaxAge,
		Now: time.Now,
	}
}

// FileWriter writes logs/<service>.log and rotates by size/age while keeping
// the README retention limits. Write errors are returned to io.MultiWriter;
// callers such as slog do not fail the business request on log write errors.
type FileWriter struct {
	mu     sync.Mutex
	opts   RotateOptions
	file   *os.File
	size   int64
	closed bool
}

// NewFileWriter creates the log directory, applies retention cleanup and opens
// logs/<service>.log in append mode.
func NewFileWriter(opts RotateOptions) (*FileWriter, error) {
	if opts.Dir == "" {
		return nil, errors.New("logging: log dir is required")
	}
	opts.Service = strings.TrimSpace(opts.Service)
	if opts.Service == "" || strings.ContainsAny(opts.Service, `/\`) || opts.Service == "." || opts.Service == ".." {
		return nil, fmt.Errorf("logging: invalid service name %q", opts.Service)
	}
	if opts.MaxBytes <= 0 {
		opts.MaxBytes = DefaultMaxFileBytes
	}
	if opts.MaxBackups < 0 {
		opts.MaxBackups = DefaultMaxBackups
	}
	if opts.MaxTotalBytes <= 0 {
		opts.MaxTotalBytes = DefaultMaxTotalBytes
	}
	if opts.MaxAge <= 0 {
		opts.MaxAge = DefaultMaxAge
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if err := os.MkdirAll(opts.Dir, 0o755); err != nil {
		return nil, fmt.Errorf("logging: create log dir: %w", err)
	}
	w := &FileWriter{opts: opts}
	if err := w.openLocked(); err != nil {
		return nil, err
	}
	w.cleanupLocked()
	return w, nil
}

// Write appends p to the active log file, rotating before or after the write
// when MaxBytes would be exceeded.
func (w *FileWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0, os.ErrClosed
	}
	if w.size > 0 && w.size+int64(len(p)) > w.opts.MaxBytes {
		if err := w.rotateLocked(); err != nil {
			return 0, err
		}
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	if err != nil {
		return n, err
	}
	if w.size >= w.opts.MaxBytes {
		if rerr := w.rotateLocked(); rerr != nil {
			return n, rerr
		}
	}
	return n, nil
}

// Close closes the underlying file; repeated calls are safe.
func (w *FileWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil
	}
	w.closed = true
	if w.file != nil {
		return w.file.Close()
	}
	return nil
}

func (w *FileWriter) openLocked() error {
	path := filepath.Join(w.opts.Dir, w.opts.Service+".log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("logging: open log file: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("logging: stat log file: %w", err)
	}
	w.file = f
	w.size = info.Size()
	return nil
}

func (w *FileWriter) rotateLocked() error {
	if w.file != nil {
		if err := w.file.Close(); err != nil {
			return fmt.Errorf("logging: close for rotate: %w", err)
		}
		w.file = nil
	}
	src := filepath.Join(w.opts.Dir, w.opts.Service+".log")
	dst := w.backupPathLocked()
	if _, err := os.Stat(src); err == nil {
		if err := os.Rename(src, dst); err != nil {
			return fmt.Errorf("logging: rotate %s: %w", src, err)
		}
	}
	if err := w.openLocked(); err != nil {
		return err
	}
	w.cleanupLocked()
	return nil
}

func (w *FileWriter) backupPathLocked() string {
	stamp := w.opts.Now().Format("20060102-150405")
	base := filepath.Join(w.opts.Dir, fmt.Sprintf("%s-%s", w.opts.Service, stamp))
	candidate := base + ".log"
	for i := 1; ; i++ {
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
		candidate = fmt.Sprintf("%s-%d.log", base, i)
	}
}

type logFileInfo struct {
	name    string
	path    string
	size    int64
	modTime time.Time
	service string
	backup  bool
}

func (w *FileWriter) cleanupLocked() {
	files := scanLogFiles(w.opts.Dir)
	now := w.opts.Now()
	byService := make(map[string][]logFileInfo)
	for _, item := range files {
		if !item.backup {
			continue
		}
		if w.opts.MaxAge > 0 && now.Sub(item.modTime) > w.opts.MaxAge {
			_ = os.Remove(item.path)
			continue
		}
		byService[item.service] = append(byService[item.service], item)
	}
	for _, list := range byService {
		sort.Slice(list, func(i, j int) bool { return list[i].modTime.After(list[j].modTime) })
		for i := w.opts.MaxBackups; i < len(list); i++ {
			_ = os.Remove(list[i].path)
		}
	}
	w.pruneTotalBudget()
}

func (w *FileWriter) pruneTotalBudget() {
	files := scanLogFiles(w.opts.Dir)
	backups := make([]logFileInfo, 0, len(files))
	var backupTotal int64
	for _, item := range files {
		if item.backup {
			backups = append(backups, item)
			backupTotal += item.size
		}
	}
	budget := w.opts.MaxTotalBytes - w.opts.MaxBytes
	if budget < 0 {
		budget = 0
	}
	sort.Slice(backups, func(i, j int) bool { return backups[i].modTime.Before(backups[j].modTime) })
	for _, item := range backups {
		if backupTotal <= budget {
			break
		}
		if err := os.Remove(item.path); err == nil {
			backupTotal -= item.size
		}
	}
}

func scanLogFiles(dir string) []logFileInfo {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	files := make([]logFileInfo, 0, len(entries))
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".log") {
			continue
		}
		info, err := ent.Info()
		if err != nil {
			continue
		}
		item := logFileInfo{
			name: ent.Name(), path: filepath.Join(dir, ent.Name()),
			size: info.Size(), modTime: info.ModTime(),
		}
		if m := backupNameRE.FindStringSubmatch(ent.Name()); m != nil {
			item.backup = true
			item.service = m[1]
		}
		files = append(files, item)
	}
	return files
}
