-- 006: 消息冷归档表与归档方案（仅建表，不自动搬迁现有数据）。
--
-- 归档触发与执行方案：
-- 1. 触发条件：message 热表超过 1000 万行或最老消息 created_at 超过 180 天（可按产品保留期调整）。
-- 2. 迁移批次：低峰期按 (created_at, id) 游标每批 1000 条；同事务先 INSERT IGNORE 到 message_archive，
--    仅按已确认写入归档表的 id 且 created_at < cutoff 删除热表对应行，并校验两边归档集合一致。
-- 3. 一致性：收藏表 user_favorite 保存消息快照，不受搬迁影响；归档表保留 file_ref_id/poster_ref_id，
--    启用归档历史查询前需让 IsFileReferenced/CanAccessFile 同时覆盖 message_archive。
-- 4. 冷存储：归档表保留 2 年后导出对象存储并清理；任务使用最小权限账号，不持有长事务。
USE fim_conversation;

CREATE TABLE IF NOT EXISTS message_archive (
  id BIGINT UNSIGNED NOT NULL,
  conversation_id BIGINT UNSIGNED NOT NULL,
  seq BIGINT NOT NULL,
  sender_id BIGINT UNSIGNED NOT NULL,
  msg_type TINYINT NOT NULL DEFAULT 1,
  content JSON NOT NULL,
  client_msg_id VARCHAR(64) NOT NULL DEFAULT '',
  reply_to_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
  status TINYINT NOT NULL DEFAULT 0 COMMENT '0=正常 1=已撤回',
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  recalled_at DATETIME(3) NULL DEFAULT NULL,
  file_ref_id BIGINT UNSIGNED GENERATED ALWAYS AS (
    CAST(JSON_UNQUOTE(JSON_EXTRACT(content, '$.fileId')) AS UNSIGNED)
  ) STORED,
  poster_ref_id BIGINT UNSIGNED GENERATED ALWAYS AS (
    CAST(JSON_UNQUOTE(JSON_EXTRACT(content, '$.posterFileId')) AS UNSIGNED)
  ) STORED,
  archived_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  UNIQUE KEY uk_archive_conv_seq (conversation_id, seq),
  KEY idx_archive_created (created_at, id),
  KEY idx_archive_file_ref (file_ref_id),
  KEY idx_archive_poster_ref (poster_ref_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- 兼容早期已按非唯一索引建立归档表的环境，幂等收敛到唯一键。
SET @has_archive_uk := (
  SELECT COUNT(*) FROM information_schema.statistics
  WHERE table_schema = DATABASE() AND table_name = 'message_archive'
    AND index_name = 'uk_archive_conv_seq'
);
SET @sql := IF(@has_archive_uk = 0,
  'ALTER TABLE message_archive ADD UNIQUE KEY uk_archive_conv_seq (conversation_id, seq)',
  'DO 0');
PREPARE stmt FROM @sql;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

SET @has_archive_old_idx := (
  SELECT COUNT(*) FROM information_schema.statistics
  WHERE table_schema = DATABASE() AND table_name = 'message_archive'
    AND index_name = 'idx_archive_conv_seq'
);
SET @sql := IF(@has_archive_old_idx > 0,
  'ALTER TABLE message_archive DROP KEY idx_archive_conv_seq',
  'DO 0');
PREPARE stmt FROM @sql;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;