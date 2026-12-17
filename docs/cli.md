# FIM CLI 文档

`fim` 是 FIM 的统一命令行入口（`cmd/fim`，逻辑在 `internal/cli`）。输出到 stdout/stderr，退出码：成功 0，执行失败 1，用法错误 2。

## 入口模式与命令列表

| 命令 | 用途 | 主要参数 | 退出码 |
| --- | --- | --- | --- |
| `fim version` | 打印版本、提交与构建时间 | 无 | 0 |
| `fim config check` | 校验服务配置（加载+环境变量覆盖+Check） | `-f <yaml>` 或 `FIM_CONFIG`；`--service gateway\|auth\|user` | 0/1/2 |
| `fim health` | 探测网关 `/healthz` | `--url <base-url>`（默认 `http://127.0.0.1:8888`）；`--timeout 3s` | 0/1/2 |
| `fim help` / `-h` | 打印用法 | 无 | 0 |

## 子命令语法与参数

- `fim version`：输出 `fim <version> (commit <commit>, built <time>)`，构建时可用 `-ldflags -X fim/internal/cli.Version=...` 注入。
- `fim config check -f configs/gateway.yaml --service gateway`：执行对应服务的 `Load → ApplyEnv → Check`；缺密钥/DSN 等必填项时返回 1 并打印具体错误。
- `fim health --url http://127.0.0.1:8888 --timeout 3s`：GET `/healthz`，要求 HTTP 200 且响应信封 `code=0` 或 `status="ok"`；解码失败、非 200、超时返回 1。
- 未知命令、缺少参数或非法 flag 返回 2，用法打印到 stderr。子命令不写文件，不打印密钥或令牌。

## Profile / 配置加载机制

CLI 无独立 Profile 文件；各服务 Profile 即 YAML 配置：`configs/gateway.yaml`、`configs/auth.yaml`、`configs/user.yaml`。`-f` 优先于 `FIM_CONFIG`。加载后按环境变量覆盖：`FIM_DB_DSN`、`FIM_REDIS_ADDR`、`FIM_REDIS_PASSWORD`、`FIM_AUTH_JWT_PRIVATE_KEY`、`FIM_USER_RPC_ENDPOINTS`、`FIM_GATEWAY_JWT_PUBLIC_KEY`、`FIM_GATEWAY_WS_INSTANCE_ID`、`FIM_LOG_LEVEL`、`FIM_LOG_DIR`。敏感信息只经环境变量注入，不入库 YAML。

## 插件管理方式

当前 M1 阶段未实现 CLI 插件管理命令，也不安装/卸载软件。服务模块以独立可执行文件与 systemd 单元（`deploy/systemd/fim-*.service`）启停；后续新增插件命令须同步更新本文件并附单测。

## 环境变量与权限控制

CLI 只使用调用者自身权限，不申请提权、不写系统配置；仅发起本地或指定 URL 的 HTTP 请求。环境变量只用于上述配置覆盖；`config check` 只校验，不连接数据库/Redis，不启动服务。禁止把真实密码、JWT 私钥、令牌写入命令行历史或文档示例。

## 典型使用示例（可直接复制）

安装/构建：

```powershell
go build -o bin\fim.exe .\cmd\fim
Copy-Item configs\defaults.example.yaml configs\gateway.yaml -ErrorAction SilentlyContinue
```

初始化/配置校验（先导出密钥与 DSN）：

```powershell
$env:FIM_GATEWAY_JWT_PUBLIC_KEY = ".\certs\public.pem"
.\bin\fim.exe config check -f configs\gateway.yaml --service gateway
```

日常操作：

```powershell
.\bin\fim.exe version
.\bin\fim.exe health --url http://127.0.0.1:8888 --timeout 3s
```

脚本化调用（失败即停）：

```powershell
.\bin\fim.exe health --url http://127.0.0.1:8888; if ($LASTEXITCODE -ne 0) { throw "gateway unhealthy" }
```

```bash
BIN=./bin/fim; "$BIN" config check -f configs/auth.yaml --service auth && "$BIN" health
```

错误场景示例（预期退出码 1/2）：

```powershell
.\bin\fim.exe config check -f missing.yaml --service gateway   # 1
.\bin\fim.exe health --service bad                              # 2
```