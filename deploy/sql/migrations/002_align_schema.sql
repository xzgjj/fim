-- 002_align_schema.sql
-- 幂等迁移：对齐基线 SQL 与在线库（五库 outbox、fim_conversation 核心表、
-- fim_auth 活跃会话唯一约束、消息幂等键与文件引用生成列、P1-8 索引）。
-- 执行前需备份；脚本只清洗结构约束相关 NULL/重复，不删除业务行。
USE fim_conversation;
DROP PROCEDURE IF EXISTS _fim_migrate_002;
DELIMITER $$
CREATE PROCEDURE _fim_migrate_002()
BEGIN
  DECLARE db VARCHAR(64);
  DECLARE done INT DEFAULT 0;
  DECLARE has_col INT DEFAULT 0;
  DECLARE has_idx INT DEFAULT 0;
  DECLARE db_cursor CURSOR FOR
    SELECT SCHEMA_NAME FROM information_schema.SCHEMATA
    WHERE SCHEMA_NAME IN ('fim_auth','fim_user','fim_conversation','fim_group','fim_file')
    ORDER BY SCHEMA_NAME;
  DECLARE CONTINUE HANDLER FOR NOT FOUND SET done = 1;

  -- 1) 五库 outbox 统一结构
  OPEN db_cursor;
  outbox_loop: LOOP
    FETCH db_cursor INTO db;
    IF done = 1 THEN LEAVE outbox_loop; END IF;
    SET @cnt = (SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA = db AND TABLE_NAME = 'outbox_event');
    IF @cnt > 0 THEN
      SET @cnt = (SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = db AND TABLE_NAME = 'outbox_event' AND COLUMN_NAME = 'next_retry_at');
      IF @cnt = 0 THEN
        SET @s = CONCAT('ALTER TABLE `', db, '`.outbox_event ADD COLUMN next_retry_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT ''下次可重试时间''');
        PREPARE st FROM @s; EXECUTE st; DEALLOCATE PREPARE st;
      END IF;
      SET @cnt = (SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = db AND TABLE_NAME = 'outbox_event' AND COLUMN_NAME = 'locked_until');
      IF @cnt = 0 THEN
        SET @s = CONCAT('ALTER TABLE `', db, '`.outbox_event ADD COLUMN locked_until DATETIME(3) NULL DEFAULT NULL COMMENT ''认领租约到期时间''');
        PREPARE st FROM @s; EXECUTE st; DEALLOCATE PREPARE st;
      END IF;

      SET @s = CONCAT('UPDATE `', db, '`.outbox_event SET event_id = COALESCE(NULLIF(event_id, ''''), UUID()), topic = COALESCE(topic, ''''), msg_key = COALESCE(msg_key, ''''), payload = COALESCE(payload, JSON_OBJECT()), status = COALESCE(status, 0), retry_count = COALESCE(retry_count, 0), created_at = COALESCE(created_at, CURRENT_TIMESTAMP(3)), next_retry_at = COALESCE(next_retry_at, created_at, CURRENT_TIMESTAMP(3)) WHERE event_id IS NULL OR event_id = '''' OR topic IS NULL OR msg_key IS NULL OR payload IS NULL OR status IS NULL OR retry_count IS NULL OR created_at IS NULL OR next_retry_at IS NULL');
      PREPARE st FROM @s; EXECUTE st; DEALLOCATE PREPARE st;
      SET @s = CONCAT('UPDATE `', db, '`.outbox_event SET status = 0 WHERE status NOT IN (0,1,2,3)');
      PREPARE st FROM @s; EXECUTE st; DEALLOCATE PREPARE st;

      SET @s = CONCAT('ALTER TABLE `', db, '`.outbox_event MODIFY event_id VARCHAR(36) NOT NULL, MODIFY topic VARCHAR(128) NOT NULL, MODIFY msg_key VARCHAR(128) NOT NULL DEFAULT '''', MODIFY payload JSON NOT NULL, MODIFY status TINYINT NOT NULL DEFAULT 0 COMMENT ''0=pending 1=published 2=failed 3=dlq_sent'', MODIFY retry_count INT NOT NULL DEFAULT 0, MODIFY created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3), MODIFY published_at DATETIME(3) NULL DEFAULT NULL, MODIFY next_retry_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT ''下次可重试时间'', MODIFY locked_until DATETIME(3) NULL DEFAULT NULL COMMENT ''认领租约到期时间''');
      PREPARE st FROM @s; EXECUTE st; DEALLOCATE PREPARE st;

      SET @cnt = (SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = db AND TABLE_NAME = 'outbox_event' AND INDEX_NAME = 'idx_claim');
      IF @cnt = 0 THEN
        SET @s = CONCAT('ALTER TABLE `', db, '`.outbox_event ADD KEY idx_claim (status, next_retry_at, id)');
        PREPARE st FROM @s; EXECUTE st; DEALLOCATE PREPARE st;
      END IF;
      SET @cnt = (SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = db AND TABLE_NAME = 'outbox_event' AND INDEX_NAME = 'idx_published');
      IF @cnt = 0 THEN
        SET @s = CONCAT('ALTER TABLE `', db, '`.outbox_event ADD KEY idx_published (status, published_at)');
        PREPARE st FROM @s; EXECUTE st; DEALLOCATE PREPARE st;
      END IF;
      SET @cnt = (SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = db AND TABLE_NAME = 'outbox_event' AND INDEX_NAME = 'uk_event_id');
      IF @cnt = 0 THEN
        SET @s = CONCAT('ALTER TABLE `', db, '`.outbox_event ADD UNIQUE KEY uk_event_id (event_id)');
        PREPARE st FROM @s; EXECUTE st; DEALLOCATE PREPARE st;
      END IF;
      SET @cnt = (SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = db AND TABLE_NAME = 'outbox_event' AND INDEX_NAME IN ('idx_status_id','idx_status_created'));
      IF @cnt > 0 THEN
        SET @s = CONCAT('ALTER TABLE `', db, '`.outbox_event DROP INDEX idx_status_id, DROP INDEX idx_status_created');
        -- 两条旧索引可能只存在其一，改为分别判断
        SET @cnt = (SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = db AND TABLE_NAME = 'outbox_event' AND INDEX_NAME = 'idx_status_id');
        IF @cnt > 0 THEN
          SET @s = CONCAT('ALTER TABLE `', db, '`.outbox_event DROP INDEX idx_status_id');
          PREPARE st FROM @s; EXECUTE st; DEALLOCATE PREPARE st;
        END IF;
        SET @cnt = (SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = db AND TABLE_NAME = 'outbox_event' AND INDEX_NAME = 'idx_status_created');
        IF @cnt > 0 THEN
          SET @s = CONCAT('ALTER TABLE `', db, '`.outbox_event DROP INDEX idx_status_created');
          PREPARE st FROM @s; EXECUTE st; DEALLOCATE PREPARE st;
        END IF;
      END IF;
    END IF;
  END LOOP;
  CLOSE db_cursor;
  SET done = 0;

  -- 2) fim_conversation 核心表 NOT NULL、默认值与 ON UPDATE
  UPDATE fim_conversation.conversation SET
    type = COALESCE(type, 1), unique_key = COALESCE(unique_key, ''), group_id = COALESCE(group_id, 0),
    last_seq = COALESCE(last_seq, 0), last_message_id = COALESCE(last_message_id, 0),
    last_message_at = COALESCE(last_message_at, CURRENT_TIMESTAMP(3)), status = COALESCE(status, 0),
    created_at = COALESCE(created_at, CURRENT_TIMESTAMP(3)), updated_at = COALESCE(updated_at, CURRENT_TIMESTAMP(3));
  ALTER TABLE fim_conversation.conversation
    MODIFY id BIGINT UNSIGNED NOT NULL,
    MODIFY type TINYINT NOT NULL DEFAULT 1 COMMENT '1=单聊 2=群聊',
    MODIFY unique_key VARCHAR(128) NOT NULL DEFAULT '' COMMENT '单聊 s:<min>:<max>',
    MODIFY group_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
    MODIFY last_seq BIGINT NOT NULL DEFAULT 0,
    MODIFY last_message_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
    MODIFY last_message_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    MODIFY status TINYINT NOT NULL DEFAULT 0 COMMENT '0=正常 1=解散',
    MODIFY created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    MODIFY updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3);

  UPDATE fim_conversation.conversation_member SET
    conversation_id = COALESCE(conversation_id, 0), user_id = COALESCE(user_id, 0),
    read_seq = COALESCE(read_seq, 0), pinned = COALESCE(pinned, 0), status = COALESCE(status, 0),
    joined_at = COALESCE(joined_at, CURRENT_TIMESTAMP(3)), updated_at = COALESCE(updated_at, CURRENT_TIMESTAMP(3));
  ALTER TABLE fim_conversation.conversation_member
    MODIFY id BIGINT UNSIGNED NOT NULL,
    MODIFY conversation_id BIGINT UNSIGNED NOT NULL,
    MODIFY user_id BIGINT UNSIGNED NOT NULL,
    MODIFY read_seq BIGINT NOT NULL DEFAULT 0,
    MODIFY pinned TINYINT NOT NULL DEFAULT 0,
    MODIFY pinned_at DATETIME(3) NULL DEFAULT NULL,
    MODIFY status TINYINT NOT NULL DEFAULT 0 COMMENT '0=正常 1=已删除/已退群',
    MODIFY joined_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    MODIFY updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3);

  UPDATE fim_conversation.message SET
    conversation_id = COALESCE(conversation_id, 0), seq = COALESCE(seq, 0), sender_id = COALESCE(sender_id, 0),
    msg_type = COALESCE(msg_type, 1), content = COALESCE(content, JSON_OBJECT()),
    client_msg_id = COALESCE(client_msg_id, ''), reply_to_id = COALESCE(reply_to_id, 0), status = COALESCE(status, 0),
    created_at = COALESCE(created_at, CURRENT_TIMESTAMP(3)), updated_at = COALESCE(updated_at, CURRENT_TIMESTAMP(3));
  ALTER TABLE fim_conversation.message
    MODIFY id BIGINT UNSIGNED NOT NULL,
    MODIFY conversation_id BIGINT UNSIGNED NOT NULL,
    MODIFY seq BIGINT NOT NULL,
    MODIFY sender_id BIGINT UNSIGNED NOT NULL,
    MODIFY msg_type TINYINT NOT NULL DEFAULT 1,
    MODIFY content JSON NOT NULL,
    MODIFY client_msg_id VARCHAR(64) NOT NULL DEFAULT '',
    MODIFY reply_to_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
    MODIFY status TINYINT NOT NULL DEFAULT 0 COMMENT '0=正常 1=已撤回',
    MODIFY created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    MODIFY updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    MODIFY recalled_at DATETIME(3) NULL DEFAULT NULL;

  SET @cnt = (SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = 'fim_conversation' AND TABLE_NAME = 'message' AND COLUMN_NAME = 'file_ref_id');
  IF @cnt = 0 THEN
    ALTER TABLE fim_conversation.message ADD COLUMN file_ref_id BIGINT UNSIGNED GENERATED ALWAYS AS (CAST(JSON_UNQUOTE(JSON_EXTRACT(content, '$.fileId')) AS UNSIGNED)) STORED AFTER recalled_at;
  END IF;
  SET @cnt = (SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = 'fim_conversation' AND TABLE_NAME = 'message' AND INDEX_NAME = 'idx_file_ref');
  IF @cnt = 0 THEN
    ALTER TABLE fim_conversation.message ADD KEY idx_file_ref (file_ref_id);
  END IF;
  SET @cnt = (SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = 'fim_conversation' AND TABLE_NAME = 'message' AND INDEX_NAME = 'idx_conv_seq');
  IF @cnt > 0 THEN
    ALTER TABLE fim_conversation.message DROP INDEX idx_conv_seq;
  END IF;
  SET @cnt = (SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = 'fim_conversation' AND TABLE_NAME = 'message' AND INDEX_NAME = 'uk_sender_client');
  IF @cnt > 0 THEN
    ALTER TABLE fim_conversation.message DROP INDEX uk_sender_client;
  END IF;
  SET @cnt = (SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = 'fim_conversation' AND TABLE_NAME = 'message' AND INDEX_NAME = 'uk_conv_sender_client');
  IF @cnt = 0 THEN
    ALTER TABLE fim_conversation.message ADD UNIQUE KEY uk_conv_sender_client (conversation_id, sender_id, client_msg_id);
  END IF;

  -- 3) fim_auth 活跃会话唯一约束与 P1-8 索引
  SET @cnt = (SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = 'fim_auth' AND TABLE_NAME = 'auth_session' AND COLUMN_NAME = 'active_key');
  IF @cnt = 0 THEN
    ALTER TABLE fim_auth.auth_session ADD COLUMN active_key TINYINT GENERATED ALWAYS AS (CASE WHEN status = 0 THEN 1 ELSE NULL END) STORED AFTER status;
  END IF;
  SET @cnt = (SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = 'fim_auth' AND TABLE_NAME = 'auth_session' AND INDEX_NAME = 'uk_active_device');
  IF @cnt = 0 THEN
    ALTER TABLE fim_auth.auth_session ADD UNIQUE KEY uk_active_device (user_id, device_id, active_key);
  END IF;
  SET @cnt = (SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = 'fim_auth' AND TABLE_NAME = 'auth_session' AND INDEX_NAME = 'idx_expires_at');
  IF @cnt > 0 THEN
    ALTER TABLE fim_auth.auth_session DROP INDEX idx_expires_at;
  END IF;
  SET @cnt = (SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = 'fim_auth' AND TABLE_NAME = 'auth_session' AND INDEX_NAME = 'idx_expires_status');
  IF @cnt = 0 THEN
    ALTER TABLE fim_auth.auth_session ADD KEY idx_expires_status (expires_at, status);
  END IF;
  SET @cnt = (SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = 'fim_auth' AND TABLE_NAME = 'auth_session' AND INDEX_NAME = 'idx_user_status_expires');
  IF @cnt = 0 THEN
    ALTER TABLE fim_auth.auth_session ADD KEY idx_user_status_expires (user_id, status, expires_at);
  END IF;
  SET @cnt = (SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = 'fim_auth' AND TABLE_NAME = 'auth_account' AND INDEX_NAME = 'idx_status_created');
  IF @cnt = 0 THEN
    ALTER TABLE fim_auth.auth_account ADD KEY idx_status_created (status, created_at);
  END IF;

  -- 4) 其余 P1-8 索引
  SET @cnt = (SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = 'fim_user' AND TABLE_NAME = 'user' AND INDEX_NAME = 'idx_deleted_at');
  IF @cnt = 0 THEN
    ALTER TABLE fim_user.`user` ADD KEY idx_deleted_at (deleted_at);
  END IF;
  SET @cnt = (SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = 'fim_group' AND TABLE_NAME = 'group_member' AND INDEX_NAME = 'idx_group_role_joined');
  IF @cnt = 0 THEN
    ALTER TABLE fim_group.group_member ADD KEY idx_group_role_joined (group_id, role, joined_at);
  END IF;
END$$
DELIMITER ;
CALL _fim_migrate_002();
DROP PROCEDURE _fim_migrate_002;