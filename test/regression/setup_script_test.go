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

// TestSetupScriptGrantsAllSchemasForBothHosts guards the MySQL access setup:
// each service gets DML only on its own schema for both loopback hosts, DDL is
// isolated in fim_migrator, and setup.sh calls the dedicated account script.
func TestSetupScriptGrantsAllSchemasForBothHosts(t *testing.T) {
	sql := repoFile(t, "deploy/sql/00_schemas.sql")
	schemas := []string{"fim_auth", "fim_user", "fim_conversation", "fim_group", "fim_file", "fim_log", "fim_system"}
	for _, schema := range schemas {
		if !strings.Contains(sql, "CREATE DATABASE IF NOT EXISTS "+schema) {
			t.Fatalf("00_schemas.sql missing schema %s", schema)
		}
	}
	setup := repoFile(t, "deploy/wsl/setup.sh")
	if !strings.Contains(setup, `bash "${REPO_ROOT}/deploy/wsl/db_accounts.sh"`) {
		t.Fatal("setup.sh must invoke deploy/wsl/db_accounts.sh")
	}
	accounts := repoFile(t, "deploy/wsl/db_accounts.sh")
	if !strings.Contains(accounts, "accounts=(auth user conversation group file log system)") {
		t.Fatal("db_accounts.sh must cover all seven service schemas")
	}
	for _, host := range []string{"127.0.0.1", "localhost"} {
		if !strings.Contains(accounts, "for host in "+host) && !strings.Contains(accounts, "127.0.0.1 localhost") {
			t.Fatalf("db_accounts.sh missing host loop entry %s", host)
		}
	}
	for _, needle := range []string{
		"SELECT, INSERT, UPDATE, DELETE ON fim_${svc}.* TO 'fim_${svc}'@'${host}'",
		"GRANT ALL PRIVILEGES ON fim_${svc}.* TO 'fim_migrator'@'${host}'",
		"DROP USER IF EXISTS 'fim_test'@'%'",
		"DROP USER IF EXISTS 'root'@'127.0.0.1'",
		"FIM_DB_REQUIRE_TLS",
	} {
		if !strings.Contains(accounts, needle) {
			t.Fatalf("db_accounts.sh missing %q", needle)
		}
	}
	if !strings.Contains(setup, "GROUP=\"full\"") || !strings.Contains(setup, "--group") {
		t.Fatal("setup.sh must support --group core|full")
	}
}

// TestStartScriptSyncsConfigs guards the stale /etc/fim regression: start.sh
// must refresh deployed configs from configs/*.yaml before starting services,
// otherwise newly required sections (e.g. SystemRPC) make services fail to boot.
func TestStartScriptSyncsConfigs(t *testing.T) {
	lib := repoFile(t, "deploy/wsl/lib.sh")
	for _, needle := range []string{"sync_configs()", "FIM_ETC_DIR:-/etc/fim", "gateway auth user conversation group file log system", `install -m 0644 "${REPO_ROOT}/configs/${name}.yaml"`} {
		if !strings.Contains(lib, needle) {
			t.Fatalf("lib.sh sync_configs missing %q", needle)
		}
	}
	start := repoFile(t, "deploy/wsl/start.sh")
	if !strings.Contains(start, "\nsync_configs\n") {
		t.Fatal("start.sh must call sync_configs before starting services")
	}
	if strings.Index(start, "sync_configs") > strings.Index(start, "build_binaries") {
		t.Fatal("start.sh must sync configs before building/starting")
	}
}
