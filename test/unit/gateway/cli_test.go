package gateway_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"fim/internal/cli"
)

func repoPath(t *testing.T, rel string) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve caller path")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "..", rel)
}

func runCLI(args ...string) (int, string, string) {
	var out, errBuf bytes.Buffer
	code := cli.Run(args, &out, &errBuf)
	return code, out.String(), errBuf.String()
}

func TestCLIVersionAndUsage(t *testing.T) {
	code, out, _ := runCLI("version")
	if code != cli.ExitOK || !strings.Contains(out, "fim ") {
		t.Fatalf("version code=%d out=%q", code, out)
	}
	code, _, errOut := runCLI("nope")
	if code != cli.ExitUsage || !strings.Contains(errOut, "unknown command") {
		t.Fatalf("unknown code=%d err=%q", code, errOut)
	}
	code, _, _ = runCLI()
	if code != cli.ExitUsage {
		t.Fatalf("no-args code=%d want %d", code, cli.ExitUsage)
	}
	code, out, _ = runCLI("help")
	if code != cli.ExitOK || !strings.Contains(out, "usage: fim") {
		t.Fatalf("help code=%d out=%q", code, out)
	}
}

func TestCLIConfigCheck(t *testing.T) {
	t.Setenv("FIM_GATEWAY_JWT_PUBLIC_KEY", "/tmp/public.pem")
	t.Setenv("FIM_DB_DSN", "fim:pass@tcp(127.0.0.1:3306)/fim?parseTime=true")
	t.Setenv("FIM_AUTH_JWT_PRIVATE_KEY", "/tmp/private.pem")
	cases := []struct {
		name    string
		service string
		file    string
	}{
		{"gateway", "gateway", "configs/gateway.yaml"},
		{"auth", "auth", "configs/auth.yaml"},
		{"user", "user", "configs/user.yaml"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := repoPath(t, tc.file)
			code, out, errOut := runCLI("config", "check", "-f", path, "--service", tc.service)
			if code != cli.ExitOK || !strings.Contains(out, "ok:") {
				t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
			}
		})
	}
	if code, _, _ := runCLI("config", "check", "--service", "gateway"); code != cli.ExitUsage {
		t.Fatalf("missing path code=%d want usage", code)
	}
	if code, _, _ := runCLI("config", "check", "-f", "nope.yaml", "--service", "gateway"); code != cli.ExitError {
		t.Fatalf("missing file code=%d want error", code)
	}
	if code, _, _ := runCLI("config", "check", "-f", "x", "--service", "bad"); code != cli.ExitUsage {
		t.Fatalf("bad service code=%d want usage", code)
	}
	if code, _, _ := runCLI("config"); code != cli.ExitUsage {
		t.Fatalf("config alone code=%d want usage", code)
	}
}

func TestCLIHealth(t *testing.T) {
	okServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			t.Errorf("path=%s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"code":0,"message":"ok","data":{"status":"ok"}}`))
	}))
	defer okServer.Close()
	code, out, errOut := runCLI("health", "--url", okServer.URL, "--timeout", "2s")
	if code != cli.ExitOK || !strings.Contains(out, "healthy") {
		t.Fatalf("health ok code=%d out=%q err=%q", code, out, errOut)
	}
	badServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"code":80001,"message":"down"}`))
	}))
	defer badServer.Close()
	if code, _, _ := runCLI("health", "--url", badServer.URL); code != cli.ExitError {
		t.Fatalf("unhealthy code=%d want error", code)
	}
	if code, _, _ := runCLI("health", "--url", "http://%zz"); code != cli.ExitError {
		t.Fatalf("bad url code=%d want error", code)
	}
	if code, _, _ := runCLI("health", "--bogus"); code != cli.ExitUsage {
		t.Fatalf("bad flag code=%d want usage", code)
	}
}
