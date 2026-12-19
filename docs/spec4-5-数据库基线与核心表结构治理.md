# spec4-5 数据库基线与核心表结构治理（M4 / deploy/sql）

> 上游：M4；联动：spec1-1/1-2/2-1/3-1/3-2/4-1、`docs/数据库审查/00-数据库设计审查总报告.md`（§2 基线问题、§3 结构漂移、§4 索引与容量）；配套：spec4-6（账号/头像/群组/审计与系统表设计）
> 版本：v1.1｜状态：基线已整改，001～005 迁移已应用实库｜更新：2026-12-19
> 依据：审查报告对 `deploy/sql/*.sql` 与 WSL MySQL 8.4 实库的比对结论；所有 DDL 以 MySQL 8.4（`utf8mb4_0900_ai_ci`、InnoDB）为基准。

## 1.1 功能描述与示例

本 spec 解决“基线脚本不能完整导入、各库 outbox 结构漂移、核心表约束不足、索引缺失/冗余”的问题，使新环境可以从零执行 `deploy/sql/00_schemas.sql` + 各业务脚本得到一致、可用、可核验的结构；spec4-6 负责补齐本轮与后续治理相关的新表与字段设计。

整改前问题（审查报告）：

| 问题 | 位置 | 影响 |
| --- | --- | --- |
| outbox `locked_until` 行尾缺逗号 | `20_user.sql`、`30_conversation.sql`、`40_group.sql` | 新库导入语法错误 |
| outbox DDL 五库不一致 | `10_auth.sql` 用 `event_id CHAR(36)`、`u`/`topic`/`status` 索引与时间列默认值各不同 | 平台级 outbox 迁移/清理/中继逻辑难以统一 |
| 实库 conversation 三表大量列可空 | 人工建库时未完全执行基线 | 空值进入业务查询导致排序/比较异常 |
| `fim_group.group_member` 缺角色/入群时间组合索引 | `40_group.sql` | 群主/管理员按角色查询与成员排序退化为扫描 |
| `message` 文件引用只能 `JSON_EXTRACT` 扫描 | `30_conversation.sql`、文件引用校验代码 | 文件删除保护与 `CanAccessFile` 放大扫描 |
| `fim_log` / `fim_system` 空 schema | 缺 `60_*.sql` | spec5-1/5-2 无落库基础 |
| `user.deleted_at` 无索引 | `20_user.sql` | 软删除过滤/清理任务扫描 |

### 统一 outbox 契约

五个业务库（`fim_auth`、`fim_user`、`fim_conversation`、`fim_group`、`fim_file`）的 `outbox_event` 统一为下表结构，字段语义与中继器共用（状态 `0=pending 1=published 2=failed 3=dlq_sent`）：

| 字段 | 类型/默认 | 说明 |
| --- | --- | --- |
| `id` | `BIGINT UNSIGNED AUTO_INCREMENT` | 物理主键 |
| `event_id` | `VARCHAR(36) NOT NULL` | 事件唯一 ID，唯一索引 `uk_event_id` |
| `topic` | `VARCHAR(128) NOT NULL` | Kafka topic |
| `msg_key` | `VARCHAR(128) DEFAULT ''` | 分区 key |
| `payload` | `JSON NOT NULL` | 事件信封 |
| `status` | `TINYINT DEFAULT 0` | 见上状态机 |
| `retry_count` | `INT DEFAULT 0` | 重试次数 |
| `created_at` | `DATETIME(3) DEFAULT CURRENT_TIMESTAMP(3)` | 入队时间 |
| `published_at` | `DATETIME(3) NULL` | 投递成功时间 |
| `next_retry_at` | `DATETIME(3) NULL DEFAULT NULL` | 下次可重试时间；NULL 表示立即可认领，成功/DLQ 后清回 NULL |
| `locked_until` | `DATETIME(3) NULL` | 认领租约到期时间 |

索引固定为 `PRIMARY KEY(id)`、`UNIQUE uk_event_id(event_id)`、`KEY idx_claim(status, next_retry_at, id)`、`KEY idx_published(status, published_at)`；其中 `idx_claim` 支持中继器按 `status + next_retry_at + id` 批量认领并跳过租约中的行，`idx_published` 支持按保留期清理已投递事件。

### 核心表约束与索引

