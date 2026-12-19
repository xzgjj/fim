# FIM CLI 与接口契约
入口退出码 0/1/2=成功/失败/用法；敏感值仅用环境变量。

## 入口模式与命令列表
| 入口 | 命令 | 用途 |
| --- | --- | --- |
| `fim` | `version`、`config check`、`health`、`reconcile`、`outbox replay` | 运维 CLI |
| `web` | `pnpm <dev\|build\|preview\|typecheck\|test:unit\|test:e2e\|check:budget>` | 前端工具链 |
| `ci` | `python scripts/ci.py all\|web\|quality\|tests\|budget\|docs\|sync\|sql\|governance\|memory\|precommit [--base ref]` | 统一门禁 |

## 子命令语法与参数
- `fim version`：输出版本/提交/构建时间；0。
- `fim config check -f <yaml> --service <gateway|auth|user|conversation|file|group|log|system>`：`-f` 缺省 `FIM_CONFIG`；加载并校验；0/1/2。
- `fim health [--url base] [--timeout 3s]`：默认 `http://127.0.0.1:8888/healthz`；200 且 `code=0`、`status` 空/ok 返 0，否则 1。
- `fim reconcile --conversation-dsn <dsn> [--group-dsn|--user-dsn|--file-dsn] [--fix] [--json]`：仅查给定 DSN；修孤儿成员/消息/尾时间/群人数，其余只报；剩余>0 返 1，缺 DSN 2。
- `fim outbox replay --dsn <dsn> [--ids a,b] [--limit 100] [--json]`：缺省 `FIM_DB_DSN`；重置失败/DLQ 未租约行（≤1000）；错 2，失败 1。
- `ci.py sql`：校验 00~60 基线及 001~009 迁移幂等；CI 用 `FIM_SQL_MYSQL_*`，本地回退 WSL。

## Profile 与配置加载
- `-f` > `FIM_CONFIG` > 默认；敏感项走环境变量；启动与 `config check` 共用校验。
- `conversation.yaml`：`RecallWindow`/`EditWindow` 为 `24h` 正时长。
- 前端 `runtime.ts`：默认 < `VITE_*` < `config.json` < `window.__FIM_CONFIG__`；语言存 `localStorage["fim.locale.v1"]`（`registerLocale` 扩展）。

## 插件与迁移
无 CLI 插件；systemd/Vite；`fim-reconcile.timer` 每小时对账。基线 00~60；`setup.sh` 建库后与 `deploy/wsl/migrate.sh` 幂等执行 001~009（009 建 `fim_log`/`fim_system` 表并含默认管理员 `admin`，部署后须改密）。

## 环境变量与权限
均 `FIM_` 前缀：`DB_DSN`、`*_DB_DSN`、`ADMIN_TOKEN`、`REDIS_*`、`KAFKA_BROKERS`、`AUTH_JWT_PRIVATE_KEY`、`GATEWAY_JWT_PUBLIC_KEY`、`*_RPC_ENDPOINTS`、`OSS_*`、`CALL_TURN_SECRET`、`GATEWAY_WS_INSTANCE_ID`、`LOG_LEVEL`、`SYSTEM_JWT_PRIVATE_KEY`。令牌仅存 `localStorage`（`fim.*`），禁打印；管理 RPC metadata `x-fim-admin-token`/`x-fim-actor-id`/`x-fim-actor-role=admin`，缺/错 20001，非管理员 20003。

## 接口契约
- 撤回：`POST /api/v1/messages/{id}/recall` 或 WS `msg.recall`；超 24h 返 `40004`，否则原展示。
- 编辑：REST `POST /api/v1/messages/{id}/edit`（`{"content":{"text":"..."}}`，返 MessageDTO）或 WS `msg.edit`；仅本人文本、未撤回且 24h 内；超时 `40007`，其他 `40008`；不改 seq/尾消息，outbox `message.edited`，最后一条附 `conv.update`。
- 在线状态：`GET /api/v1/users/{id}/presence` 查自己返真实，查他人返 `online:false,lastActiveAt:0,hidden:true`；好友列表 `online=false`；`presence.*` 仅通话/路由。
- 文件：`POST /api/v1/files/upload`（multipart `category` 先于 `file`；1 图/2 文件含音频/3 语音/4 视频/5 头像）；同源 `GET /api/v1/files/{id}/download` 原名下载；非视频 ≤100MiB，视频 ≤500MiB。
- 管理后台：`POST /api/v1/admin/login` 签发管理员 JWT；`/api/v1/admin/{users,groups,stats/overview,stats/daily,configs,announcements,logs}` 需 `Authorization: Bearer`（operator 只读，super 可写）；封禁联动会话失效并踢下线；`POST /api/v1/logs/client`；`GET /api/v1/announcements/active`。
- 登录设备：同 UA 族/设备标签视为同设备，重登替代旧活跃会话；`/auth/sessions` 去重返回，设置页最多显 5 条，余可折叠展开。

## 典型示例
```powershell
FIM_DB_PASSWORD=<pw> bash deploy/wsl/setup.sh
.\bin\fim.exe config check -f configs\file.yaml --service file
.\bin\fim.exe health
bash deploy/wsl/migrate.sh
python scripts/ci.py all --base origin/main
```
