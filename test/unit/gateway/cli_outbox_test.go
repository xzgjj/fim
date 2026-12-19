package gateway_test

import (
	"strings"
	"testing"

	"fim/internal/cli"
)

func TestCLIOutboxReplayValidation(t *testing.T) {
	t.Setenv("FIM_DB_DSN", "")
	cases := []struct {
		name string
		args []string
		want int
		msg  string
	}{
		{"missing subcommand", []string{"outbox"}, cli.ExitUsage, "usage:"},
		{"unknown subcommand", []string{"outbox", "nope"}, cli.ExitUsage, "usage:"},
		{"missing dsn", []string{"outbox", "replay"}, cli.ExitUsage, "--dsn"},
		{"bad limit", []string{"outbox", "replay", "--dsn", "u:p@tcp(127.0.0.1:1)/fim", "--limit", "0"}, cli.ExitUsage, "--limit"},
		{"large limit", []string{"outbox", "replay", "--dsn", "u:p@tcp(127.0.0.1:1)/fim", "--limit", "1001"}, cli.ExitUsage, "--limit"},
		{"bad id", []string{"outbox", "replay", "--dsn", "u:p@tcp(127.0.0.1:1)/fim", "--ids", "1,x"}, cli.ExitUsage, "invalid id"},
		{"zero id", []string{"outbox", "replay", "--dsn", "u:p@tcp(127.0.0.1:1)/fim", "--ids", "0"}, cli.ExitUsage, "invalid id"},
		{"unknown flag", []string{"outbox", "replay", "--nope"}, cli.ExitUsage, "flag provided"},
		{"extra arg", []string{"outbox", "replay", "--dsn", "u:p@tcp(127.0.0.1:1)/fim", "extra"}, cli.ExitUsage, "unexpected argument"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, _, errOut := runCLI(tc.args...)
			if code != tc.want || !strings.Contains(errOut, tc.msg) {
				t.Fatalf("code=%d err=%q, want %d containing %q", code, errOut, tc.want, tc.msg)
			}
		})
	}
}

func TestCLIOutboxReplayConnectionFailureDoesNotLeakDSN(t *testing.T) {
	t.Setenv("FIM_DB_DSN", "fim:secret-pw@tcp(127.0.0.1:1)/fim?timeout=100ms")
	code, _, errOut := runCLI("outbox", "replay", "--ids", "1,2,1")
	if code != cli.ExitError {
		t.Fatalf("code=%d err=%q want ExitError", code, errOut)
	}
	if !strings.Contains(errOut, "database connection failed") || strings.Contains(errOut, "secret-pw") {
		t.Fatalf("unexpected error output: %q", errOut)
	}
}
