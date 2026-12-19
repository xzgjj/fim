-- spec1-1 账号与认证服务表（fim_auth）
USE fim_auth;

-- 状态：0=正常(active) 1=禁用(disabled) 2=待激活(pending)
CREATE TABLE IF NOT EXISTS auth_account (
  id            BIGINT UNSIGNED NOT NULL,
  user_id       BIGINT UNSIGNED NOT NULL,
  account       VARCHAR(64)     NOT NULL,
  password_hash VARCHAR(100)    NOT NULL,
  status        TINYINT         NOT NULL DEFAULT 2,
  created_at    DATETIME(3)     NOT NULL,
  updated_at    DATETIME(3)     NOT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_user_id (user_id),
  UNIQUE KEY uk_account (account),
  KEY idx_status_created (status, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- 状态：0=有效(active) 1=已登出(logout) 2=已吊销(revoked)
CREATE TABLE IF NOT EXISTS auth_session (
  id                 BIGINT UNSIGNED NOT NULL,
  user_id            BIGINT UNSIGNED NOT NULL,
  device_id          VARCHAR(64)     NOT NULL,
  device_name        VARCHAR(128)    NOT NULL DEFAULT '',
  ip                 VARCHAR(64)     NOT NULL DEFAULT '',
  user_agent         VARCHAR(255)    NOT NULL DEFAULT '',
  refresh_token_hash CHAR(64)        NOT NULL,
  expires_at         DATETIME(3)     NOT NULL,
  status             TINYINT         NOT NULL DEFAULT 0,
  -- 活跃会话唯一性数据库兜底：status=0 时为 1，其余状态为 NULL（唯一索引忽略 NULL）
  active_key         TINYINT GENERATED ALWAYS AS (CASE WHEN status = 0 THEN 1 ELSE NULL END) STORED,
  last_active_at     DATETIME(3)     NOT NULL,
  created_at         DATETIME(3)     NOT NULL,
  updated_at         DATETIME(3)     NOT NULL,
  PRIMARY KEY (id),
  KEY idx_user_device_status (user_id, device_id, status),
  UNIQUE KEY uk_active_device (user_id, device_id, active_key),
  KEY idx_user_status_expires (user_id, status, expires_at),
  KEY idx_expires_status (expires_at, status),
  KEY idx_status_expires (status, expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- 统一事务性 outbox（五库同构，见 spec4-5）：0=pending 1=published 2=failed 3=dlq_sent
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