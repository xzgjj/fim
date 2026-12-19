# spec4-6 账号资料、头像、群组与审计/系统表设计（M4 / 表结构补齐）

> 上游：M4；联动：spec1-1（auth_account/auth_session）、spec1-2（user）、spec3-1/3-2（好友与群组）、spec4-1（file_object 与文件访问）、spec4-4（前端账号资料/头像/群组界面）、spec4-5（基线治理与 outbox 统一）、spec5-1/5-2（日志与系统管理）
> 版本：v1.0｜状态：基线已落地并在隔离库验证；日志/系统表已建 DDL，服务实现由 spec5 阶段接入｜更新：2026-12-18
> 依据：`docs/数据库审查/00-数据库设计审查总报告.md` §3.4/§4.4（缺失 schema、审计与统计落库、群组索引、文件引用）；`docs/spec5-1-统一日志服务.md`、`docs/spec5-2-系统管理与运营统计.md`。

## 1.1 功能描述与示例

本 spec 承接 spec4-4 本轮“注册—资料—头像—联系人—群组”链路，明确涉及的既有表字段语义、新增字段/索引，以及审查报告指出的 `fim_log` / `fim_system` 空 schema 所需表设计。目标：账号和头像有唯一真实来源，群组权限/成员查询有索引支撑，日志/审计/统计表可按 spec5 直接落库，不出现“文档有表、库中无表”。

### 账号与资料相关表（已有，明确约束与索引）

**`fim_auth.auth_account`**（账号凭据主表，注册写入）

| 字段 | 类型 | 约束/说明 |
| --- | --- | --- |
| `id` | BIGINT UNSIGNED | PK，事务 ID |
| `user_id` | BIGINT UNSIGNED | NOT NULL，`uk_user_id`，与用户表一一对应 |
| `account` | VARCHAR(64) | NOT NULL，`uk_account`，注册账号 6–32 位 |
| `password_hash` | VARCHAR(100) | NOT NULL，bcrypt 哈希 |
| `status` | TINYINT | NOT NULL DEFAULT 2，0 正常/1 禁用/2 待激活 |
| `created_at` / `updated_at` | DATETIME(3) | NOT NULL |
| 新增索引 | — | `idx_status_created(status, created_at)` |

**`fim_auth.auth_session`**（设备会话，登录/登出/吊销）

| 字段 | 类型/说明 |
| --- | --- |
| `id`、`user_id`、`device_id`、`device_name`、`ip`、`user_agent` | 会话标识与设备信息（`device_id` 与前端 `fim.deviceId` 对齐） |
| `refresh_token_hash` | CHAR(64)，不落明文 refresh token |
| `expires_at`、`last_active_at` | DATETIME(3)，刷新/过期判断 |
| `status` | TINYINT，0 有效/1 已登出/2 已吊销 |
| 索引与唯一约束 | `idx_user_device_status`、`idx_user_status_expires(user_id,status,expires_at)`、`idx_expires_status(status,expires_at)`、`idx_status_expires(status,expires_at)`；生成列 `active_key` + `uk_active_device(user_id,device_id,active_key)` 保证同设备仅一个活跃会话（冲突映射 `ErrSessionActive`） |

**`fim_user.user`**（资料主表）

| 字段 | 类型/默认 | 说明 |
| --- | --- | --- |
| `id` | BIGINT UNSIGNED | PK |
| `account` | VARCHAR(64) | `uk_account` |
| `nickname` | VARCHAR(64) | 资料弹窗可改 |
| `avatar_file_id` | BIGINT UNSIGNED DEFAULT 0 | 指向 `fim_file.file_object.id`，0 表示无头像 |
| `signature` | VARCHAR(255) DEFAULT '' | 个性签名 |
| `gender` | TINYINT DEFAULT 0 | 0 未设置/1 男/2 女 |
| `status` | TINYINT DEFAULT 0 | 0 正常/1 封禁 |
| `deleted_at` | DATETIME(3) NULL | 逻辑删除；新增 `idx_deleted_at` |
| 关联关系 | — | 头像文件由 `fim_file.file_object` 持有，跨库不建外键，通过应用校验保持引用一致 |

