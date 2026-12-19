//go:build integration

package reconcile_integration_test

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"fim/internal/reconcile"
)

func openIT(t *testing.T) *reconcile.Service {
	t.Helper()
	dsn := os.Getenv("FIM_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("FIM_TEST_MYSQL_DSN not set; skipping reconcile integration test")
	}
	st, err := reconcile.Open(context.Background(), dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() {
		cleanupIT(t)
		_ = st.Close()
	})
	createITSchema(t)
	cleanupIT(t)
	seedITData(t)
	return &reconcile.Service{Conversations: st, Groups: st, Users: st, Files: st}
}

func rawExec(t *testing.T, q string, args ...any) {
	t.Helper()
	db, err := sql.Open("mysql", os.Getenv("FIM_TEST_MYSQL_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("exec %q: %v", q, err)
	}
}

func createITSchema(t *testing.T) {
	ddl := []string{
		`CREATE TABLE IF NOT EXISTS conversation (id BIGINT UNSIGNED PRIMARY KEY, type TINYINT NOT NULL DEFAULT 1,
unique_key VARCHAR(128) NOT NULL DEFAULT '', group_id BIGINT UNSIGNED NOT NULL DEFAULT 0, last_seq BIGINT NOT NULL DEFAULT 0,
last_message_id BIGINT UNSIGNED NOT NULL DEFAULT 0, last_message_at DATETIME(3) NOT NULL, status TINYINT NOT NULL DEFAULT 0,
created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3), updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3))`,
		`CREATE TABLE IF NOT EXISTS conversation_member (id BIGINT UNSIGNED PRIMARY KEY, conversation_id BIGINT UNSIGNED NOT NULL,
user_id BIGINT UNSIGNED NOT NULL, read_seq BIGINT NOT NULL DEFAULT 0, pinned TINYINT NOT NULL DEFAULT 0, pinned_at DATETIME(3) NULL,
last_message_at DATETIME(3) NOT NULL, status TINYINT NOT NULL DEFAULT 0, joined_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3))`,
		`CREATE TABLE IF NOT EXISTS message (id BIGINT UNSIGNED PRIMARY KEY, conversation_id BIGINT UNSIGNED NOT NULL, seq BIGINT NOT NULL,
sender_id BIGINT UNSIGNED NOT NULL, msg_type TINYINT NOT NULL DEFAULT 1, content JSON NOT NULL,
client_msg_id VARCHAR(64) NOT NULL DEFAULT '', reply_to_id BIGINT UNSIGNED NOT NULL DEFAULT 0, status TINYINT NOT NULL DEFAULT 0,
created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3), updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
recalled_at DATETIME(3) NULL, edited_at DATETIME(3) NULL, file_ref_id BIGINT UNSIGNED GENERATED ALWAYS AS (CAST(JSON_UNQUOTE(JSON_EXTRACT(content, '$.fileId')) AS UNSIGNED)) STORED,
poster_ref_id BIGINT UNSIGNED GENERATED ALWAYS AS (CAST(JSON_UNQUOTE(JSON_EXTRACT(content, '$.posterFileId')) AS UNSIGNED)) STORED)`,
		`CREATE TABLE IF NOT EXISTS group_info (id BIGINT UNSIGNED PRIMARY KEY, group_no VARCHAR(16) NOT NULL DEFAULT '',
conversation_id BIGINT UNSIGNED NOT NULL DEFAULT 0, name VARCHAR(64) NOT NULL DEFAULT '', avatar_file_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
owner_id BIGINT UNSIGNED NOT NULL DEFAULT 0, member_count INT NOT NULL DEFAULT 1, max_member INT NOT NULL DEFAULT 500,
mute_all TINYINT NOT NULL DEFAULT 0, status TINYINT NOT NULL DEFAULT 0, ban_reason VARCHAR(255) NOT NULL DEFAULT '',
created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3), updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3))`,
		`CREATE TABLE IF NOT EXISTS group_member (id BIGINT UNSIGNED PRIMARY KEY, group_id BIGINT UNSIGNED NOT NULL, user_id BIGINT UNSIGNED NOT NULL,
role TINYINT NOT NULL DEFAULT 3, status TINYINT NOT NULL DEFAULT 0, mute_until DATETIME(3) NULL, nickname_in_group VARCHAR(64) NOT NULL DEFAULT '',
joined_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3), updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3))`,
		`CREATE TABLE IF NOT EXISTS user_friend (id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY, user_id BIGINT UNSIGNED NOT NULL,
friend_id BIGINT UNSIGNED NOT NULL, alias VARCHAR(64) NOT NULL DEFAULT '', created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3))`,
		`CREATE TABLE IF NOT EXISTS file_object (id BIGINT UNSIGNED PRIMARY KEY, uploader_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
bucket VARCHAR(64) NOT NULL DEFAULT '', object_key VARCHAR(128) NOT NULL DEFAULT '', original_name VARCHAR(255) NOT NULL DEFAULT '',
size BIGINT NOT NULL DEFAULT 0, mime VARCHAR(128) NOT NULL DEFAULT '', sha256 CHAR(64) NOT NULL DEFAULT '', category TINYINT NOT NULL DEFAULT 1,
status TINYINT NOT NULL DEFAULT 0, object_purged TINYINT NOT NULL DEFAULT 0, created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3))`,
	}
	for _, q := range ddl {
		rawExec(t, q)
	}
}

func cleanupIT(t *testing.T) {
	queries := []string{
		`DELETE FROM message WHERE id BETWEEN 9000000 AND 9000999`,
		`DELETE FROM conversation_member WHERE id BETWEEN 9000000 AND 9000999`,
		`DELETE FROM conversation WHERE id BETWEEN 9000000 AND 9000999`,
		`DELETE FROM group_member WHERE id BETWEEN 9000000 AND 9000999`,
		`DELETE FROM group_info WHERE id BETWEEN 9000000 AND 9000999`,
		`DELETE FROM user_friend WHERE user_id BETWEEN 9000000 AND 9000999 OR friend_id BETWEEN 9000000 AND 9000999`,
		`DELETE FROM file_object WHERE id BETWEEN 9000000 AND 9000999`,
	}
	for _, q := range queries {
		rawExec(t, q)
	}
}

func seedITData(t *testing.T) {
	t1 := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	rawExec(t, `INSERT INTO conversation (id, type, unique_key, last_message_at) VALUES (9000001, 1, 'it:c1', ?)`, t2)
	rawExec(t, `INSERT INTO conversation_member (id, conversation_id, user_id, last_message_at) VALUES (9000001, 9000001, 1, ?), (9000002, 9000999, 2, ?)`, t1, t1)
	rawExec(t, `INSERT INTO message (id, conversation_id, seq, sender_id, content) VALUES (9000001, 9000001, 1, 1, JSON_OBJECT('fileId', 9000001, 'posterFileId', 9000002)), (9000002, 9000001, 2, 1, JSON_OBJECT('fileId', 9000003)), (9000003, 9000999, 1, 1, JSON_OBJECT('fileId', 9000004))`)
	rawExec(t, `INSERT INTO file_object (id, status) VALUES (9000001, 0), (9000002, 1), (9000004, 0)`)
	rawExec(t, `INSERT INTO group_info (id, group_no, member_count) VALUES (9000001, 'itg1', 99)`)
	rawExec(t, `INSERT INTO group_member (id, group_id, user_id, status) VALUES (9000001, 9000001, 1, 0), (9000002, 9000001, 2, 0), (9000003, 9000001, 3, 1)`)
	rawExec(t, `INSERT INTO user_friend (user_id, friend_id, created_at) VALUES (9000001, 9000002, CURRENT_TIMESTAMP(3))`)
}

func TestMySQLReconcileAuditAndFix(t *testing.T) {
	st := openIT(t)
	ctx := context.Background()
	rep, err := st.Audit(ctx, false)
	if err != nil {
		t.Fatalf("Audit: %v", err)
	}
	want := map[string]int64{
		"conversation.orphan_members": 1, "conversation.orphan_messages": 1, "conversation.tail_mismatch": 1,
		"file_refs.deleted_referenced": 1, "file_refs.missing": 1,
		"group.member_count_mismatch": 1, "user.friend_asymmetry": 1,
	}
	for name, n := range want {
		if got := findingCount(rep, name); got != n {
			t.Fatalf("%s=%d want %d (findings=%+v)", name, got, n, rep.Findings)
		}
	}
	rep, err = st.Audit(ctx, true)
	if err != nil {
		t.Fatalf("Audit fix: %v", err)
	}
	if rep.Remaining != 3 {
		t.Fatalf("remaining=%d want 3", rep.Remaining)
	}
	verifyFixedIT(t)
}

func findingCount(rep reconcile.Report, name string) int64 {
	for _, f := range rep.Findings {
		if f.Check == name {
			return f.Count
		}
	}
	return -1
}

func verifyFixedIT(t *testing.T) {
	db, err := sql.Open("mysql", os.Getenv("FIM_TEST_MYSQL_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var orphans, count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM conversation_member WHERE id = 9000002`).Scan(&orphans); err != nil || orphans != 0 {
		t.Fatalf("orphan member still present=%d err=%v", orphans, err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM message WHERE id = 9000003`).Scan(&orphans); err != nil || orphans != 0 {
		t.Fatalf("orphan message still present=%d err=%v", orphans, err)
	}
	var tail time.Time
	if err := db.QueryRow(`SELECT last_message_at FROM conversation_member WHERE id = 9000001`).Scan(&tail); err != nil {
		t.Fatalf("tail: %v", err)
	}
	var convTail time.Time
	if err := db.QueryRow(`SELECT last_message_at FROM conversation WHERE id = 9000001`).Scan(&convTail); err != nil {
		t.Fatalf("conv tail: %v", err)
	}
	if !tail.Equal(convTail) {
		t.Fatalf("tail=%v conv=%v", tail, convTail)
	}
	if err := db.QueryRow(`SELECT member_count FROM group_info WHERE id = 9000001`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("member_count=%d err=%v want 2", count, err)
	}
}
