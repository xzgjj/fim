-- 004_session_cleanup_index.sql
-- 幂等迁移：auth_session 终态会话清理索引。
USE fim_auth;
DROP PROCEDURE IF EXISTS _fim_migrate_004;
DELIMITER $$
CREATE PROCEDURE _fim_migrate_004()
BEGIN
  IF NOT EXISTS (SELECT 1 FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = 'fim_auth' AND TABLE_NAME = 'auth_session' AND INDEX_NAME = 'idx_status_expires') THEN
    ALTER TABLE fim_auth.auth_session ADD KEY idx_status_expires (status, expires_at);
  END IF;
END$$
DELIMITER ;
CALL _fim_migrate_004();
DROP PROCEDURE _fim_migrate_004;