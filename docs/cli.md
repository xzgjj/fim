# FIM CLI 文档

入口：`fim`（Go）、`web/` pnpm 脚本、`scripts/ci.py`。退出码：0 成功，1 失败，2 用法错误。

## 入口模式与命令列表

| 入口 | 命令 | 用途 | 主要参数 |
| --- | --- | --- | --- |
| fim | `fim version` | 版本/提交/构建时间 | 无 |
| fim | `fim config check` | 校验服务配置 | `-f <yaml>` 或 `FIM_CONFIG`；`--service gateway\|auth\|user\|conversation` |
| fim | `fim health` | 探测 `/healthz` | `--url <base>`（默认 `http://127.0.0.1:8888`）；`--timeout 3s` |
| web | `pnpm dev`/`build`/`preview` | 开发（5173）、构建到 `build/web`、预览 | `FIM_DEV_BACKEND` 覆盖代理 |
| web | `pnpm typecheck`/`test:unit`/`test:e2e`/`check:budget` | 类型检查（不产 JS）、Vitest 单测、Playwright E2E、gzip 预算（写 `build/web-budget.json`） | spec 路径可选；预算取 `runtime.ui.bundleBudgetKb` |
| ci | `python scripts/ci.py <cmd>` | `all` 默认或 `web\|quality\|tests\|budget\|docs\|sync\|governance\|memory\|precommit\|install-hooks` | `--base <ref>` |

## 子命令语法与参数

- `fim config check -f configs/gateway.yaml --service gateway`：`Load → ApplyEnv → Check`，缺必填项返回 1。
- `fim health --url http://127.0.0.1:8888 --timeout 3s`：HTTP 200 且信封 `code=0` 或 `status="ok"`；否则返回 1。
- `fim` 未知命令/缺参/非法 flag 返回 2，用法到 stderr；不写文件、不打印密钥；`fim help` 输出用法。
- `python scripts/ci.py web`：`pnpm typecheck`（检查 `web/src` 无残留 `.js`）→`test:unit`→`build`→`check:budget`→`test:e2e`；`all` 另含 Go 质量/测试、文档预算/同步、diff 预算与治理。

## Profile / 配置加载机制

- `fim` 配置即服务 Profile：`configs/{gateway,auth,user,conversation}.yaml`，优先级 `-f` > `FIM_CONFIG` > 默认值。环境变量覆盖：`FIM_DB_DSN`、`FIM_REDIS_ADDR`、`FIM_REDIS_PASSWORD`、`FIM_AUTH_JWT_PRIVATE_KEY`、`FIM_USER_RPC_ENDPOINTS`、`FIM_GATEWAY_JWT_PUBLIC_KEY`、`FIM_GATEWAY_WS_INSTANCE_ID`、`FIM_LOG_LEVEL`、`FIM_LOG_DIR`；敏感值只走环境变量。
- 前端：`web/src/config/runtime.ts` 是数值唯一出口，优先级 `默认值 < VITE_API_BASE_URL/VITE_WS_BASE_URL < /config.json < window.__FIM_CONFIG__`；`apiBaseUrl` 默认 `/api/v1`，代理目标取 `FIM_DEV_BACKEND`（默认 `http://127.0.0.1:8888`）。未实测参数带 `[需实测/查询硬件手册后填写]` 标注。

## 插件管理方式

无 CLI 插件管理命令；服务以独立二进制 + systemd 单元（`deploy/systemd/fim-*.service`）启停，前端为独立 SPA。新增插件命令须同步本文件并附单测。

## 环境变量与权限控制

- `fim` 仅用调用者权限，不提权；`config check` 不连数据库/Redis；`health` 仅访问指定 URL。
- 前端令牌仅存 `localStorage`（`fim.session`），禁止打印到控制台；`X-Device-Id` 来自 `fim.deviceId`。
- 前端需 Node 22 + pnpm 10；E2E 用本机 Playwright Chromium，CI 由 workflow 安装依赖与浏览器；本地未经同意不安装/升级外部软件。CI 规则文件变更需 PR 审批。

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
```

日常操作：

```powershell
.\bin\fim.exe version
.\bin\fim.exe health --url http://127.0.0.1:8888 --timeout 3s
cd web; pnpm dev
```

测试/脚本化调用（失败即停）：

```powershell
cd web; pnpm test:unit; pnpm test:e2e; pnpm check:budget
cd ..; python scripts/ci.py web; if ($LASTEXITCODE -ne 0) { throw "CI failed" }
```

错误场景（退出码 1/2）：

```powershell
.\bin\fim.exe config check -f missing.yaml --service gateway   # 1
.\bin\fim.exe health --service bad                              # 2
```