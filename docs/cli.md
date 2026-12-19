# FIM CLI 文档

入口：fim、web/ pnpm、scripts/ci.py；退出码 0/1/2=成功/失败/用法；敏感值仅走环境变量且不回显。

## 入口与命令列表

| 入口 | 命令 | 用途/参数 |
| --- | --- | --- |
| fim | `version` | 版本/提交/构建时间 |
| fim | `config check` | `-f <yaml>`/`FIM_CONFIG` + `--service gateway\|auth\|user\|conversation\|file\|group` |
| fim | `health` | `/healthz`：`--url`（默认 127.0.0.1:8888）、`--timeout 3s` |
| fim | `reconcile` | 跨库对账：`--{conversation,group,user,file}-dsn`、`--fix`、`--json` |
| fim | `outbox replay` | 重置失败/DLQ：`--dsn`、`--ids`、`--limit`、`--json` |
| web | `pnpm dev/build/preview/typecheck/test:unit/test:e2e/check:budget` | 开发/构建/检查/单测/E2E/预算；FIM_DEV_BACKEND 代理 |
| ci | `python scripts/ci.py <cmd>` | all 或 web\|quality\|tests\|budget\|docs\|sync\|sql\|governance\|memory；`--base <ref>` |

## 子命令语法

- `fim config check -f configs/file.yaml --service file`：加载+环境覆盖+校验；失败返 1（无密钥），缺路径或非法 service 返 2。
- `fim health --url http://127.0.0.1:8888 --timeout 3s`：HTTP 200 且 code=0、status 空/ok 返 0，否则 1。
- `fim reconcile`：仅查已给 DSN；修孤儿成员/消息/尾时间/群人数，只报文件引用与好友不对称；`--fix` 修可安全项，剩余>0 退出 1、归零 0、缺 DSN 2；不回显 DSN。
- `fim outbox replay`：重置 status=2/3 且未租约行为 pending（清 retry/published/locked，next_retry_at=now）交中继重投；默认 100 行、上限 1000；参数错 2、失败 1、不回显 DSN；不改 payload。
- `ci.py web`：typecheck/单测/build/预算/E2E；all 另含 Go/文档/diff。
- `ci.py sql`：00~60 导入临时库核对表后删库；CI 用 FIM_SQL_MYSQL_*，本地回退 WSL。
- 接口契约：文件/通话/收藏/会话设备/WS 见 README 与各服务 proto。

## Profile 与配置加载

- Profile：configs/*.yaml，-f > FIM_CONFIG > 默认值，敏感值仅走环境变量。
- 环境变量（FIM_ 前缀）：DB_DSN、FILE_DB_DSN、GROUP_DB_DSN、ADMIN_TOKEN、REDIS_ADDR/PASSWORD、KAFKA_BROKERS、AUTH_JWT_PRIVATE_KEY、GATEWAY_JWT_PUBLIC_KEY、{USER,CONVERSATION,FILE,GROUP}_RPC_ENDPOINTS、OSS_ENDPOINT/ACCESS_KEY/SECRET_KEY、CALL_TURN_SECRET、GATEWAY_WS_INSTANCE_ID、LOG_LEVEL；对账 FIM_{CONVERSATION,GROUP,USER,FILE}_DB_DSN。
- 前端数值唯一出口 web/src/config/runtime.ts：默认值<VITE_*<config.json<window.__FIM_CONFIG__。

## 插件管理

无 CLI 插件；服务 Go+systemd；SQL 基线 00～60，迁移 001～006（006 建 `message_archive`，归档方案见文件头注释）；`fim-reconcile.timer` 每小时执行 `fim reconcile --fix --json`。

## 权限控制

令牌只存 localStorage（fim.*），禁打印；管理面 RPC 须 metadata x-fim-admin-token/x-fim-actor-id/x-fim-actor-role=admin（FIM_ADMIN_TOKEN），缺/错 20001、非管理员 20003；fim 用调用者权限；前端 Node 22+/pnpm 10，不擅装升。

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