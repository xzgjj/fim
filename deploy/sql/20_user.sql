-- spec1-2 用户服务最小表（fim_user）
USE fim_user;

-- 状态：0=正常 1=封禁；逻辑删除使用 deleted_at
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
  KEY idx_status (status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;