- `fim_conversation.conversation`：`unique_key` 唯一键；`last_seq/last_message_id/last_message_at/status/created_at/updated_at` 均 `NOT NULL` 且带默认值（`last_message_at` 默认 `CURRENT_TIMESTAMP(3)`），避免 Go 零值 `time.Time{}` 写入 `0000-00-00` 在 MySQL 严格模式被拒绝（本轮真实建群 E2E 已复现并修复）。
- `fim_conversation.conversation_member`：`uk_conv_user(conversation_id,user_id)` + `idx_user_status(user_id,status)`；冗余 `last_message_at` 与 `idx_member_list(user_id,status,pinned,pinned_at,last_message_at,conversation_id)` 服务会话列表排序，入群/更新时间默认 `CURRENT_TIMESTAMP(3)`。
- `fim_conversation.message`：保留 `uk_conv_seq(conversation_id, seq)`；幂等键为 `uk_conv_sender_client(conversation_id, sender_id, client_msg_id)`；删除冗余 `idx_conv_seq`；新增存储生成列 `file_ref_id`/`poster_ref_id` 及 `idx_file_ref`/`idx_poster_ref`（见下）。
- `fim_conversation.user_favorite`（spec4-7 新增）：`id` 主键、`user_id/message_id/conversation_id/sender_id/msg_type/content JSON/created_at`，`uk_user_message(user_id,message_id)` 保证收藏幂等、`idx_user_created(user_id,created_at)` 支持按收藏时间倒序；保存消息快照，原消息撤回后仍可读。聊天文件不另建表，直接按会话消息 `msg_type 2–5` 查询。
- `fim_group.group_member`：新增 `idx_group_role_joined(group_id, role, joined_at)`，服务群主/管理员筛选、成员列表按入群时间排序。
- `fim_group.group_info` / `group_join_request` / `group_notice`：保持 `uk_group_no`、`uk_group_user`、`uk_pending(active_key)` 等既有唯一约束，作为群组幂等与权限判断基础。
- `fim_auth.auth_account` 增 `idx_status_created(status, created_at)`；`auth_session` 增生成列 `active_key`+`uk_active_device(user_id,device_id,active_key)` 保证同设备仅一个活跃会话，并以 `idx_user_status_expires`/`idx_expires_status`/`idx_status_expires` 服务清理与查询。
- `fim_user.user` 增 `idx_deleted_at(deleted_at)` 服务软删除过滤/归档。

### `message.file_ref_id` 生成列

```sql
-- 30_conversation.sql
file_ref_id BIGINT UNSIGNED GENERATED ALWAYS AS (
  CAST(JSON_UNQUOTE(JSON_EXTRACT(content, '$.fileId')) AS UNSIGNED)
) STORED,
KEY idx_file_ref (file_ref_id)
```

语义：只有 `content` 含相应字段时才产生非 NULL 值，其余消息保持 `NULL`；文件访问校验 `CanAccessFile` 与删除保护 `IsFileReferenced` 已改为 `WHERE file_ref_id = ?`/`poster_ref_id = ?` 走索引。

### 1.2 架构

```text
deploy/sql
├─ 00_schemas.sql        7 个业务 schema
├─ 10_auth.sql           auth_account / auth_session / outbox
├─ 20_user.sql           user / friend_request / user_friend / user_block / outbox
├─ 30_conversation.sql   conversation / conversation_member / message / user_favorite / outbox
├─ 40_group.sql          group_info / group_member / group_join_request / group_notice / outbox
├─ 50_file.sql           file_object / outbox
├─ 60_log_system.sql     spec4-6：fim_log.log_event、operation_audit、fim_system.*、stat_daily
├─ migrations/001～005     幂等在线迁移（先备份；002 对齐结构与索引，003 会话列表/引用，004 会话清理索引，005 outbox 可空时间）
└─ 90_demo_cheese_family.sql  本地演示数据（不参与基线校验）
```

每个业务库只拥有自己的表并由自己的服务写入；跨库唯一的事件通道是各库的事务性 outbox + Kafka。基线脚本统一使用 `CREATE TABLE IF NOT EXISTS`，可在空库按文件名顺序一次性导入；`00_schemas.sql` 不删库、不执行破坏性操作。

### 1.3 接口设计（迁移与校验命令）

本 spec 对外暴露的是给运维/CI 使用的可执行命令，而非 HTTP 接口：

