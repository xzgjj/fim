# FIM（Fengfeng Instant Messaging）

中文 | [English](README.en.md)



## 项目简介

- 即时通讯微服务项目。目标是基于 Go 微服务技术栈完成一份即时通讯系统。对go内容进行梳理，立即go并发和项目的情况 ；并且了解对中间件的使用 
- 功能核心在后端 非前端 ；



## 核心功能

- 核心工具就是微服务支持的FIM 通讯，类似微信，抖音等等聊天功能；

**账号与认证（auth）**：注册、登录、刷新令牌轮换与重放检测、登出、多设备会话、账号封禁、WebSocket 票据签发。

**用户与好友关系（user）**：用户建档与资料查询更新、用户搜索、好友申请与审批、双向好友、拉黑、账号状态同步事件。

**会话与消息（conversation）**：单聊会话、幂等发送、游标历史、同步补拉、撤回、已读、置顶；集成群事件生成系统消息，并做群聊发送权限强校验。

**群组（group）**：建群、搜索、我的群、成员管理、邀请、申请审批、角色、禁言与全员禁言、公告（每群最多 2 条，支持编辑替换与删除）、解散，以及管理端封禁 / 解封。

**网关与推送（gateway）**：统一响应信封、JWT 与会话鉴权、限流、CORS、`/healthz`；`/ws` WebSocket Hub 负责握手、心跳、会话抽查和优雅下线；通过 Kafka 消费消息事件并推送，维护 Redis 连接注册表和在线状态（presence），支持跨节点 PushRPC。

**前端实时聊天（web/）**：登录页、会话列表、消息流、输入框、连接状态条；支持票据重连、心跳、ACK 重发、REST 降级、去重、补洞和已读 / 置顶同步；另有联系人页（`/contacts`）与群管理界面（`/groups`、`GroupManageDrawer`）。

**CLI（fim）**：`version`、`config check`、`health`，覆盖配置校验与服务健康探测



- 通讯系统服务：覆盖账号认证、单聊与群聊、好友关系链、在线推送与 WebSocket 实时通信

| 服务 | 职责 |
| --- | --- |
| user | 用户信息、好友搜索与好友关系 |
| auth | 登录认证、会话与鉴权 |
| conversation | 单聊会话、消息收发、会话列表与置顶 |
| group | 群聊、群成员、群禁言与群搜索 |
| file | 文件上传、下载与安全访问 |
| log | 统一日志采集与服务 |
| system | 后台管理与运营统计 |
| gateway | API 网关、WebSocket 接入与路由 |





## 技术栈

- 后端：go-zero、gorm、Redis、MySQL、Kafka、WSL2（Ubuntu-26.04）原生 systemd 部署（不使用 Docker）

  前端：Vue 3 / TypeScript、Element Plus、WebSocket、WebRTC



- 语言与框架：Go 1.26、go-zero（`rest` / `zrpc`）、gorm、gorilla/websocket

中间件：MySQL 8.4、Redis 8、Kafka（KRaft 单节点）、etcd

鉴权与安全：RS256 JWT、refresh token 轮换、Redis 会话校验、WS 一次性票据、bcrypt

可靠性：事务 Outbox 投递 Kafka、消费端本地重试 + 指数退避 + DLQ（`im.event.dlq`）、成功后写入去重键（at-least-once）

前端工程：Vite、Pinia、Vue Router、axios、dayjs、ulid；测试使用 Vitest、Playwright；包管理 pnpm、Node 22

工具链：Python 3（`scripts/ci.py` 统一门禁）、GitHub Actions



## 快速开始



### 环境要求

- WSL2 发行版 `Ubuntu-26.04`（已启用 systemd）

Go 1.26（后端构建，可交叉编译 `GOOS=linux`）

Node 22 + pnpm 10（前端）

Python 3（CI 门禁脚本）



- 初始化并启动 WSL2 侧中间件与服务

