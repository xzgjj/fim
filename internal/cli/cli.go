// Package cli implements the fim command-line interface as a testable Run
// function. It exposes version, configuration validation and health probing.
package cli

import (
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
	usercfg "fim/app/user/rpc/config"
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
  config check -f <file> --service <gateway|auth|user|conversation|file|group>
  health --url <base-url> [--timeout 3s]
`

// Run executes the CLI with args (excluding argv[0]) and returns an exit code.
func Run(args []string, stdout, stderr io.Writer) int {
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
	case "config":
		return runConfig(args[1:], stdout, stderr)
	case "health":
		return runHealth(args[1:], stdout, stderr)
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
	service := fs.String("service", "", "service name: gateway|auth|user|conversation|file|group")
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
	default:
		_, _ = fmt.Fprintln(stderr, "config check: --service must be gateway, auth, user, conversation, file or group")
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
