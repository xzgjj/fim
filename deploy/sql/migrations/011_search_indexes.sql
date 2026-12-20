-- 011_search_indexes.sql
-- 幂等迁移：为聊天文件、用户、群组、日志的子串搜索补生成列/ngram 全文索引/
-- 前缀 B-tree 索引，消除 JSON_EXTRACT 与前导 % LIKE 全表扫描。
-- 关键词至少两个字母/数字走 MATCH ... AGAINST + LIKE 精确过滤，更短关键词走前缀 LIKE。

USE fim_conversation;
CREATE TABLE IF NOT EXISTS _fim_ft_stopwords (
  value VARCHAR(30) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
SET SESSION innodb_ft_user_stopword_table = 'fim_conversation/_fim_ft_stopwords';
DROP PROCEDURE IF EXISTS _fim_migrate_011_conversation;
DELIMITER $$
CREATE PROCEDURE _fim_migrate_011_conversation()
BEGIN
  IF NOT EXISTS (SELECT 1 FROM information_schema.COLUMNS
                 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'message' AND COLUMN_NAME = 'file_name') THEN
    ALTER TABLE message
      ADD COLUMN file_name VARCHAR(255) GENERATED ALWAYS AS (
        NULLIF(JSON_UNQUOTE(JSON_EXTRACT(content, '$.name')), 'NULL')
      ) STORED AFTER poster_ref_id;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM information_schema.STATISTICS
                 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'message' AND INDEX_NAME = 'idx_file_name') THEN
    ALTER TABLE message ADD KEY idx_file_name (file_name);
  END IF;
  IF NOT EXISTS (SELECT 1 FROM information_schema.STATISTICS
                 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'message' AND INDEX_NAME = 'ft_file_name') THEN
    ALTER TABLE message ADD FULLTEXT KEY ft_file_name (file_name) WITH PARSER ngram;
  END IF;
END$$
DELIMITER ;
CALL _fim_migrate_011_conversation();
DROP PROCEDURE _fim_migrate_011_conversation;

USE fim_user;
CREATE TABLE IF NOT EXISTS _fim_ft_stopwords (
  value VARCHAR(30) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
SET SESSION innodb_ft_user_stopword_table = 'fim_user/_fim_ft_stopwords';
DROP PROCEDURE IF EXISTS _fim_migrate_011_user;
DELIMITER $$
CREATE PROCEDURE _fim_migrate_011_user()
BEGIN
  IF NOT EXISTS (SELECT 1 FROM information_schema.STATISTICS
                 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'user' AND INDEX_NAME = 'idx_nickname') THEN
    ALTER TABLE `user` ADD KEY idx_nickname (nickname);
  END IF;
  IF NOT EXISTS (SELECT 1 FROM information_schema.STATISTICS
                 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'user' AND INDEX_NAME = 'ft_account_nickname') THEN
    ALTER TABLE `user` ADD FULLTEXT KEY ft_account_nickname (account, nickname) WITH PARSER ngram;
  END IF;
END$$
DELIMITER ;
CALL _fim_migrate_011_user();
DROP PROCEDURE _fim_migrate_011_user;

USE fim_group;
CREATE TABLE IF NOT EXISTS _fim_ft_stopwords (
  value VARCHAR(30) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
SET SESSION innodb_ft_user_stopword_table = 'fim_group/_fim_ft_stopwords';
DROP PROCEDURE IF EXISTS _fim_migrate_011_group;
DELIMITER $$
CREATE PROCEDURE _fim_migrate_011_group()
BEGIN
  IF NOT EXISTS (SELECT 1 FROM information_schema.STATISTICS
                 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'group_info' AND INDEX_NAME = 'idx_name') THEN
    ALTER TABLE group_info ADD KEY idx_name (name);
  END IF;
  IF NOT EXISTS (SELECT 1 FROM information_schema.STATISTICS
                 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'group_info' AND INDEX_NAME = 'ft_name_no') THEN
    ALTER TABLE group_info ADD FULLTEXT KEY ft_name_no (name, group_no) WITH PARSER ngram;
  END IF;
END$$
DELIMITER ;
CALL _fim_migrate_011_group();
DROP PROCEDURE _fim_migrate_011_group;

USE fim_log;
CREATE TABLE IF NOT EXISTS _fim_ft_stopwords (
  value VARCHAR(30) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
SET SESSION innodb_ft_user_stopword_table = 'fim_log/_fim_ft_stopwords';
DROP PROCEDURE IF EXISTS _fim_migrate_011_log;
DELIMITER $$
CREATE PROCEDURE _fim_migrate_011_log()
BEGIN
  IF NOT EXISTS (SELECT 1 FROM information_schema.STATISTICS
                 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'log_event' AND INDEX_NAME = 'idx_event_type_created') THEN
    ALTER TABLE log_event ADD KEY idx_event_type_created (event_type, created_at);
  END IF;
  IF NOT EXISTS (SELECT 1 FROM information_schema.STATISTICS
                 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'log_event' AND INDEX_NAME = 'ft_event_type') THEN
    ALTER TABLE log_event ADD FULLTEXT KEY ft_event_type (event_type) WITH PARSER ngram;
  END IF;
END$$
DELIMITER ;
CALL _fim_migrate_011_log();
DROP PROCEDURE _fim_migrate_011_log;