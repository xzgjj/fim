-- 010: 管理员强制首次改密标记；对既有库幂等补列。
SET @fim_has_col := (
  SELECT COUNT(*) FROM information_schema.COLUMNS
  WHERE TABLE_SCHEMA = 'fim_system'
    AND TABLE_NAME = 'sys_admin'
    AND COLUMN_NAME = 'must_change_password'
);
SET @fim_ddl := IF(@fim_has_col = 0,
  'ALTER TABLE fim_system.sys_admin ADD COLUMN must_change_password TINYINT NOT NULL DEFAULT 1 AFTER status',
  'SELECT 1');
PREPARE fim_stmt FROM @fim_ddl;
EXECUTE fim_stmt;
DEALLOCATE PREPARE fim_stmt;