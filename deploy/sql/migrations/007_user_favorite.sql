-- 007: 补齐收藏表 user_favorite（spec4-7 收藏功能依赖；旧库升级缺失该表时幂等创建）。
USE fim_conversation;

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