| 命令 | 作用 | 注意 |
| --- | --- | --- |
| `mysql -uroot < deploy/sql/00_schemas.sql` | 创建 7 个 schema | 幂等 |
| `mysql -uroot < deploy/sql/{10_auth,20_user,30_conversation,40_group,50_file,60_log_system}.sql` | 按顺序导入空库 | 仅对空库保证完整；已有库升级按 `deploy/sql/migrations/001～005` 顺序幂等执行 |
| 隔离校验脚本（见 1.7） | 把 `fim_` 替换为 `fim_verify_` 在临时 schema 完整导入并展示表数量/`message` 定义，然后删除临时库 | 不触碰在线业务库 |

在线库迁移：已备份后依次应用 `001`～`005`（不删业务行、不删表）；执行前先停对应服务并备份，逐项核对 `SHOW CREATE TABLE`/行数，再启动服务并跑真实集成测试。

### 1.4 核心逻辑骨架（迁移/验证流程）

```text
for s in auth user conversation group file log system:
    mysql -e "DROP DATABASE IF EXISTS fim_verify_$s"
copy deploy/sql/*.sql (except 90_demo_cheese_family.sql) 并 sed 's/fim_/fim_verify_/g'
mysql < 00_schemas.sql
for f in 10_auth 20_user 30_conversation 40_group 50_file 60_log_system:
    mysql < $f   # 任一步失败立即退出
校验 information_schema.tables 中 fim_verify_* 的表数量与 CREATE TABLE message
删除 fim_verify_* 临时库
```

变更控制：基线脚本是本轮所有表结构的唯一事实来源；新增列/索引必须先改基线并在此隔离校验通过，再考虑在线迁移脚本；禁止手工在在线库改表后不回写基线（客户端新头像接口与群组实测即依赖基线与配置同步）。

### 1.5 红线

- 禁止在基线脚本中写 `DROP DATABASE`/`DROP TABLE` 删除业务数据。
- 迁移必须在备份与停写窗口内进行；不得对在线库跳过结构校验直接重启服务。
- `outbox_event` 五库结构与索引必须保持一致，新增库不得自造字段。
- 生成列表达式必须保持确定性、不引用其他表；`file_ref_id` 只从 `content.$.fileId` 提取，不额外落敏感字段。

### 1.6 配置（参数登记）

| 项 | 值/说明 |
| --- | --- |
| 字符集/排序规则 | `utf8mb4` / `utf8mb4_0900_ai_ci` |
| 引擎 | InnoDB |
| 时间精度 | `DATETIME(3)`，默认 `CURRENT_TIMESTAMP(3)`（有默认值语义的列） |
| outbox 状态 | 0 pending / 1 published / 2 failed / 3 dlq_sent |
| 隔离校验库前缀 | `fim_verify_`（验证结束自动删除） |
| 数据库实例 | WSL Ubuntu-26.04 内 MySQL 8.4，`127.0.0.1:3306` |

### 1.7 验收

| 编号 | 验收点 | 结果/证据 |
| --- | --- | --- |
| D-01 | 基线脚本无语法错误，可从空库完整导入 | 2026-12-19 隔离库实测通过：`auth=3`、`user=5`、`conversation=4`、`group=5`、`file=2`、`log=3`、`system=4` 共 26 表 |
| D-02 | outbox 五库统一结构 | `10_auth`/`20_user`/`30_conversation`/`40_group`/`50_file` 统一字段（`next_retry_at NULL`）+ `idx_claim` + `idx_published`，静态回归测试覆盖 |
| D-03 | `message.file_ref_id` 与索引生效 | 隔离库 `SHOW CREATE TABLE` 显示 STORED 生成列与 `idx_file_ref`，导入成功 |
| D-04 | 群聊创建严格模式兼容 | `test/unit/conversation/group_test.go` 增加回归断言：新群会话 `LastMessageAt` 非零；真实 `web/e2e/realAuthGroup.spec.ts` 建群并收发通过 |
| D-05 | 既有单测/集成兼容 | `ci.py quality` 与分库真实 MySQL 集成（auth/user/conversation/group）通过；实库 001～005 幂等应用，auth 137 条积压消费归零 |

异常与错误路径：导入失败时 `mysql` 返回非 0 并输出首个语法/约束错误，校验脚本 `set -e` 立即停止且不删除临时库（便于排查）；权限不足时返回 MySQL 1044/1045 错误，不在脚本内自动提权。