```bash
# 在 WSL2 内执行（--group core 仅装 mysql/redis/etcd；full 追加 kafka/minio/coturn）
bash deploy/wsl/setup.sh --group full

# 按依赖顺序构建并启动 fim-* systemd 单元
bash deploy/wsl/start.sh --group full

# 查看单元状态、监听端口与网关健康检查
bash deploy/wsl/status.sh --group full

# 首次使用 full 组时预创建 Kafka topic（幂等）
bash deploy/sql/kafka-topics.sh
```



- **启动前端**

- 在 Windows 上直接于 `web` 目录启动开发服务器，再打开浏览器即可：

```
cd D:\go_project\fim\web
pnpm dev
```

浏览器访问 **http://localhost:5173**。`pnpm dev` 启动 Vite 开发服务器把 `/api` 和 `/ws` 请求代理到已运行的网关



-  CLI 自检

```powershell
go build -o bin\fim.exe .\cmd\fim
.\bin\fim.exe version
.\bin\fim.exe config check -f configs\gateway.yaml --service gateway
.\bin\fim.exe health --url http://127.0.0.1:8888 --timeout 3s
```



## 目录

```text
.
├── app/         # auth / user / conversation / group / gateway 服务实现
├── cmd/         # CLI 入口（cmd/fim）
├── pkg/         # 公共库（errno、jwtx、redisx、ratelimit、wsproto、imdto、outbox、kafka、lifecycle、safe 等）
├── configs/     # 服务 YAML 配置（密钥与 DSN 走环境变量）与 defaults.example.yaml
├── deploy/      # WSL2/systemd/SQL/压测脚本
│   ├── wsl/     # setup.sh / start.sh / stop.sh / status.sh / lib.sh
│   ├── systemd/ # fim-*.service 单元定义
│   ├── sql/     # 00_schemas.sql、10_auth.sql、20_user.sql、30_conversation.sql、40_group.sql
│   ├── conf/    # etcd / Kafka / coturn 配置
│   └── bench/   # m2load 压测工具与基线记录
├── web/         # fim-web 前端工程（src / tests/unit / e2e）
├── build/       # 构建产物（被 .gitignore 忽略，不提交）
├── docs/        # 仅 docs/testing.md 与 docs/cli.md 纳入版本控制
├── logs/        # 运行日志（日志文件不提交，仅保留 .gitkeep 占位）
├── scripts/     # 仓库维护脚本与 CI 门禁（ci.py、gen_testing.py）
├── test/        # 测试目录（unit / integration / e2e / regression）
└── README.md    # 仓库根目录说明文档
```

- 测试策略与测试计数以 [docs/testing.md](docs/testing.md) 为唯一事实来源。
- `docs/` 下其余文档、根目录其余文档均被 `.gitignore` 忽略，包括后续新增文件。
- 构建输出统一放在 `build/`，运行日志统一写入 `logs/`；二者及临时文件均不纳入 Git 追踪。



## 运行方式



- 服务端口

| 组件 | 地址 | 说明 |
| --- | --- | --- |
| gateway | `127.0.0.1:8888` | HTTP REST + WebSocket，Windows 经 localhost 转发访问 |
| gateway RPC | `127.0.0.1:9094` | 跨节点推送（PushRPC） |
| auth | `127.0.0.1:9090` | zRPC |
| user | `127.0.0.1:9091` | zRPC |
| group | `127.0.0.1:9097` | zRPC |
| conversation | `127.0.0.1:9095` | zRPC |
| file / log / system | `127.0.0.1:9096` / `9098` / `9099` | zRPC |
| metrics | `127.0.0.1:9100`（gateway）；`9101` auth / `9102` conversation / `9103` group / `9104` file / `9105` log / `9106` system / `9107` user | Prometheus `/metrics`，仅 loopback；详见 `docs/observability.md` |
| MySQL / Redis / etcd / Kafka | `3306` / `6379` / `2379` / `9092` | WSL2 内运行 |



- 测试命令

