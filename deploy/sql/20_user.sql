-- FIM 用户服务（fim_user）：spec1-2 最小表 + spec3-1 关系链
USE fim_user;

-- 状态：0=正常 1=封禁；逻辑删除使用 deleted_at
-- ngram 全文索引配套空停用词表：默认单字母停用词会误过滤英文 ngram 词元。
CREATE TABLE IF NOT EXISTS _fim_ft_stopwords (
  value VARCHAR(30) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
SET SESSION innodb_ft_user_stopword_table = 'fim_user/_fim_ft_stopwords';
CREATE TABLE IF NOT EXISTS `user` (
  id             BIGINT UNSIGNED NOT NULL,
  account        VARCHAR(64)     NOT NULL,
  nickname       VARCHAR(64)     NOT NULL,
  avatar_file_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
  signature      VARCHAR(255)    NOT NULL DEFAULT '',
  gender         TINYINT         NOT NULL DEFAULT 0,
  status         TINYINT         NOT NULL DEFAULT 0,
  created_at     DATETIME(3)     NOT NULL,
  updated_at     DATETIME(3)     NOT NULL,
  deleted_at     DATETIME(3)     NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_account (account),
  KEY idx_status (status),
  KEY idx_deleted_at (deleted_at),
  KEY idx_nickname (nickname),
  FULLTEXT KEY ft_account_nickname (account, nickname) WITH PARSER ngram
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- spec3-1 好友申请：active_key 仅在 status=0 时为 "from:to"，终态置 NULL，
-- 借助唯一索引保证同向仅一条待处理申请且保留历史记录
CREATE TABLE IF NOT EXISTS friend_request (
  id BIGINT UNSIGNED NOT NULL,
  from_user_id BIGINT UNSIGNED NOT NULL,
  to_user_id BIGINT UNSIGNED NOT NULL,
  message VARCHAR(255) NOT NULL DEFAULT '',
  status TINYINT NOT NULL DEFAULT 0 COMMENT '0=待处理 1=同意 2=拒绝 3=撤回 4=过期',
  active_key VARCHAR(64) NULL DEFAULT NULL,
  created_at DATETIME(3) NOT NULL,
  handled_at DATETIME(3) NULL DEFAULT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_pending (active_key),
  KEY idx_from_status (from_user_id, status),
  KEY idx_to_status (to_user_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- spec3-1 好友关系（双向两行）
CREATE TABLE IF NOT EXISTS user_friend (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  user_id BIGINT UNSIGNED NOT NULL,
  friend_id BIGINT UNSIGNED NOT NULL,
  alias VARCHAR(64) NOT NULL DEFAULT '',
  created_at DATETIME(3) NOT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_user_friend (user_id, friend_id),
  KEY idx_friend (friend_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- spec3-1 黑名单
CREATE TABLE IF NOT EXISTS user_block (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  user_id BIGINT UNSIGNED NOT NULL,
  blocked_user_id BIGINT UNSIGNED NOT NULL,
  created_at DATETIME(3) NOT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_user_blocked (user_id, blocked_user_id),
  KEY idx_blocked (blocked_user_id)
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
  next_retry_at DATETIME(3)     NULL DEFAULT NULL COMMENT '下次可重试时间',
  locked_until  DATETIME(3)     NULL DEFAULT NULL COMMENT '认领租约到期时间',
  PRIMARY KEY (id),
  UNIQUE KEY uk_event_id (event_id),
  KEY idx_claim (status, next_retry_at, id),
  KEY idx_published (published_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;