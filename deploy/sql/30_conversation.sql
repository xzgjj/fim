-- FIM 会话与消息核心（spec2-1）schema: fim_conversation
USE fim_conversation;

-- ngram 全文索引配套空停用词表：默认单字母停用词会误过滤英文 ngram 词元。
CREATE TABLE IF NOT EXISTS _fim_ft_stopwords (
  value VARCHAR(30) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
SET SESSION innodb_ft_user_stopword_table = 'fim_conversation/_fim_ft_stopwords';

CREATE TABLE IF NOT EXISTS conversation (
  id BIGINT UNSIGNED NOT NULL,
  type TINYINT NOT NULL COMMENT '1=单聊 2=群聊',
  unique_key VARCHAR(128) NOT NULL DEFAULT '' COMMENT '单聊 s:<min>:<max>',
  group_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
  last_seq BIGINT NOT NULL DEFAULT 0,
  last_message_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
  last_message_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  status TINYINT NOT NULL DEFAULT 0 COMMENT '0=正常 1=解散',
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  UNIQUE KEY uk_unique_key (unique_key),
  KEY idx_group (group_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS conversation_member (
  id BIGINT UNSIGNED NOT NULL,
  conversation_id BIGINT UNSIGNED NOT NULL,
  user_id BIGINT UNSIGNED NOT NULL,
  read_seq BIGINT NOT NULL DEFAULT 0,
  pinned TINYINT NOT NULL DEFAULT 0,
  pinned_at DATETIME(3) NULL DEFAULT NULL,
  last_message_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '冗余会话尾消息时间，支撑成员列表排序',
  status TINYINT NOT NULL DEFAULT 0 COMMENT '0=正常 1=已删除/已退群',
  joined_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  UNIQUE KEY uk_conv_user (conversation_id, user_id),
  KEY idx_user_status (user_id, status),
  KEY idx_member_list (user_id, status, pinned, pinned_at, last_message_at, conversation_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS message (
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
  updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  recalled_at DATETIME(3) NULL DEFAULT NULL,
  edited_at DATETIME(3) NULL DEFAULT NULL COMMENT '最后编辑时间（仅文本消息，24h 内可编辑）',
  -- 文件引用冗余列（spec4-5/4-6）：供文件访问校验与引用检查走索引，避免全表 JSON_EXTRACT
  file_ref_id BIGINT UNSIGNED GENERATED ALWAYS AS (
    CAST(JSON_UNQUOTE(JSON_EXTRACT(content, '$.fileId')) AS UNSIGNED)
  ) STORED,
  poster_ref_id BIGINT UNSIGNED GENERATED ALWAYS AS (
    CAST(JSON_UNQUOTE(JSON_EXTRACT(content, '$.posterFileId')) AS UNSIGNED)
  ) STORED,
  -- 聊天文件名称生成列：支撑名称检索走全文/前缀索引，避免 JSON_EXTRACT 全表 LIKE
  file_name VARCHAR(255) GENERATED ALWAYS AS (
    NULLIF(JSON_UNQUOTE(JSON_EXTRACT(content, '$.name')), 'NULL')
  ) STORED,
  PRIMARY KEY (id),
  UNIQUE KEY uk_conv_seq (conversation_id, seq),
  UNIQUE KEY uk_conv_sender_client (conversation_id, sender_id, client_msg_id),
  KEY idx_file_ref (file_ref_id),
  KEY idx_poster_ref (poster_ref_id),
  KEY idx_file_name (file_name),
  FULLTEXT KEY ft_file_name (file_name) WITH PARSER ngram
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- 消息冷归档（迁移 006）：结构同热表并保留文件引用生成列；归档任务计划见 006_message_archive.sql。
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
  edited_at DATETIME(3) NULL DEFAULT NULL COMMENT '最后编辑时间（仅文本消息，24h 内可编辑）',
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
-- 收藏（spec4-7）：按用户维度保存消息快照，支持跨设备同步与二次分享定位。
CREATE TABLE IF NOT EXISTS user_favorite (
  id BIGINT UNSIGNED NOT NULL,
  user_id BIGINT UNSIGNED NOT NULL,
  message_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
  conversation_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
  sender_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
  msg_type TINYINT NOT NULL DEFAULT 1,
  content JSON NOT NULL,
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  UNIQUE KEY uk_user_message (user_id, message_id),
  KEY idx_user_created (user_id, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