**头像访问契约（跨库一致性）**：`GET /api/v1/users/{id}/avatar` 不直接暴露 `avatar_file_id` 对应的对象键，而是 gateway 以目标用户身份调用 `file.GetFile` 后校验 `uploader_id == user.id && category == 1` 返回短期签名 URL；修改头像（`PUT /users/me`）只写 `user.avatar_file_id`，图片对象本身由文件服务管理，`category=1` 同时覆盖聊天图片与头像，避免新增枚举破坏既有文件服务校验。文件删除保护通过 `message.file_ref_id` 与 `file_object` 状态配合，防止删除仍在使用中的头像/图片。

### 群组相关表（已有，补齐索引）

| 表 | 关键字段/约束 | 本轮变化 |
| --- | --- | --- |
| `fim_group.group_info` | `id`、`group_no uk_group_no`、`conversation_id`、`name`、`avatar_file_id`、`owner_id`、`member_count`、`max_member`、`mute_all`、`status`、`ban_reason` | 保持；`idx_conversation` 支持网关按会话回查群资料 |
| `fim_group.group_member` | `group_id`、`user_id`、`role(1 群主/2 管理员/3 成员)`、`status(0 在群/1 退群/2 被踢)`、`mute_until`、`nickname_in_group`、`joined_at` | 新增 `idx_group_role_joined(group_id, role, joined_at)`，保留 `uk_group_user`、`idx_user_status` |
| `fim_group.group_join_request` | `group_id`、`user_id`、`inviter_id`、`message`、`status`、`active_key uk_pending`、`handled_by` | 保持；`active_key` 终态置 NULL 保证可重新申请且保留历史 |
| `fim_group.group_notice` | `group_id`、`publisher_id`、`content`、`created_at` | 保持；`idx_group_created` 支持公告倒序 |

**群聊链路数据一致性**：建群由 `fim-group` 写入 `group_info` + `group_member` + outbox，并调用 `conversation.CreateGroupConversation` 创建 `fim_conversation.conversation(type=2, group_id)` 与全体初始成员 `conversation_member`；`conversation.last_message_at` 必须写非零时间（本轮真实建群失败根因与回归测试见 spec4-5 D-04）。实际部署将 `fim-group` zRPC 端口先改为 9094 避免与 Kafka controller 9093 冲突，后因 9094 被 fim-gateway PushRPC 占用再统一改为 9097。

### 收藏与聊天文件（spec4-7 新增，无需新库）

| 表 | 关键字段/约束 | 说明 |
| --- | --- | --- |
| `fim_conversation.user_favorite` | `id`、`user_id`、`message_id`、`conversation_id`、`sender_id`、`msg_type`、`content JSON`、`created_at`；`uk_user_message(user_id,message_id)`、`idx_user_created(user_id,created_at)` | 按用户与消息幂等收藏并保存发送时快照，原消息撤回后仍可读；配合多端登录跨设备同步 |
| 聊天文件列表 | 复用 `fim_conversation.message`（`msg_type 2–5`、`conversation_member` 成员校验） | 不新增 `chat_file` 表；按会话/类型/游标分页由 conversation 服务查询 |

### 日志、审计与系统表（补建 `60_log_system.sql`）

以下表为审查报告指出的空 schema 补齐，字段与 spec5-1/5-2 对齐，本轮只落基线 DDL（不启动 log/system 服务）：

**`fim_log.log_event`**（服务/客户端/审计统一日志表，spec5-1）

| 字段 | 类型/说明 |
| --- | --- |
| `id` | BIGINT UNSIGNED AUTO_INCREMENT PK |
| `event_id` | VARCHAR(36) NOT NULL，`uk_event_id` 消费幂等 |
| `category` | VARCHAR(32)，service/client/audit/login/operation |
| `service`、`level`、`event_type` | 服务名、级别、事件类型（如 `user.login`、`group.member.kicked`） |
| `trace_id` | VARCHAR(64)，链路追踪，`idx_trace` |
| `user_id`、`ip`、`source` | 操作者、来源 IP、service/client/audit |
| `detail` | JSON，落库前脱敏/截断（由 spec5-1 log 服务实现） |
| `occurred_at`、`created_at` | 事件发生时间与入库时间 |
| 索引 | `idx_category_created`、`idx_user_created`、`idx_trace`、`idx_created`（按保留期清理） |

**`fim_log.operation_audit`**（管理端/敏感操作审计表）

