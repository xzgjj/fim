-- 003_conversation_refs_list.sql
-- 幂等迁移：message.poster_ref_id 生成列与索引；conversation_member 冗余
-- last_message_at 及成员列表排序索引，消除会话列表 temporary/filesort。
USE fim_conversation;
DROP PROCEDURE IF EXISTS _fim_migrate_003;
DELIMITER $$
CREATE PROCEDURE _fim_migrate_003()
BEGIN
  IF NOT EXISTS (SELECT 1 FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = 'fim_conversation' AND TABLE_NAME = 'message' AND COLUMN_NAME = 'poster_ref_id') THEN
    ALTER TABLE fim_conversation.message
      ADD COLUMN poster_ref_id BIGINT UNSIGNED GENERATED ALWAYS AS (CAST(JSON_UNQUOTE(JSON_EXTRACT(content, '$.posterFileId')) AS UNSIGNED)) STORED AFTER file_ref_id;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = 'fim_conversation' AND TABLE_NAME = 'message' AND INDEX_NAME = 'idx_poster_ref') THEN
    ALTER TABLE fim_conversation.message ADD KEY idx_poster_ref (poster_ref_id);
  END IF;
  IF NOT EXISTS (SELECT 1 FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = 'fim_conversation' AND TABLE_NAME = 'conversation_member' AND COLUMN_NAME = 'last_message_at') THEN
    ALTER TABLE fim_conversation.conversation_member
      ADD COLUMN last_message_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '冗余会话尾消息时间，支撑成员列表排序' AFTER pinned_at;
  END IF;
  UPDATE fim_conversation.conversation_member AS m
    JOIN fim_conversation.conversation AS c ON c.id = m.conversation_id
    SET m.last_message_at = c.last_message_at
    WHERE m.last_message_at <> c.last_message_at;
  IF NOT EXISTS (SELECT 1 FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = 'fim_conversation' AND TABLE_NAME = 'conversation_member' AND INDEX_NAME = 'idx_member_list') THEN
    ALTER TABLE fim_conversation.conversation_member ADD KEY idx_member_list (user_id, status, pinned, pinned_at, last_message_at, conversation_id);
  END IF;
END$$
DELIMITER ;
CALL _fim_migrate_003();
DROP PROCEDURE _fim_migrate_003;