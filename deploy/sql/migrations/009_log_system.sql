-- spec5-1/spec5-2 存量环境幂等补建 fim_log / fim_system 表。
CREATE DATABASE IF NOT EXISTS fim_log DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
CREATE DATABASE IF NOT EXISTS fim_system DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;

USE fim_log;

CREATE TABLE IF NOT EXISTS log_event (
  id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  event_id    VARCHAR(36)     NOT NULL,
  category    VARCHAR(32)     NOT NULL COMMENT 'service/client/audit/login/operation',
  service     VARCHAR(64)     NOT NULL DEFAULT '',
  level       VARCHAR(16)     NOT NULL DEFAULT 'info',
  event_type  VARCHAR(128)    NOT NULL,
  trace_id    VARCHAR(64)     NOT NULL DEFAULT '',
  user_id     BIGINT UNSIGNED NOT NULL DEFAULT 0,
  ip          VARCHAR(64)     NOT NULL DEFAULT '',
  source      VARCHAR(32)     NOT NULL DEFAULT 'service',
  detail      JSON            NOT NULL,
  occurred_at DATETIME(3)     NOT NULL,
  created_at  DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  UNIQUE KEY uk_event_id (event_id),
  KEY idx_category_created (category, created_at),
  KEY idx_user_created (user_id, created_at),
  KEY idx_trace (trace_id),
  KEY idx_created (created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS operation_audit (
  id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  actor_id    BIGINT UNSIGNED NOT NULL DEFAULT 0,
  actor_role  VARCHAR(32)     NOT NULL DEFAULT '',
  action      VARCHAR(64)     NOT NULL,
  target_type VARCHAR(64)     NOT NULL DEFAULT '',
  target_id   BIGINT UNSIGNED NOT NULL DEFAULT 0,
  detail      JSON            NOT NULL,
  ip          VARCHAR(64)     NOT NULL DEFAULT '',
  user_agent  VARCHAR(255)    NOT NULL DEFAULT '',
  created_at  DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  KEY idx_actor_created (actor_id, created_at),
  KEY idx_target (target_type, target_id),
  KEY idx_action_created (action, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

USE fim_system;

CREATE TABLE IF NOT EXISTS sys_admin (
  id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  username      VARCHAR(64)     NOT NULL,
  password_hash VARCHAR(100)    NOT NULL,
  role          VARCHAR(16)     NOT NULL DEFAULT 'operator',
  status        TINYINT         NOT NULL DEFAULT 0,
  last_login_at DATETIME(3)     NULL DEFAULT NULL,
  created_at    DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at    DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  UNIQUE KEY uk_username (username)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS sys_config (
  config_key   VARCHAR(128) NOT NULL,
  config_value JSON         NOT NULL,
  description  VARCHAR(255) NOT NULL DEFAULT '',
  updated_by   BIGINT UNSIGNED NOT NULL DEFAULT 0,
  updated_at   DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (config_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS sys_announcement (
  id           BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  title        VARCHAR(128)    NOT NULL,
  content      TEXT            NOT NULL,
  status       TINYINT         NOT NULL DEFAULT 0,
  publisher_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
  published_at DATETIME(3)     NULL DEFAULT NULL,
  created_at   DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at   DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  KEY idx_status_published (status, published_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS stat_daily (
  stat_date       DATE         NOT NULL,
  new_user_cnt    BIGINT       NOT NULL DEFAULT 0,
  active_user_cnt BIGINT       NOT NULL DEFAULT 0,
  message_cnt     BIGINT       NOT NULL DEFAULT 0,
  group_cnt       BIGINT       NOT NULL DEFAULT 0,
  file_cnt        BIGINT       NOT NULL DEFAULT 0,
  recall_cnt      BIGINT       NOT NULL DEFAULT 0,
  updated_at      DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (stat_date)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- system 服务审计事件经本库 outbox 中继到 im.log.service。
CREATE TABLE IF NOT EXISTS outbox_event (
  id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  event_id      VARCHAR(36)     NOT NULL,
  topic         VARCHAR(128)    NOT NULL,
  msg_key       VARCHAR(128)    NOT NULL DEFAULT '',
  payload       JSON            NOT NULL,
  status        TINYINT         NOT NULL DEFAULT 0,
  retry_count   INT             NOT NULL DEFAULT 0,
  created_at    DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  published_at  DATETIME(3)     NULL DEFAULT NULL,
  next_retry_at DATETIME(3)     NULL DEFAULT NULL,
  locked_until  DATETIME(3)     NULL DEFAULT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_event_id (event_id),
  KEY idx_claim (status, next_retry_at, id),
  KEY idx_published (status, published_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
-- 默认超级管理员（dev 初始口令 fim-admin-dev-2026，部署后须立即修改）
INSERT IGNORE INTO fim_system.sys_admin (id, username, password_hash, role, status, created_at, updated_at)
VALUES (1, 'admin', '$2a$10$2XC/I60xvxr7gnOt.FcfsuKr8d6dupwFmCige7ME6veL3zgIiZi6K', 'super', 0, NOW(3), NOW(3));