| 字段 | 类型/说明 |
| --- | --- |
| `id` | BIGINT UNSIGNED AUTO_INCREMENT PK |
| `actor_id`、`actor_role` | 操作者与角色（如 super/operator/群主） |
| `action` | VARCHAR(64)，如 `admin.login`、`group.member.kicked`、`file.delete` |
| `target_type`、`target_id` | 目标类型与 ID，`idx_target` 支持按对象追溯 |
| `detail` | JSON，变更前后摘要（禁止写密码/令牌） |
| `ip`、`user_agent`、`created_at` | 审计环境信息 |
| 索引 | `idx_actor_created`、`idx_target`、`idx_action_created` |

**`fim_system.sys_admin`**：`id`、`username(uk_username)`、`password_hash`、`role(super/operator)`、`status(0 正常/1 禁用)`、`last_login_at`、`created_at/updated_at`。管理员鉴权与 `aud=admin` JWT 由 spec5-2 实现。

**`fim_system.sys_config`**：`config_key` PK、`config_value JSON`、`description`、`updated_by`、`updated_at`。仅允许白名单配置，敏感密钥禁止写入。

**`fim_system.sys_announcement`**：`id`、`title`、`content`、`status(0 草稿/1 已发布/2 已下线)`、`publisher_id`、`published_at`、`created_at/updated_at`；索引 `idx_status_published(status, published_at)`。

**`fim_system.stat_daily`**：`stat_date` DATE PK、`new_user_cnt`、`active_user_cnt`、`message_cnt`、`group_cnt`、`file_cnt`、`recall_cnt` 均为 BIGINT 默认 0，`updated_at`；按日 UPSERT 累加。

### 1.2 架构

```text
fim_auth  auth_account ──1:1──  fim_user.user ──avatar_file_id──► fim_file.file_object
                 │                              │
                 └─ auth_session(device_id)     ├─ friend_request/user_friend/user_block
                                                └─ 前端 UserAvatar → GET /users/{id}/avatar（gateway 鉴权）

fim_group group_info ──conversation_id──► fim_conversation.conversation(type=2)
          group_member / group_join_request / group_notice
fim_conversation message.file_ref_id ──► fim_file.file_object（删除保护/访问校验走索引）

fim_log.log_event / operation_audit ◄── spec5-1 Kafka 消费/审计事件
fim_system.sys_admin/sys_config/sys_announcement/stat_daily ◄── spec5-2 管理端与统计消费
```

约束边界：服务之间不跨库读写；`fim_group` 调 conversation RPC 建群会话，gateway 调 user/file RPC 组合头像视图；跨库一致性依赖 outbox 事件与短事务，不引入跨库外键。公开入口统一错误出口：HTTP 统一响应信封，RPC 统一 `pkg/errno` 业务错误码；数据库层通过唯一约束（账号、群号、群成员、event_id、active_key）兜底并发重复。

### 1.3 接口设计

| 接口/入口 | 关联表 | 说明与异常 |
| --- | --- | --- |
| `POST /api/v1/auth/register` | `fim_auth.auth_account`、outbox、user 服务创建 `user` | 账号重复返回账号已存在错误码；参数非法返回 10001；事务提交 outbox `user.register` |
| `PUT /api/v1/users/me` | `fim_user.user` | 可更新昵称/签名/性别/`avatarFileId`；长度/内容越界返回参数错误 |
| `GET /api/v1/users/{id}/avatar` | `fim_user.user` + `fim_file.file_object` | 目标无头像返回全 0 视图；文件归属/分类不符统一 `FileNotFound`；file 服务不可用返回内部错误 |
| `POST /api/v1/files/upload?category=1` | `fim_file.file_object` | 上传成功后前端再调 `PUT /users/me` 绑定头像 |
| `POST /api/v1/groups`（群组 RPC） | `fim_group.group_info`、`group_member`、outbox；`fim_conversation.conversation/member` | 事务内建群并调 conversation 创建群会话（`last_message_at` 必须非零）；失败整体回滚 |
| `GET /api/v1/groups/mine` | `fim_group.group_info/group_member` | 按 owner/member 与状态查询；群资料返回 `conversationId` 供前端匹配会话标题 |
| 日志/管理系统接口 | `fim_log.*`、`fim_system.*` | 由 spec5-1/spec5-2 实现；表结构本 spec 先行落库 |

### 1.4 核心逻辑骨架