```bash
# 重新生成 docs/testing.md 中的测试计数
python3 scripts/gen_testing.py

# 校验文档计数是否与 test/ 实际内容一致（CI 使用）
python3 scripts/gen_testing.py --check

# 分层测试（CI 自动执行）
go test -tags=unit -count=1 ./test/unit/...
go test -tags=integration -p 1 -count=1 ./test/integration/...   # 真实 MySQL 用例需设置 FIM_TEST_MYSQL_DSN；共享 outbox 表串行包执行
go test -tags=e2e -count=1 ./test/e2e/...

# CLI 自检
go run ./cmd/fim version
go run ./cmd/fim health --url http://127.0.0.1:8888

# 前端类型检查、单测、构建、体积预算与 E2E（也可运行 python scripts/ci.py web）
cd web
pnpm typecheck
pnpm test:unit
pnpm build
pnpm check:budget
pnpm test:e2e
```



## 使用说明



- **CLI 命令**

入口为 `fim`（`cmd/fim`），退出码：`0` 成功，`1` 执行失败，`2` 用法错误。完整说明见 `docs/cli.md`。

| 命令 | 用途 | 示例 |
| --- | --- | --- |
| `fim version` | 打印版本 / 提交 / 构建时间 | `.\bin\fim.exe version` |
| `fim config check` | 校验服务配置（`Load → ApplyEnv → Check`，不连库） | `.\bin\fim.exe config check -f configs\group.yaml --service group` |
| `fim health` | 探测 `/healthz` | `.\bin\fim.exe health --url http://127.0.0.1:8888 --timeout 3s` |
| `fim help` | 输出用法 | `.\bin\fim.exe help` |



- **前端脚本（web）**

| 命令 | 用途 |
| --- | --- |
| `pnpm dev` | 启动开发服务器（5173，代理到 8888） |
| `pnpm build` | 类型检查并构建到 `build/web` |
| `pnpm preview` | 预览构建产物 |
| `pnpm typecheck` | 类型检查（不产 JS） |
| `pnpm test:unit` | Vitest 单测 |
| `pnpm test:e2e` | Playwright 端到端测试 |
| `pnpm check:budget` | 首屏 gzip 体积预算检查 |





## 部署说明

项目采用 **WSL2（Ubuntu-26.04）原生 systemd 部署**，不提供 Dockerfile 与 docker-compose；Windows 仅作为访问端与浏览器宿主。

- **中间件与环境**：`deploy/wsl/setup.sh --group core|full` 安装并初始化 MySQL、Redis、etcd（core），以及 Kafka、MinIO、coturn（full）；服务单元定义在 `deploy/systemd/fim-*.service`。
- **后端发布**：`deploy/wsl/start.sh` 会交叉编译 `GOOS=linux GOARCH=amd64` 的二进制到 `build/bin`，再按依赖顺序 `systemctl start` 各单元（mysql → redis → etcd → user → auth → group → conversation → gateway，full 组追加 kafka / minio / coturn）。
- **生命周期**：`deploy/wsl/stop.sh --group full` 逆序停止；服务内置优雅退出（后台循环 `cancel → wait → cleanup`，网关 WebSocket 下发 `server.reconnect` 后等待连接排空）。
- **数据库**：建表脚本位于 `deploy/sql/`（`00_schemas.sql`、`10_auth.sql`、`20_user.sql`、`30_conversation.sql`、`40_group.sql`、`50_file.sql`、`60_log_system.sql`）；`90_demo_cheese_family.sql` 为本地演示数据，不属于正式交付物。



- **Kafka**：首次部署在 full 组启动后执行 `bash deploy/sql/kafka-topics.sh` 预创建全部 topic（含 `im.event.dlq`）。
- **前端发布**：`cd web && pnpm build` 产物输出到 `build/web/`，由静态服务器托管；开发与联调使用 `pnpm dev`（5173）或 `pnpm preview`。
- **访问与反向代理**：默认监听 `127.0.0.1`，Windows 通过 WSL localhost 转发访问；生产部署需按实际域名修改 `configs/gateway.yaml` 的 `AllowOrigins`、`Host` / `Port` 及 `JWT.PublicKeyPath` 等配置。
- **压测与基线**：`deploy/bench/` 存放 `m2load` 压测工具及 M1 / M2 压力基线、安全扫描、环境自检报告。
- **部署前检查**：`fim config check` 校验配置，`fim health` 确认网关可用；涉及数据库迁移的变更需单独评审后再执行。



## License

Apache License 2.0，详见 [LICENSE](LICENSE)。
