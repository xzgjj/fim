package cli

import (
	"fmt"
	"io"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// runAdmin implements helper commands used by deployment scripts.
func runAdmin(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) != 1 || args[0] != "hash-password" {
		writeUsage(stderr)
		return ExitUsage
	}
	raw, err := io.ReadAll(io.LimitReader(stdin, 256))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "admin hash-password: read stdin: %v\n", err)
		return ExitError
	}
	password := strings.TrimRight(string(raw), "\r\n")
	if password == "" {
		_, _ = fmt.Fprintln(stderr, "admin hash-password: empty password")
		return ExitUsage
	}
	if len(password) > 72 {
		_, _ = fmt.Fprintln(stderr, "admin hash-password: password longer than 72 bytes")
		return ExitUsage
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "admin hash-password: %v\n", err)
		return ExitError
	}
	_, _ = fmt.Fprintln(stdout, string(hash))
	return ExitOK
}
