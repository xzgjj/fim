-- 005_outbox_next_retry_nullable.sql
-- 幂等迁移：outbox_event.next_retry_at 统一为 DATETIME(3) NULL DEFAULT NULL。
-- NULL 表示立即可认领；投递成功/DLQ 成功后由中继器清回 NULL。
USE fim_auth;
DROP PROCEDURE IF EXISTS _fim_migrate_005;
DELIMITER $$
CREATE PROCEDURE _fim_migrate_005()
BEGIN
  DECLARE db VARCHAR(64);
  DECLARE done INT DEFAULT 0;
  DECLARE db_cursor CURSOR FOR
    SELECT SCHEMA_NAME FROM information_schema.SCHEMATA
    WHERE SCHEMA_NAME IN ('fim_auth','fim_user','fim_conversation','fim_group','fim_file')
    ORDER BY SCHEMA_NAME;
  DECLARE CONTINUE HANDLER FOR NOT FOUND SET done = 1;
  OPEN db_cursor;
  ob_loop: LOOP
    FETCH db_cursor INTO db;
    IF done = 1 THEN LEAVE ob_loop; END IF;
    SET @s = CONCAT('ALTER TABLE `', db, '`.outbox_event MODIFY next_retry_at DATETIME(3) NULL DEFAULT NULL COMMENT ''下次可重试时间''');
    PREPARE st FROM @s; EXECUTE st; DEALLOCATE PREPARE st;
  END LOOP;
  CLOSE db_cursor;
END$$
DELIMITER ;
CALL _fim_migrate_005();
DROP PROCEDURE IF EXISTS _fim_migrate_005;