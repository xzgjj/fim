package reconcile

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql" // register mysql driver for CLI connections
)

// MySQLStore runs reconcile queries against one service database.
type MySQLStore struct {
	db *sql.DB
}

// Open connects to a service database using a go-sql-driver DSN.
func Open(ctx context.Context, dsn string) (*MySQLStore, error) {
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &MySQLStore{db: db}, nil
}

// Close releases the database handles.
func (m *MySQLStore) Close() error { return m.db.Close() }

// OrphanMembers counts membership rows whose conversation no longer exists.
func (m *MySQLStore) OrphanMembers(ctx context.Context) (int64, error) {
	return m.count(ctx, `SELECT COUNT(*) FROM conversation_member m
LEFT JOIN conversation c ON c.id = m.conversation_id WHERE c.id IS NULL`)
}

// DeleteOrphanMembers removes membership rows without a conversation.
func (m *MySQLStore) DeleteOrphanMembers(ctx context.Context) (int64, error) {
	return m.exec(ctx, `DELETE m FROM conversation_member m
LEFT JOIN conversation c ON c.id = m.conversation_id WHERE c.id IS NULL`)
}

// OrphanMessages counts message rows whose conversation no longer exists.
func (m *MySQLStore) OrphanMessages(ctx context.Context) (int64, error) {
	return m.count(ctx, `SELECT COUNT(*) FROM message m
LEFT JOIN conversation c ON c.id = m.conversation_id WHERE c.id IS NULL`)
}

// DeleteOrphanMessages removes message rows without a conversation.
func (m *MySQLStore) DeleteOrphanMessages(ctx context.Context) (int64, error) {
	return m.exec(ctx, `DELETE m FROM message m
LEFT JOIN conversation c ON c.id = m.conversation_id WHERE c.id IS NULL`)
}

// TailMismatches counts member list rows with a stale tail timestamp.
func (m *MySQLStore) TailMismatches(ctx context.Context) (int64, error) {
	return m.count(ctx, `SELECT COUNT(*) FROM conversation_member m
JOIN conversation c ON c.id = m.conversation_id WHERE m.last_message_at <> c.last_message_at`)
}

// SyncMemberTails copies conversation.last_message_at into member rows.
func (m *MySQLStore) SyncMemberTails(ctx context.Context) (int64, error) {
	return m.exec(ctx, `UPDATE conversation_member m
JOIN conversation c ON c.id = m.conversation_id
SET m.last_message_at = c.last_message_at WHERE m.last_message_at <> c.last_message_at`)
}

// FileRefIDs returns distinct positive file references found in messages.
func (m *MySQLStore) FileRefIDs(ctx context.Context) ([]uint64, error) {
	rows, err := m.db.QueryContext(ctx, `SELECT DISTINCT id FROM (
SELECT file_ref_id AS id FROM message WHERE file_ref_id > 0
UNION SELECT poster_ref_id AS id FROM message WHERE poster_ref_id > 0) refs ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	ids := make([]uint64, 0)
	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// CountStatus splits file ids into existing (status=0) and deleted (status=1).
func (m *MySQLStore) CountStatus(ctx context.Context, ids []uint64) (int64, int64, error) {
	const batch = 500
	var existing, deleted int64
	for start := 0; start < len(ids); start += batch {
		end := start + batch
		if end > len(ids) {
			end = len(ids)
		}
		chunk := ids[start:end]
		ph := strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")
		args := make([]any, 0, len(chunk))
		for _, id := range chunk {
			args = append(args, id)
		}
		rows, err := m.db.QueryContext(ctx,
			`SELECT status, COUNT(*) FROM file_object WHERE id IN (`+ph+`) GROUP BY status`, args...)
		if err != nil {
			return 0, 0, err
		}
		for rows.Next() {
			var status int8
			var n int64
			if err := rows.Scan(&status, &n); err != nil {
				_ = rows.Close()
				return 0, 0, err
			}
			switch status {
			case 0:
				existing += n
			case 1:
				deleted += n
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return 0, 0, err
		}
		_ = rows.Close()
	}
	return existing, deleted, nil
}

// MemberCountMismatches counts groups whose cached count is stale.
func (m *MySQLStore) MemberCountMismatches(ctx context.Context) (int64, error) {
	return m.count(ctx, `SELECT COUNT(*) FROM group_info g
LEFT JOIN (SELECT group_id, COUNT(*) AS cnt FROM group_member WHERE status = 0 GROUP BY group_id) gm
ON gm.group_id = g.id WHERE g.member_count <> COALESCE(gm.cnt, 0)`)
}

// FixMemberCounts recomputes group_info.member_count from active members.
func (m *MySQLStore) FixMemberCounts(ctx context.Context) (int64, error) {
	return m.exec(ctx, `UPDATE group_info g
LEFT JOIN (SELECT group_id, COUNT(*) AS cnt FROM group_member WHERE status = 0 GROUP BY group_id) gm
ON gm.group_id = g.id
SET g.member_count = COALESCE(gm.cnt, 0)
WHERE g.member_count <> COALESCE(gm.cnt, 0)`)
}

// AsymmetricFriendPairs counts friend rows lacking their reverse row.
func (m *MySQLStore) AsymmetricFriendPairs(ctx context.Context) (int64, error) {
	return m.count(ctx, `SELECT COUNT(*) FROM user_friend a
LEFT JOIN user_friend b ON b.user_id = a.friend_id AND b.friend_id = a.user_id
WHERE b.id IS NULL`)
}

func (m *MySQLStore) count(ctx context.Context, query string) (int64, error) {
	var n int64
	if err := m.db.QueryRowContext(ctx, query).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

func (m *MySQLStore) exec(ctx context.Context, query string) (int64, error) {
	res, err := m.db.ExecContext(ctx, query)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("rows affected: %w", err)
	}
	return n, nil
}
