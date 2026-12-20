-- spec4-6 审计日志与管理/统计表（补齐审查报告 §3.4 / §4.4 缺失 schema）
-- 字段与 spec5-1（log_event）和 spec5-2（sys_*、stat_daily）对齐。
USE fim_log;

-- ngram 全文索引配套空停用词表：默认单字母停用词会误过滤英文 ngram 词元。
CREATE TABLE IF NOT EXISTS _fim_ft_stopwords (
  value VARCHAR(30) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
SET SESSION innodb_ft_user_stopword_table = 'fim_log/_fim_ft_stopwords';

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
  KEY idx_created (created_at),
  KEY idx_event_type_created (event_type, created_at),
  FULLTEXT KEY ft_event_type (event_type) WITH PARSER ngram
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

-- 管理员角色：super/operator；状态：0=正常 1=禁用
CREATE TABLE IF NOT EXISTS sys_admin (
  id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  username      VARCHAR(64)     NOT NULL,
  password_hash VARCHAR(100)    NOT NULL,
  role          VARCHAR(16)     NOT NULL DEFAULT 'operator',
  status        TINYINT         NOT NULL DEFAULT 0,
  must_change_password TINYINT  NOT NULL DEFAULT 1,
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

-- 公告状态：0=草稿 1=已发布 2=已下线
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