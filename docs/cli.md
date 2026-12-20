# FIM CLI 与接口契约
退出码 0/1/2=成功/失败/用法；敏感值只用环境变量。

## 入口模式与命令列表
| 入口 | 命令 | 用途 |
| --- | --- | --- |
| `fim` | `version`、`admin hash-password`、`config check`、`health`、`reconcile`、`outbox replay` | 运维 CLI |
| `web` | `pnpm <dev\|build\|typecheck\|test:unit\|test:e2e\|check:budget>` | 前端工具链 |
| `ci` | `python scripts/ci.py all\|web\|quality\|tests\|budget\|docs\|sync\|sql\|governance\|memory\|precommit [--base ref]` | 统一门禁 |

## 子命令语法与参数
- `fim version`：版本/提交/构建时间。
- `fim admin hash-password`：stdin→bcrypt；空/超72字节返2。
- `fim config check -f <yaml> --service <gateway|auth|user|conversation|file|group|log|system>`：缺省 `FIM_CONFIG`；启动共用。
- `fim health [--url base] [--timeout 3s]`：默认 `127.0.0.1:8888/healthz`；200 且 `code=0` 返0。
- `fim reconcile --conversation-dsn <dsn> [--group-dsn|--user-dsn|--file-dsn] [--fix] [--json]`：修孤儿成员/消息/尾时间/群人数；余>0 返1。
- `fim outbox replay --dsn <dsn> [--ids a,b] [--limit 100] [--json]`：缺省 `FIM_DB_DSN`；重置失败/DLQ 未租约行≤1000。
- `ci.py sql`：校验 00~60 基线与 001~010 迁移幂等。

## Profile 与配置加载
- `-f` > `FIM_CONFIG` > 默认；敏感项走环境变量；启动与 `config check` 同校验，失败拒启。
- `gateway.yaml`：`MetricsListenOn`（默认 `127.0.0.1:9100`，loopback `/metrics`，空关闭）；HTTP 三超时>0；`WS.PongTimeout>HeartbeatInterval`；`File.DownloadAllowedHosts` 默认仅 loopback。
- RPC 服务：`FIM_METRICS_LISTEN` 开启 loopback 指标（auth9101/conv9102/group9103/file9104/log9105/system9106/user9107），非 loopback 拒绝；指标告警见 `docs/observability.md`、`deploy/observability/`。
- 校验硬上限：账号64/密码128/昵称128/正则256B/文本65536rune；`*Max<=0` 回退硬上限；账号昵称先 trim 计数。
- 前端 `runtime.ts`：默认<`VITE_*`<`config.json`<`window.__FIM_CONFIG__`。

## 插件与迁移
无 CLI 插件；systemd/Vite；`fim-reconcile.timer` 每小时对账。基线 00~60，`setup.sh`/`migrate.sh` 幂等执行 001~010；初始 `admin` 由 `FIM_ADMIN_PASSWORD` 或随机注入，强制首次改密。

## 环境变量与权限
均 `FIM_` 前缀，需 `*_DB_DSN`、`ADMIN_TOKEN`、`REDIS_*`、`KAFKA_BROKERS`、`*_RPC_ENDPOINTS`、`OSS_*`、`*_JWT_*_KEY`、`CALL_TURN_SECRET`、`GATEWAY_WS_INSTANCE_ID`、`LOG_LEVEL`、`METRICS_LISTEN` 等；令牌存 `localStorage`，禁打印；管理 RPC metadata `x-fim-admin-token`/`x-fim-actor-id`/`x-fim-actor-role=admin`，缺/错 20001，非管理员 20003。

## 接口契约
- 撤回 REST/WS：超24h `40004`。
- 编辑 REST/WS：仅本人文本、未撤回且24h内；超时 `40007`，其他 `40008`；outbox `message.edited`。
- 在线状态 `GET /api/v1/users/{id}/presence`：仅本人真实，他人 `hidden:true`、`online:false`；`presence.*` 仅内部跟踪。
- 文件：上传 `category` 先于 `file`；下载原名返回；非视频≤100MiB，视频≤500MiB；下载代理限白名单+超时+重定向上限。
- 管理 `/api/v1/admin/*` 需 Bearer（operator 只读，super 可写，首次改密）；封禁踢下线。
- 分页 `limit` 缺省走后端默认，否则 1..200；sync `items`≤100；建群/邀请成员数组≤500。
- 端口：gateway8888/RPC9094、auth9090、user9091、conv9095、file9096、group9097、log9098、system9099；指标9100~9107（loopback）。
- 追踪：响应头 `X-Request-Id`+W3C `traceparent`；入站合法 traceparent 复用 trace-id；zRPC 透传。
- 通话鉴权依次 `fim.user.User/IsFriend`（O(1) 点查）与 `IsBlocked`。
- 登录设备：同 UA 族/标签视为同设备，重登替代旧会话；设备ID≤64字符、设备名≤128、UA≤512。

## 典型示例
```powershell
FIM_DB_PASSWORD=<pw> bash deploy/wsl/setup.sh
.\bin\fim.exe config check -f configs\file.yaml --service file
.\bin\fim.exe health
bash deploy/wsl/migrate.sh
python scripts/ci.py all --base origin/main
```