```text
保存头像:
  选中图片 → 校验类型/大小 → POST /files/upload?category=1 → fileId
  → PUT /users/me {avatarFileId: fileId} → user.avatar_file_id 更新
  → 前端 auth.setUser(updatedUser) → invalidateAvatarUrl(userId) → 重新拉取头像

读取头像:
  前端 resolveAvatarUrl(userId)（缓存+单飞）→ GET /users/{id}/avatar
  → gateway 认证 → user.GetUser → avatar_file_id<=0 ? 空视图 :
     file.GetFile(targetUser, avatar_file_id) → 校验 UploaderID/Category
     → 返回 {fileId,url,expiresAt}

建群:
  group 服务事务: INSERT group_info(group_no 唯一) + group_member(owner role=1)
    + JOIN REQUEST 等 → conversation.CreateGroupConversation(group_id, members)
    → conversation 事务: INSERT conversation(type=2, last_message_at=now)
      + conversation_member 批量 + outbox
    → group 写 outbox(group.created)，提交后事件驱动成员会话可见与推送

审计/统计落库（spec5 阶段接入）:
  Kafka 事件 → 幂等(im:consumed:eventId) → 脱敏/截断 → batch INSERT log_event
  管理操作 → 同事务或可靠事件写 operation_audit
  统计事件 → 按日 UPSERT stat_daily
```

### 1.5 红线

- 任何服务不得跨库直接读写其他 schema；头像/群资料组合查询必须走 RPC/公开接口。
- `avatar_file_id` 只能绑定该用户自己上传且 `category=1` 的文件；禁止信任前端传入的任意文件归属。
- `log_event.detail`、`operation_audit.detail`、`sys_config` 禁止存明文密码、令牌、TURN secret、数据库密码；写入端必须先脱敏/校验。
- 群成员唯一约束、群 pending 申请 `active_key` 唯一约束、outbox `event_id` 唯一约束不得删除。
- 统计消费必须幂等，重试不得重复累加 `stat_daily`。

### 1.6 配置与容量参数登记

| 项 | 值/说明 |
| --- | --- |
| 头像目录复用 | 复用文件服务 `category=1`（现有 file 校验允许 1–5，网关只接受 1 作为头像） |
| 头像大小上限 | 5MB（前端预校验 + 网关/文件服务限制） |
| 群组 RPC 端口 | `127.0.0.1:9097`（`configs/group.yaml`；gateway/conversation 客户端同步；gateway PushRPC 仍占用 9094） |
| 日志保留 | 由 `log.retention_days` 控制（spec5-1 配置项） |
| 统计查询跨度 | 由 `stat.query_max_days` 控制（spec5-2 配置项） |
| 容量估算 | `log_event` 按天增量与保留天数归档；`operation_audit` 与敏感操作数同阶；`stat_daily` 每日 1 行/日，容量可忽略；实际存储量 `[需实测]` 后回填 |

### 1.7 验收

| 编号 | 验收点 | 结果/证据 |
| --- | --- | --- |
| T-01 | 账号/资料/头像表可导入且接口链路完整 | 隔离库导入成功（见 spec4-5 D-01）；真实 E2E `realAuthGroup.spec.ts` 注册→改资料→上传头像→刷新后头像可见（passed） |
| T-02 | 头像访问归属与分类校验 | `test/unit/gateway/media_files_test.go: TestGatewayGetUserAvatar` 覆盖正常/无头像/上传者不符/分类不符/非法 ID/文件服务为空 |
| T-03 | 群组表索引与群聊真实可用 | 基线新增 `idx_group_role_joined` 导入通过；`fim-group` systemd 运行（9097）；真实 E2E 建群→进群→群聊双向送达（passed） |
| T-04 | 群会话时间字段严格模式兼容 | `test/unit/conversation/group_test.go` 回归断言通过；真实建群成功 |
| T-05 | `fim_log`/`fim_system` 空 schema 补齐 | 隔离库导入后 `fim_verify_log=2` 表、`fim_verify_system=4` 表；`SHOW TABLES` 与 spec5-1/5-2 字段清单一致 |
| T-06 | 重放/重复路径正确返回 | 注册重复账号返回业务错误；群申请/群号/outbox 唯一约束由既有单测与集成测试覆盖 |

异常声明：本轮异常路径包括参数非法（10001）、用户不存在（30001）、文件不存在/无权限（60002 统一出口）、记录不存在（群/好友/申请类 30004/50001/50010 等既有错误码）、数据库唯一键冲突（服务层映射为业务错误或幂等成功）、RPC 传输失败（网关 80001 并记录下游错误日志）。