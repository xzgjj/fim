# FIM CLI 与接口契约

入口退出码 0/1/2=成功/失败/用法；敏感值仅用环境变量。

## 入口模式与命令列表

| 入口 | 命令 | 用途 |
| --- | --- | --- |
| `fim` | `version`、`config check`、`health`、`reconcile`、`outbox replay` | 运维 CLI |
| `web` | `pnpm dev/build/preview/typecheck/test:unit/test:e2e/check:budget` | 前端工具链 |
| `ci` | `python scripts/ci.py all\|web\|quality\|tests\|budget\|docs\|sync\|sql\|governance\|memory\|precommit [--base ref]` | 统一门禁 |

## 子命令语法与参数

- `fim version`：输出版本/提交/构建时间；0。
- `fim config check -f <yaml> --service <gateway|auth|user|conversation|file|group>`：`-f` 缺省 `FIM_CONFIG`；加载+环境覆盖+校验；通过 0，非法 1，缺路径/非法 service 2。
- `fim health [--url base] [--timeout 3s]`：默认 `http://127.0.0.1:8888` 查 `/healthz`；200 且 `code=0`、`status` 空/ok 返 0，否则 1。
- `fim reconcile --conversation-dsn <dsn> [--group-dsn|--user-dsn|--file-dsn] [--fix] [--json]`：仅查已给 DSN；修孤儿成员/消息/尾时间/群人数，文件引用/好友不对称只报；剩余>0 返 1、缺 DSN 2；不打印 DSN。
- `fim outbox replay --dsn <dsn> [--ids a,b] [--limit 100] [--json]`：`--dsn` 缺省 `FIM_DB_DSN`；重置 status=2/3 未租约行为 pending，上限 1000；参数错 2、失败 1。
- `ci.py sql`：00~60 基线导入临时库核对后删库，再执行 001~008 迁移校验幂等；CI 用 `FIM_SQL_MYSQL_*`，本地回退 WSL。

## Profile 与配置加载

- 顺序 `-f` > `FIM_CONFIG` > 默认值；`configs/*.yaml` 存非敏感项，敏感值仅环境变量；启动与 `config check` 共用校验。
- `configs/conversation.yaml`：`RecallWindow: 24h`、`EditWindow: 24h` 必填正时长，可注入测试窗口。
- 前端 `runtime.ts`：默认值 < `VITE_*` < `config.json` < `window.__FIM_CONFIG__`；语言存 `localStorage["fim.locale.v1"]`，默认 `zh-CN`，非法值回退，`registerLocale` 扩展。

## 插件与迁移

无 CLI 插件；服务 Go 二进制+systemd，前端 Vite，`fim-reconcile.timer` 每小时对账。SQL 基线 00~60、迁移 001~008；`008_message_edit.sql` 幂等为 `message`/`message_archive` 增可空 `edited_at DATETIME(3)`。

## 环境变量与权限

`FIM_` 前缀：`DB_DSN`、`FILE_DB_DSN`、`GROUP_DB_DSN`、`ADMIN_TOKEN`、`REDIS_*`、`KAFKA_BROKERS`、`AUTH_JWT_PRIVATE_KEY`、`GATEWAY_JWT_PUBLIC_KEY`、`*_RPC_ENDPOINTS`、`OSS_*`、`CALL_TURN_SECRET`、`GATEWAY_WS_INSTANCE_ID`、`LOG_LEVEL`；对账 `FIM_{CONVERSATION,GROUP,USER,FILE}_DB_DSN`。令牌只存 `localStorage`（`fim.*`），禁打印；管理 RPC 须 metadata `x-fim-admin-token`/`x-fim-actor-id`/`x-fim-actor-role=admin`（`FIM_ADMIN_TOKEN`），缺/错 20001、非管理员 20003。

## 接口契约

- 撤回：REST `POST /api/v1/messages/{id}/recall`、WS `msg.recall`；超 24h 返 `40004`“超过24小时不可撤回”，未超时保持原展示。
- 编辑：WS `msg.edit`（`{messageId,content:{text}}`）、REST `POST /api/v1/messages/{id}/edit`（body `{"content":{"text":"..."}}`，返 MessageDTO）；仅本人文本未撤回且 24h 内可编辑；超时 `40007`，其他 `40008`；不改 seq/尾消息，outbox `message.edited`，编辑最后一条附 `conv.update`。
- 在线状态：`GET /api/v1/users/{id}/presence` 查自己返真实值；查他人返 `{userId,online:false,lastActiveAt:0,hidden:true}`；好友列表 `online=false`；`presence.*` 不再向他人扇出 `presence.update`，内部跟踪仅用于通话/路由。

## 典型示例

```powershell
go build -o bin\fim.exe .\cmd\fim
FIM_DB_PASSWORD=<pw> bash deploy/wsl/setup.sh
.\bin\fim.exe config check -f configs\file.yaml --service file
.\bin\fim.exe health
.\bin\fim.exe reconcile --conversation-dsn $env:FIM_CONVERSATION_DB_DSN --fix --json
.\bin\fim.exe outbox replay --dsn $env:FIM_CONVERSATION_DB_DSN --limit 50
python scripts/ci.py all --base origin/main
```