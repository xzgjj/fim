//go:build regression

package regression_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func repoFile(t *testing.T, rel string) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve caller path")
	}
	root := filepath.Join(filepath.Dir(file), "..", "..")
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(data)
}

// TestSetupScriptGrantsAllSchemasForBothHosts is the regression guard for the
// MySQL Access denied bug where setup.sh only granted fim@127.0.0.1 while MySQL
// resolved local TCP connections as localhost.
func TestSetupScriptGrantsAllSchemasForBothHosts(t *testing.T) {
	sql := repoFile(t, "deploy/sql/00_schemas.sql")
	schemas := []string{"fim_auth", "fim_user", "fim_conversation", "fim_group", "fim_file", "fim_log", "fim_system"}
	for _, schema := range schemas {
		if !strings.Contains(sql, "CREATE DATABASE IF NOT EXISTS "+schema) {
			t.Fatalf("00_schemas.sql missing schema %s", schema)
		}
	}
	setup := repoFile(t, "deploy/wsl/setup.sh")
	for _, host := range []string{"127.0.0.1", "localhost"} {
		for _, schema := range schemas {
			needle := "GRANT ALL PRIVILEGES ON " + schema + ".* TO 'fim'@'" + host + "';"
			if !strings.Contains(setup, needle) {
				t.Fatalf("setup.sh missing grant: %s", needle)
			}
		}
		if !strings.Contains(setup, "'fim'@'"+host+"' IDENTIFIED BY") {
			t.Fatalf("setup.sh missing user creation for %s", host)
		}
	}
	if !strings.Contains(setup, "GROUP=\"full\"") || !strings.Contains(setup, "--group") {
		t.Fatal("setup.sh must support --group core|full")
	}
}
