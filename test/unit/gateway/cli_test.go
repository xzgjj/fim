package gateway_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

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
		{"conversation", "conversation", "configs/conversation.yaml"},
		{"group", "group", "configs/group.yaml"},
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
	raw, err := os.ReadFile(repoPath(t, "configs/group.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	bad := strings.Replace(string(raw), "MuteMaxMinutes: 10080", "MuteMaxMinutes: 43200", 1)
	if bad == string(raw) {
		t.Fatal("group.yaml mute limit fixture not found")
	}
	badPath := filepath.Join(t.TempDir(), "group-bad.yaml")
	if err := os.WriteFile(badPath, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runCLI("config", "check", "-f", badPath, "--service", "group"); code != cli.ExitError || !strings.Contains(errOut, "muteMaxMinutes") {
		t.Fatalf("over-limit mute code=%d err=%q want error", code, errOut)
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

func TestCLIConfigCheckAuthUserLoadErrors(t *testing.T) {
	for _, svc := range []string{"auth", "user", "conversation", "group"} {
		if code, _, _ := runCLI("config", "check", "-f", "nope.yaml", "--service", svc); code != cli.ExitError {
			t.Fatalf("%s missing file code=%d want error", svc, code)
		}
	}
	badJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("not-json"))
	}))
	defer badJSON.Close()
	if code, _, _ := runCLI("health", "--url", badJSON.URL); code != cli.ExitError {
		t.Fatalf("bad health body code=%d want error", code)
	}
	closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	closedURL := closed.URL
	closed.Close()
	if code, _, _ := runCLI("health", "--url", closedURL, "--timeout", "200ms"); code != cli.ExitError {
		t.Fatalf("unreachable health code=%d want error", code)
	}
}

func TestCLIConfigCheckInvalidConfigs(t *testing.T) {
	for _, k := range []string{"FIM_DB_DSN", "FIM_REDIS_ADDR", "FIM_GATEWAY_JWT_PUBLIC_KEY", "FIM_AUTH_JWT_PRIVATE_KEY"} {
		t.Setenv(k, "")
	}
	for _, tc := range []struct{ svc, file string }{
		{"gateway", "configs/gateway.yaml"},
		{"auth", "configs/auth.yaml"},
		{"user", "configs/user.yaml"},
		{"conversation", "configs/conversation.yaml"},
		{"group", "configs/group.yaml"},
	} {
		if code, _, _ := runCLI("config", "check", "-f", repoPath(t, tc.file), "--service", tc.svc); code != cli.ExitError {
			t.Fatalf("%s invalid config code=%d want error", tc.svc, code)
		}
	}
}

func TestCLIReconcileUsageAndConnectionError(t *testing.T) {
	for _, k := range []string{"FIM_CONVERSATION_DB_DSN", "FIM_GROUP_DB_DSN", "FIM_USER_DB_DSN", "FIM_FILE_DB_DSN"} {
		t.Setenv(k, "")
	}
	if code, _, errOut := runCLI("reconcile"); code != cli.ExitUsage || !strings.Contains(errOut, "at least one") {
		t.Fatalf("no dsn code=%d err=%q", code, errOut)
	}
	if code, _, _ := runCLI("reconcile", "--bogus"); code != cli.ExitUsage {
		t.Fatalf("bad flag code=%d", code)
	}
	badDSN := "fim:secret@tcp(127.0.0.1:1)/fim?timeout=100ms"
	code, _, errOut := runCLI("reconcile", "--conversation-dsn", badDSN)
	if code != cli.ExitError || !strings.Contains(errOut, "conversation database connection failed") {
		t.Fatalf("bad dsn code=%d err=%q", code, errOut)
	}
	if strings.Contains(errOut, "secret") {
		t.Fatalf("error leaked dsn password: %q", errOut)
	}
}

func TestCLIAdminHashPassword(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := cli.RunWithInput([]string{"admin", "hash-password"}, strings.NewReader("Passw0rd!\n"), &out, &errBuf)
	if code != cli.ExitOK {
		t.Fatalf("hash code=%d err=%q", code, errBuf.String())
	}
	hash := strings.TrimSpace(out.String())
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte("Passw0rd!")) != nil {
		t.Fatalf("hash does not match password: %q", hash)
	}
	for _, tc := range []struct {
		name  string
		args  []string
		input string
		code  int
	}{
		{"usage", []string{"admin"}, "", cli.ExitUsage},
		{"unknown", []string{"admin", "unknown"}, "", cli.ExitUsage},
		{"empty", []string{"admin", "hash-password"}, "\n", cli.ExitUsage},
		{"too-long", []string{"admin", "hash-password"}, strings.Repeat("a", 73), cli.ExitUsage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var o, e bytes.Buffer
			if got := cli.RunWithInput(tc.args, strings.NewReader(tc.input), &o, &e); got != tc.code {
				t.Fatalf("code=%d want %d stderr=%q", got, tc.code, e.String())
			}
		})
	}
}

func TestCLIExtraUsageBranches(t *testing.T) {
	if code, _, _ := runCLI("version", "extra"); code != cli.ExitUsage {
		t.Fatalf("version with extra args code=%d", code)
	}
	if code, _, _ := runCLI("config", "check", "--bogus"); code != cli.ExitUsage {
		t.Fatalf("bad config flag code=%d", code)
	}
}
