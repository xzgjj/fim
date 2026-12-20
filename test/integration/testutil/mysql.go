//go:build integration

// Package testutil holds shared helpers for integration tests.
package testutil

import (
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"

	"gorm.io/gorm"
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

// AutoMigrateWithSearchStopwords prepares the empty ngram stopword table on a
// single dedicated connection and points MySQL at it before AutoMigrate, so
// FULLTEXT ngram indexes in integration tests behave like production baselines
// (English ngrams are not dropped by default single-letter stopwords).
func AutoMigrateWithSearchStopwords(t *testing.T, db *gorm.DB, models ...any) {
	t.Helper()
	err := db.Connection(func(tx *gorm.DB) error {
		// Use the pinned connection directly for session setup: issuing GORM
		// Raw/Exec on tx first would pollute its shared Statement and break
		// AutoMigrate's table-name resolution.
		conn, ok := tx.Statement.ConnPool.(*sql.Conn)
		if !ok {
			return errors.New("integration: connection is not pinned to a single *sql.Conn")
		}
		ctx := tx.Statement.Context
		if _, err := conn.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS _fim_ft_stopwords (value VARCHAR(30) NOT NULL) "+
			"ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci"); err != nil {
			return err
		}
		var dbName sql.NullString
		if err := conn.QueryRowContext(ctx, "SELECT DATABASE()").Scan(&dbName); err != nil {
			return err
		}
		if !dbName.Valid || dbName.String == "" {
			return errors.New("integration: no current database selected")
		}
		escaped := strings.ReplaceAll(dbName.String, "'", "''")
		if _, err := conn.ExecContext(ctx, "SET SESSION innodb_ft_user_stopword_table = '"+escaped+"/_fim_ft_stopwords'"); err != nil {
			return err
		}
		return tx.AutoMigrate(models...)
	})
	if err != nil {
		t.Fatalf("migrate with search stopwords: %v", err)
	}
}
