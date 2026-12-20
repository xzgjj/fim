-- FIM 群组服务（fim_group）：spec3-2 群组、成员、入群申请、公告与 outbox
USE fim_group;

-- ngram 全文索引配套空停用词表：默认单字母停用词会误过滤英文 ngram 词元。
CREATE TABLE IF NOT EXISTS _fim_ft_stopwords (
  value VARCHAR(30) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
SET SESSION innodb_ft_user_stopword_table = 'fim_group/_fim_ft_stopwords';

-- 状态：0=正常 1=已解散 2=已封禁
CREATE TABLE IF NOT EXISTS group_info (
  id BIGINT UNSIGNED NOT NULL,
  group_no VARCHAR(16) NOT NULL,
  conversation_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
  name VARCHAR(64) NOT NULL DEFAULT '',
  avatar_file_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
  owner_id BIGINT UNSIGNED NOT NULL,
  member_count INT NOT NULL DEFAULT 1,
  max_member INT NOT NULL DEFAULT 500,
  mute_all TINYINT NOT NULL DEFAULT 0,
  status TINYINT NOT NULL DEFAULT 0,
  ban_reason VARCHAR(255) NOT NULL DEFAULT '',
  created_at DATETIME(3) NOT NULL,
  updated_at DATETIME(3) NOT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_group_no (group_no),
  KEY idx_conversation (conversation_id),
  KEY idx_owner (owner_id),
  KEY idx_status (status),
  KEY idx_name (name),
  FULLTEXT KEY ft_name_no (name, group_no) WITH PARSER ngram
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- 角色：1=群主 2=管理员 3=普通成员；状态：0=在群 1=已退群 2=被踢出
CREATE TABLE IF NOT EXISTS group_member (
  id BIGINT UNSIGNED NOT NULL,
  group_id BIGINT UNSIGNED NOT NULL,
  user_id BIGINT UNSIGNED NOT NULL,
  role TINYINT NOT NULL DEFAULT 3,
  status TINYINT NOT NULL DEFAULT 0,
  mute_until DATETIME(3) NULL DEFAULT NULL,
  nickname_in_group VARCHAR(64) NOT NULL DEFAULT '',
  joined_at DATETIME(3) NOT NULL,
  updated_at DATETIME(3) NOT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_group_user (group_id, user_id),
  KEY idx_user_status (user_id, status),
  KEY idx_group_role_joined (group_id, role, joined_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- 入群申请：active_key 仅在 status=0 时为 "group:user"，终态置 NULL
CREATE TABLE IF NOT EXISTS group_join_request (
  id BIGINT UNSIGNED NOT NULL,
  group_id BIGINT UNSIGNED NOT NULL,
  user_id BIGINT UNSIGNED NOT NULL,
  inviter_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
  message VARCHAR(255) NOT NULL DEFAULT '',
  status TINYINT NOT NULL DEFAULT 0 COMMENT '0=待处理 1=同意 2=拒绝',
  active_key VARCHAR(64) NULL DEFAULT NULL,
  created_at DATETIME(3) NOT NULL,
  handled_at DATETIME(3) NULL DEFAULT NULL,
  handled_by BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (id),
  UNIQUE KEY uk_pending (active_key),
  KEY idx_group_status (group_id, status),
  KEY idx_user_status (user_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS group_notice (
  id BIGINT UNSIGNED NOT NULL,
  group_id BIGINT UNSIGNED NOT NULL,
  publisher_id BIGINT UNSIGNED NOT NULL,
  content VARCHAR(1000) NOT NULL,
  created_at DATETIME(3) NOT NULL,
  PRIMARY KEY (id),
  KEY idx_group_created (group_id, created_at)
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