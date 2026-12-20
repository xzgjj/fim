// Package cli implements the fim command-line interface as a testable Run
// function. It exposes version, configuration validation and health probing.
package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	authcfg "fim/app/auth/rpc/config"
	convcfg "fim/app/conversation/rpc/config"
	filecfg "fim/app/file/rpc/config"
	gwcfg "fim/app/gateway/config"
	groupcfg "fim/app/group/rpc/config"
	logcfg "fim/app/log/rpc/config"
	syscfg "fim/app/system/rpc/config"
	usercfg "fim/app/user/rpc/config"
	"fim/internal/reconcile"
)

// Build metadata may be overridden at link time via -ldflags.
var (
	Version   = "dev"
	Commit    = "none"
	BuildTime = "unknown"
)

// Exit codes: 0 success, 1 operation failed, 2 usage error.
const (
	ExitOK    = 0
	ExitError = 1
	ExitUsage = 2
)

const usageText = `usage: fim <command> [flags]
commands:
  version                              print version metadata
  admin hash-password                  read a password from stdin and print its bcrypt hash
  config check -f <file> --service <gateway|auth|user|conversation|file|group|log|system>
  health --url <base-url> [--timeout 3s]
  reconcile [--conversation-dsn dsn] [--group-dsn dsn] [--user-dsn dsn] [--file-dsn dsn] [--fix] [--json]
  outbox replay --dsn dsn [--ids id,id] [--limit 100] [--json]
`

// Run executes the CLI with args (excluding argv[0]) and returns an exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	return RunWithInput(args, os.Stdin, stdout, stderr)
}

// RunWithInput is Run with an explicit stdin reader for testability.
func RunWithInput(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		writeUsage(stderr)
		return ExitUsage
	}
	switch args[0] {
	case "version":
		if len(args) > 1 {
			writeUsage(stderr)
			return ExitUsage
		}
		_, _ = fmt.Fprintf(stdout, "fim %s (commit %s, built %s)\n", Version, Commit, BuildTime)
		return ExitOK
	case "admin":
		return runAdmin(args[1:], stdin, stdout, stderr)
	case "config":
		return runConfig(args[1:], stdout, stderr)
	case "health":
		return runHealth(args[1:], stdout, stderr)
	case "reconcile":
		return runReconcile(args[1:], stdout, stderr)
	case "outbox":
		return runOutbox(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		_, _ = io.WriteString(stdout, usageText)
		return ExitOK
	default:
		_, _ = fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		writeUsage(stderr)
		return ExitUsage
	}
}

func writeUsage(w io.Writer) { _, _ = io.WriteString(w, usageText) }

func runConfig(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "check" {
		writeUsage(stderr)
		return ExitUsage
	}
	fs := flag.NewFlagSet("config check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("f", os.Getenv("FIM_CONFIG"), "config yaml path")
	service := fs.String("service", "", "service name: gateway|auth|user|conversation|file|group|log|system")
	if err := fs.Parse(args[1:]); err != nil {
		return ExitUsage
	}
	if *path == "" {
		_, _ = fmt.Fprintln(stderr, "config check: -f or FIM_CONFIG is required")
		return ExitUsage
	}
	var err error
	switch strings.TrimSpace(*service) {
	case "gateway":
		err = checkGateway(*path)
	case "auth":
		err = checkAuth(*path)
	case "user":
		err = checkUser(*path)
	case "conversation":
		err = checkConversation(*path)
	case "file":
		err = checkFile(*path)
	case "group":
		err = checkGroup(*path)
	case "log":
		err = checkLog(*path)
	case "system":
		err = checkSystem(*path)
	default:
		_, _ = fmt.Fprintln(stderr, "config check: --service must be gateway, auth, user, conversation, file, group, log or system")
		return ExitUsage
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "config invalid: %v\n", err)
		return ExitError
	}
	_, _ = fmt.Fprintf(stdout, "ok: %s config %s\n", *service, *path)
	return ExitOK
}

type configKey interface {
	ApplyEnv(lookup func(string) string)
	Check() error
}

// checkConfig validates any service config through the shared key methods.
func checkConfig[T any, P interface {
	*T
	configKey
}](path string, load func(string) (T, error)) error {
	cfg, err := load(path)
	if err != nil {
		return err
	}
	p := P(&cfg)
	p.ApplyEnv(os.Getenv)
	return p.Check()
}

// checkGateway loads, applies env overrides and validates the gateway config.
// It returns wrapped errors from load or Check without panicking.
func checkGateway(path string) error { return checkConfig[gwcfg.Config](path, gwcfg.Load) }

// checkAuth validates the auth service configuration.
func checkAuth(path string) error { return checkConfig[authcfg.Config](path, authcfg.Load) }

// checkUser validates the user service configuration.
func checkUser(path string) error { return checkConfig[usercfg.Config](path, usercfg.Load) }

// checkConversation validates the conversation service configuration.
func checkConversation(path string) error { return checkConfig[convcfg.Config](path, convcfg.Load) }

// checkFile validates the file service configuration.
func checkFile(path string) error { return checkConfig[filecfg.Config](path, filecfg.Load) }

// checkGroup validates the group service configuration.
func checkGroup(path string) error { return checkConfig[groupcfg.Config](path, groupcfg.Load) }

