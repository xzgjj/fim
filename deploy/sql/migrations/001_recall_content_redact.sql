-- P0-4 撤回消息正文擦除（幂等）
-- 仅把历史已撤回消息的 content 替换为占位空对象；正常消息不受影响。
USE fim_conversation;

UPDATE message
SET content = JSON_OBJECT()
WHERE status = 1
  AND content <> JSON_OBJECT();