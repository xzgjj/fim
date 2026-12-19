# FIM CLI 文档

入口：`fim`、`web/` pnpm、`scripts/ci.py`；退出码 0/1/2=成功/失败/用法；敏感值仅用环境变量。

## 入口与命令列表

| 入口 | 命令 | 用途/参数 |
| --- | --- | --- |
| fim | `version` | 版本/提交/构建时间 |
| fim | `config check` | 配置加载与校验 |
| fim | `health` | 网关健康检查 |
| fim | `reconcile` | 跨库对账与安全修复 |
| fim | `outbox replay` | 重置失败/DLQ 事件 |
| web | `pnpm dev/build/preview/typecheck/test:unit/test:e2e/check:budget` | 开发/构建/检查/单测/E2E/预算 |
| ci | `python scripts/ci.py <cmd>` | 统一门禁：all 或 web\|quality\|tests\|budget\|docs\|sync\|sql\|governance\|memory；`--base <ref>` |

## 子命令语法与接口契约

- `fim config check -f <yaml> --service gateway|auth|user|conversation|file|group`：`-f` > `FIM_CONFIG`；加载+环境覆盖+校验；失败 1（无密钥），缺路径/非法 service 2。
- `fim health [--url 127.0.0.1:8888] [--timeout 3s]`：HTTP 200 且 code=0、status 空/ok 返 0，否则 1。
- `fim reconcile --{conversation,group,user,file}-dsn <dsn> [--fix] [--json]`：仅查已给 DSN；修孤儿成员/消息/尾时间/群人数，只报文件引用与好友不对称；剩余>0 退 1、归零 0、缺 DSN 2；不回显 DSN。
- `fim outbox replay --dsn <dsn> [--ids ...] [--limit 100] [--json]`：重置 status=2/3 未租约行为 pending（清 retry/published/locked，next_retry_at=now）；上限 1000；参数错 2、失败 1；不回显 DSN，不改 payload。
- `ci.py web`：typecheck/单测/build/预算/E2E；`all` 另含 Go/文档/diff。`ci.py sql`：00~60 导入临时库核对后删库，再顺序执行 001~007 迁移校验幂等；CI 用 FIM_SQL_MYSQL_*，本地回退 WSL。
- 接口契约：文件/通话/收藏/会话设备/WS 见 README 与 proto。群公告 REST（≤2 条，owner/admin）：`GET/POST /api/v1/groups/{id}/notices` 列表/发布（已满 2 条返回 `50011`）；`PUT/DELETE /api/v1/groups/{id}/notices/{noticeId}` 编辑替换/删除（不存在返回 `50012`）；写操作 body `{"content":"..."}`；前端 `GroupNoticePanel` 满 2 条时替换旧公告。

## Profile 与配置加载

- Profile：`configs/*.yaml`，`-f` > `FIM_CONFIG` > 默认值，敏感值仅走环境变量。
- 环境变量（FIM_ 前缀）：DB_DSN、FILE_DB_DSN、GROUP_DB_DSN、ADMIN_TOKEN、REDIS_ADDR/PASSWORD、KAFKA_BROKERS、AUTH_JWT_PRIVATE_KEY、GATEWAY_JWT_PUBLIC_KEY、{USER,CONVERSATION,FILE,GROUP}_RPC_ENDPOINTS、OSS_ENDPOINT/ACCESS_KEY/SECRET_KEY、CALL_TURN_SECRET、GATEWAY_WS_INSTANCE_ID、LOG_LEVEL；对账 FIM_{CONVERSATION,GROUP,USER,FILE}_DB_DSN。前端配置 `runtime.ts`：默认值<VITE_*<config.json<window.__FIM_CONFIG__。

## 插件管理

无 CLI 插件；服务 Go+systemd；SQL 基线 00～60、迁移 001～007（007 补 `user_favorite`）；`fim-reconcile.timer` 每小时执行对账。

## 环境变量与权限控制

令牌只存 localStorage（`fim.*`），禁打印；管理面 RPC 须 metadata `x-fim-admin-token`/`x-fim-actor-id`/`x-fim-actor-role=admin`（FIM_ADMIN_TOKEN），缺/错 20001、非管理员 20003；`fim` 用调用者权限。

## 典型示例

```powershell
go build -o bin\fim.exe .\cmd\fim
FIM_DB_PASSWORD=<pw> bash deploy/wsl/setup.sh
cd web; pnpm install --frozen-lockfile; pnpm exec playwright install chromium; cd ..
$env:FIM_FILE_DB_DSN="fim:<pw>@tcp(127.0.0.1:3306)/fim_file?charset=utf8mb4&parseTime=True&loc=Local"
.\bin\fim.exe config check -f configs\file.yaml --service file
.\bin\fim.exe health --url http://127.0.0.1:8888 --timeout 3s
.\bin\fim.exe reconcile --conversation-dsn $env:FIM_CONVERSATION_DB_DSN --group-dsn $env:FIM_GROUP_DB_DSN --fix --json
.\bin\fim.exe outbox replay --dsn $env:FIM_CONVERSATION_DB_DSN --limit 50 --json
cd web; pnpm test:unit; pnpm test:e2e; pnpm check:budget; cd ..
python scripts/ci.py all --base origin/main
```