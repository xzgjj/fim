# FIM CLI 文档

入口：`fim`（`cmd/fim`）、`web/` 的 pnpm 脚本、`scripts/ci.py`。退出码：0 成功，1 执行失败，2 用法错误。

## 入口模式与命令列表

| 入口 | 命令 | 用途 | 参数 |
| --- | --- | --- | --- |
| fim | `version` | 版本/提交/构建时间 | 无 |
| fim | `config check` | 校验服务配置 | `-f <yaml>` 或 `FIM_CONFIG`；`--service gateway\|auth\|user\|conversation\|group` |
| fim | `health` | 探测 `/healthz` | `--url <base>`（默认 `http://127.0.0.1:8888`）；`--timeout 3s` |
| web | `pnpm dev`/`build`/`preview` | 开发（5173）、构建到 `build/web`、预览 | `FIM_DEV_BACKEND` 覆盖代理 |
| web | `pnpm typecheck`/`test:unit`/`test:e2e`/`check:budget` | 类型检查（不产 JS）、Vitest 单测、Playwright E2E、gzip 预算 | spec 路径可选 |
| ci | `python scripts/ci.py <cmd>` | `all`（默认）或 `web\|quality\|tests\|budget\|docs\|sync\|governance\|memory\|precommit\|install-hooks` | `--base <ref>` |

## 子命令语法与参数

- `fim version`：打印元数据；多余参数返回 2。
- `fim config check -f configs/group.yaml --service group`：执行 `Load → ApplyEnv → Check`。文件缺失、YAML 非法或校验失败返回 1（错误写 stderr，不打印密钥）；缺少路径或 `--service` 非法返回 2；不连数据库/Redis。
- `fim health --url http://127.0.0.1:8888 --timeout 3s`：GET `/healthz`，HTTP 200 且 `code=0`，且 `status` 为空或为 `ok` 时返回 0；网络错误、响应非 JSON、非 200 或业务码异常返回 1；非法 flag 返回 2。
- `fim help` 输出用法；未知命令或无参数返回 2。
- `python scripts/ci.py web`：依次执行 `typecheck`（检查 `web/src` 无残留 `.js`）、`test:unit`、`build`、`check:budget`、`test:e2e`；`all` 另含 Go 质量与全部测试、文档预算/同步、diff 预算与治理。

## Profile / 配置加载机制

- 服务 Profile 为 `configs/{gateway,auth,user,conversation,group}.yaml`，路径优先级 `-f` > `FIM_CONFIG` > 默认值；敏感值只走环境变量。
- 环境变量覆盖：`FIM_DB_DSN`、`FIM_GROUP_DB_DSN`、`FIM_REDIS_ADDR`、`FIM_REDIS_PASSWORD`、`FIM_KAFKA_BROKERS`、`FIM_AUTH_JWT_PRIVATE_KEY`、`FIM_GATEWAY_JWT_PUBLIC_KEY`、`FIM_USER_RPC_ENDPOINTS`、`FIM_GROUP_RPC_ENDPOINTS`、`FIM_LOG_LEVEL`。
- 前端数值统一出口为 `web/src/config/runtime.ts`，优先级 `默认值 < VITE_* < /config.json < window.__FIM_CONFIG__`。

## 插件管理方式

当前无 CLI 插件管理命令。服务以独立 Go 二进制 + systemd 单元（`deploy/systemd/fim-*.service`）启停，前端为独立 SPA；新增插件须同步本文件并附单测。

## 环境变量与权限控制

- `fim` 仅使用调用者权限，不提权；`config check` 只读指定 YAML；`health` 只访问指定 URL。
- 前端令牌只存 `localStorage`（`fim.session`），禁止输出到控制台。
- 前端需 Node 22 + pnpm 10，E2E 用本机 Playwright Chromium；CI 规则文件变更需 PR 审批；未经同意不安装/升级外部软件。

## 典型使用示例（可复制）

安装/初始化：

```powershell
go build -o bin\fim.exe .\cmd\fim
cd web; pnpm install --frozen-lockfile; pnpm exec playwright install chromium; cd ..
```

配置校验：

```powershell
$env:FIM_GATEWAY_JWT_PUBLIC_KEY = ".\certs\public.pem"
.\bin\fim.exe config check -f configs\gateway.yaml --service gateway
.\bin\fim.exe config check -f configs\group.yaml --service group
```

日常操作：

```powershell
.\bin\fim.exe version
.\bin\fim.exe health --url http://127.0.0.1:8888 --timeout 3s
cd web; pnpm dev
```

脚本化调用（失败即停）：

```powershell
cd web; pnpm test:unit; pnpm test:e2e; pnpm check:budget
cd ..; python scripts/ci.py web; if ($LASTEXITCODE -ne 0) { throw "CI failed" }
```

错误场景（退出码 1/2）：

```powershell
.\bin\fim.exe config check -f missing.yaml --service group         # 1
.\bin\fim.exe health --url http://127.0.0.1:1 --timeout 200ms      # 1
```