// checkLog validates the log service configuration.
func checkLog(path string) error { return checkConfig[logcfg.Config](path, logcfg.Load) }

// checkSystem validates the system service configuration.
func checkSystem(path string) error { return checkConfig[syscfg.Config](path, syscfg.Load) }

func runHealth(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("health", flag.ContinueOnError)
	fs.SetOutput(stderr)
	baseURL := fs.String("url", "http://127.0.0.1:8888", "gateway base URL")
	timeout := fs.Duration("timeout", 3*time.Second, "request timeout")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	client := &http.Client{Timeout: *timeout}
	req, err := http.NewRequest(http.MethodGet, strings.TrimRight(*baseURL, "/")+"/healthz", nil)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "health: %v\n", err)
		return ExitError
	}
	resp, err := client.Do(req)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "health: %v\n", err)
		return ExitError
	}
	defer func() { _ = resp.Body.Close() }()
	var env struct {
		Code   int    `json:"code"`
		Status string `json:"status"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&env); err != nil {
		_, _ = fmt.Fprintf(stderr, "health: decode response: %v\n", err)
		return ExitError
	}
	if resp.StatusCode != http.StatusOK || env.Code != 0 || (env.Status != "" && env.Status != "ok") {
		_, _ = fmt.Fprintf(stderr, "health: status=%d code=%d status=%q\n", resp.StatusCode, env.Code, env.Status)
		return ExitError
	}
	_, _ = fmt.Fprintf(stdout, "ok: %s healthy\n", *baseURL)
	return ExitOK
}

type reconcileFlags struct {
	conversation string
	group        string
	user         string
	file         string
	fix          bool
	asJSON       bool
}

func runReconcile(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("reconcile", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var opts reconcileFlags
	fs.StringVar(&opts.conversation, "conversation-dsn", os.Getenv("FIM_CONVERSATION_DB_DSN"), "conversation MySQL DSN")
	fs.StringVar(&opts.group, "group-dsn", os.Getenv("FIM_GROUP_DB_DSN"), "group MySQL DSN")
	fs.StringVar(&opts.user, "user-dsn", os.Getenv("FIM_USER_DB_DSN"), "user MySQL DSN")
	fs.StringVar(&opts.file, "file-dsn", os.Getenv("FIM_FILE_DB_DSN"), "file MySQL DSN")
	fs.BoolVar(&opts.fix, "fix", false, "repair fixable findings")
	fs.BoolVar(&opts.asJSON, "json", false, "print JSON report")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if opts.conversation == "" && opts.group == "" && opts.user == "" && opts.file == "" {
		_, _ = fmt.Fprintln(stderr, "reconcile: at least one --*-dsn (or FIM_*_DB_DSN) is required")
		return ExitUsage
	}
	svc, closeFn, err := buildReconcileService(opts)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "reconcile: %v\n", err)
		return ExitError
	}
	defer closeFn()
	report, err := svc.Audit(context.Background(), opts.fix)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "reconcile: %v\n", err)
		return ExitError
	}
	if err := writeReconcileReport(stdout, report, opts.asJSON); err != nil {
		_, _ = fmt.Fprintf(stderr, "reconcile: write report: %v\n", err)
		return ExitError
	}
	if report.Remaining > 0 {
		return ExitError
	}
	return ExitOK
}

type reconcileBuilder struct {
	svc    *reconcile.Service
	stores []*reconcile.MySQLStore
}

func (b *reconcileBuilder) open(name, dsn string) (*reconcile.MySQLStore, error) {
	if dsn == "" {
		return nil, nil
	}
	st, err := reconcile.Open(context.Background(), dsn)
	if err != nil {
		b.close()
		return nil, fmt.Errorf("%s database connection failed: %w", name, err)
	}
	b.stores = append(b.stores, st)
	return st, nil
}

func (b *reconcileBuilder) close() {
	for _, st := range b.stores {
		_ = st.Close()
	}
}

func buildReconcileService(opts reconcileFlags) (*reconcile.Service, func(), error) {
	b := &reconcileBuilder{svc: &reconcile.Service{}}
	conv, err := b.open("conversation", opts.conversation)
	if err != nil {
		return nil, func() {}, err
	}
	if conv != nil {
		b.svc.Conversations = conv
	}
	group, err := b.open("group", opts.group)
	if err != nil {
		return nil, func() {}, err
	}
	if group != nil {
		b.svc.Groups = group
	}
	user, err := b.open("user", opts.user)
	if err != nil {
		return nil, func() {}, err
	}
	if user != nil {
		b.svc.Users = user
	}
	file, err := b.open("file", opts.file)
	if err != nil {
		return nil, func() {}, err
	}
	if file != nil {
		b.svc.Files = file
	}
	return b.svc, b.close, nil
}

func writeReconcileReport(w io.Writer, report reconcile.Report, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(w).Encode(report)
	}
	for _, f := range report.Findings {
		if _, err := fmt.Fprintf(w, "%s count=%d fixed=%d remaining=%d fixable=%t: %s\n",
			f.Check, f.Count, f.Fixed, f.Remaining, f.Fixable, f.Detail); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(w, "summary remaining=%d\n", report.Remaining)
	return err
}
