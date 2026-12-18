-- FIM 文件服务（spec4-1）schema: fim_file
USE fim_file;

CREATE TABLE IF NOT EXISTS file_object (
  id BIGINT UNSIGNED NOT NULL COMMENT 'fileId',
  uploader_id BIGINT UNSIGNED NOT NULL,
  bucket VARCHAR(64) NOT NULL,
  object_key VARCHAR(128) NOT NULL COMMENT '服务端生成 UUID 对象键，不含原始文件名',
  original_name VARCHAR(255) NOT NULL COMMENT '清洗后的展示文件名',
  size BIGINT NOT NULL DEFAULT 0,
  mime VARCHAR(128) NOT NULL,
  sha256 CHAR(64) NOT NULL DEFAULT '',
  category TINYINT NOT NULL COMMENT '1=图片/头像 2=文件 3=语音 4=视频',
  status TINYINT NOT NULL DEFAULT 0 COMMENT '0=正常 1=已删除',
  object_purged TINYINT NOT NULL DEFAULT 0 COMMENT '0=对象仍在 1=对象已移除',
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  UNIQUE KEY uk_object_key (object_key),
  KEY idx_uploader (uploader_id, created_at),
  KEY idx_sha256 (sha256),
  KEY idx_status_purged (status, object_purged)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- 统一事务性 outbox（五库同构，见 spec4-5）
CREATE TABLE IF NOT EXISTS outbox_event (
  id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  event_id      VARCHAR(36)     NOT NULL,
  topic         VARCHAR(128)    NOT NULL,
  msg_key       VARCHAR(128)    NOT NULL DEFAULT '',
  payload       JSON            NOT NULL,
  status        TINYINT         NOT NULL DEFAULT 0 COMMENT '0=pending 1=published 2=failed 3=dlq_sent',
  retry_count   INT             NOT NULL DEFAULT 0,
  created_at    DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  published_at  DATETIME(3)     NULL DEFAULT NULL,
  next_retry_at DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '下次可重试时间',
  locked_until  DATETIME(3)     NULL DEFAULT NULL COMMENT '认领租约到期时间',
  PRIMARY KEY (id),
  UNIQUE KEY uk_event_id (event_id),
  KEY idx_claim (status, next_retry_at, id),
  KEY idx_published (published_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;