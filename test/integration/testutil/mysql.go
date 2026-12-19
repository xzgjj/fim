//go:build integration

// Package testutil holds shared helpers for integration tests.
package testutil

import (
	"os"
	"testing"
)

// MySQLDSN returns FIM_TEST_MYSQL_DSN. When unset the test is skipped unless
// FIM_CI_REQUIRE_MYSQL=1, in which case it fails so CI can never pass by
// silently skipping real-database coverage.
func MySQLDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("FIM_TEST_MYSQL_DSN")
	if dsn == "" {
		if os.Getenv("FIM_CI_REQUIRE_MYSQL") == "1" {
			t.Fatal("FIM_TEST_MYSQL_DSN is required when FIM_CI_REQUIRE_MYSQL=1")
		}
		t.Skip("FIM_TEST_MYSQL_DSN not set; skipping real MySQL integration test")
	}
	return dsn
}
