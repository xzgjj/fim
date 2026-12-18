# FIM CLI 文档

入口：`fim`（`cmd/fim`）、`web/` pnpm 脚本、`scripts/ci.py`。退出码：0 成功、1 失败、2 用法错误。

## 入口与命令列表

| 入口 | 命令 | 用途/参数 |
| --- | --- | --- |
| fim | `version` | 版本/提交/构建时间 |
| fim | `config check` | 校验配置：`-f <yaml>` 或 `FIM_CONFIG`，`--service gateway\|auth\|user\|conversation\|file\|group` |
| fim | `health` | 探测 `/healthz`：`--url`（默认 127.0.0.1:8888）、`--timeout 3s` |
| web | `pnpm dev/build/preview` | 开发 5173、构建 `build/web`；`FIM_DEV_BACKEND` 覆盖代理 |
| web | `pnpm typecheck/test:unit/test:e2e/check:budget` | 类型检查、Vitest、Playwright、gzip 预算 |
| ci | `python scripts/ci.py <cmd>` | `all` 或 `web\|quality\|tests\|budget\|docs\|sync\|governance\|memory` 等；`--base <ref>` |

## 子命令语法

- `fim config check -f configs/file.yaml --service file`：`Load→ApplyEnv→Check`；失败返回 1（stderr 不含密钥），缺路径或非法 `--service` 返回 2，不连数据库/Redis。
- `fim health --url http://127.0.0.1:8888 --timeout 3s`：HTTP 200 且 `code=0`、`status` 空/`ok` 返回 0，否则 1；`fim help` 打印用法。
- `ci.py web`：`typecheck`（禁残留 `.js`）、`test:unit`、`build`、`check:budget`、`test:e2e`；`all` 另含 Go 质量/测试、文档预算/同步、diff 预算与治理。
- 对外契约：`/api/v1/files/upload`（multipart，category 先于 file）、`/api/v1/files/{id}`、`/api/v1/call/ice`、WS `call.*`；`msgType` 2–5 仅接受 `{fileId,duration,width,height,posterFileId}`，6–8 禁直发。

## Profile 与配置加载

- Profile：`configs/{gateway,auth,user,conversation,file,group}.yaml`，`-f > FIM_CONFIG > 默认值`，敏感值仅走环境变量；`configs/file.yaml` 含 NodeID 6、127.0.0.1:9096、MySQL/Kafka/OSS 与周期任务。
- 环境变量（均以 `FIM_` 开头）：`DB_DSN`、`FILE_DB_DSN`、`GROUP_DB_DSN`、`REDIS_ADDR/PASSWORD`、`KAFKA_BROKERS`、`AUTH_JWT_PRIVATE_KEY`、`GATEWAY_JWT_PUBLIC_KEY`、`{USER,CONVERSATION,FILE,GROUP}_RPC_ENDPOINTS`、`OSS_ENDPOINT/ACCESS_KEY/SECRET_KEY`、`CALL_TURN_SECRET`、`GATEWAY_WS_INSTANCE_ID`、`LOG_LEVEL`；`TEST_MYSQL_DSN` 仅集成测试（未设为 SKIP）。
- 前端数值唯一出口 `web/src/config/runtime.ts`：`默认值 < VITE_* < /config.json < window.__FIM_CONFIG__`。

## 插件管理

无 CLI 插件。服务为 Go 二进制 + systemd 单元（`deploy/systemd/fim-*.service`），前端为 SPA；SQL 基线 00～60 由 `setup.sh` 导入，`start.sh` 构建 `fim-file`；新增插件须同步本文件并附单测。

## 权限控制

`fim` 仅用调用者权限；令牌仅存 `localStorage`（`fim.session`），禁止输出到控制台；前端需 Node 22 + pnpm 10；规则文件变更需审批；未经同意不安装/升级软件。

## 典型示例

```powershell
# 安装
go build -o bin\fim.exe .\cmd\fim
cd web; pnpm install --frozen-lockfile; pnpm exec playwright install chromium; cd ..

# 配置校验
$env:FIM_OSS_ENDPOINT="http://127.0.0.1:9000"; $env:FIM_OSS_ACCESS_KEY="<ak>"; $env:FIM_OSS_SECRET_KEY="<sk>"
$env:FIM_FILE_DB_DSN="fim:<pw>@tcp(127.0.0.1:3306)/fim_file?charset=utf8mb4&parseTime=True&loc=Local"
.\bin\fim.exe config check -f configs\file.yaml --service file

# 日常/文件/通话
.\bin\fim.exe health --url http://127.0.0.1:8888 --timeout 3s
$h=@{Authorization="Bearer $token"}
Invoke-RestMethod -Method Post "http://127.0.0.1:8888/api/v1/files/upload?category=1" -Headers $h -Form @{file=Get-Item .\pic.png}
Invoke-RestMethod "http://127.0.0.1:8888/api/v1/call/ice" -Headers $h

# 脚本化
cd web; pnpm test:unit; pnpm test:e2e; pnpm check:budget; cd ..
python scripts/ci.py web; if ($LASTEXITCODE -ne 0) { throw "CI failed" }
```