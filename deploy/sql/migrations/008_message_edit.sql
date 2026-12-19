-- 008: 为消息热表与归档表补充 edited_at（文本消息 24h 内编辑后记录最后编辑时间）。
-- 旧库升级幂等：按 information_schema.columns 判断列是否已存在。
USE fim_conversation;

SET @has_message_edited_at := (
  SELECT COUNT(*) FROM information_schema.columns
  WHERE table_schema = DATABASE() AND table_name = 'message' AND column_name = 'edited_at'
);
SET @sql := IF(@has_message_edited_at = 0,
  'ALTER TABLE message ADD COLUMN edited_at DATETIME(3) NULL DEFAULT NULL COMMENT ''最后编辑时间（仅文本消息，24h 内可编辑）'' AFTER recalled_at',
  'DO 0');
PREPARE stmt FROM @sql;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

SET @has_archive_edited_at := (
  SELECT COUNT(*) FROM information_schema.columns
  WHERE table_schema = DATABASE() AND table_name = 'message_archive' AND column_name = 'edited_at'
);
SET @sql := IF(@has_archive_edited_at = 0,
  'ALTER TABLE message_archive ADD COLUMN edited_at DATETIME(3) NULL DEFAULT NULL COMMENT ''最后编辑时间（仅文本消息，24h 内可编辑）'' AFTER recalled_at',
  'DO 0');
PREPARE stmt FROM @sql;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;