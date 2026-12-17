# FIM（Fengfeng Instant Messaging）

枫枫知道即时通讯微服务项目。目标是基于 Go 微服务技术栈，从 0 到 1 完成一套可运行的即时通讯系统。

## 服务划分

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
- 前端：Vue 3 / TypeScript、Element Plus、WebSocket、WebRTC

## 当前进度（M3）

- M1：`auth`（注册/登录/刷新轮换与重放检测/登出/多设备会话/封禁/WS 票据）、`user` 最小集（建档、查询、更新资料）、`gateway`（REST 统一信封与 JWT/会话鉴权、限流、CORS、`/ws` WebSocket Hub 握手/心跳/会话抽查/优雅下线）与 `fim` CLI（`version`、`config check`、`health`）。
- M2：`conversation`（会话/消息核心、幂等发送、游标历史、同步补拉、撤回/已读/置顶、outbox 事件）；`gateway` 推送与在线状态（Kafka `im.message` 消费、Redis 连接注册表、跨节点 PushRPC、presence，WS 接入 msg.* 与会话/消息 REST）；`web/` 前端实时聊天（Vue3 + TS + Vite + Pinia + Element Plus，登录页/会话列表/消息流/输入框/连接状态条，RealtimeClient 票据重连/心跳/ACK 重发/REST 降级/去重/补洞/已读置顶同步，Vitest + Playwright E2E + 构建体积预算）。
- M3：`user` 好友关系链（用户搜索/好友申请/双向好友/拉黑/账号状态同步与 `im.event.user` outbox）；`group` 群组服务（建群/搜索/我的群/成员/邀请/申请审批/角色/禁言/全员禁言/公告/解散/管理端封禁与 `im.event.group`）；`conversation` 集成群事件系统消息与 `CheckSendPermission` 群聊发送强校验；`gateway` 好友与群组 REST/WS 推送；`web/` 联系人与群管理界面（`/contacts`、`/groups`、`GroupManageDrawer`、实时事件刷新）。
- 配置位于 `configs/`，部署脚本位于 `deploy/`；设计文档与命令说明见本地 `docs/`（`docs/cli.md`、`docs/testing.md` 入库）。

## 目录约定

```text
.
├── app/         # auth / user / conversation / group / gateway 服务实现
├── cmd/         # CLI 入口（cmd/fim）
├── pkg/         # 公共库（errno、jwtx、redisx、ratelimit、wsproto、imdto、outbox、kafka 等）
├── configs/     # 服务 YAML 配置（密钥与 DSN 走环境变量）
├── deploy/      # WSL2/systemd/SQL/压测脚本
├── web/         # fim-web 前端工程（src / tests/unit / e2e）
├── build/       # 构建产物（被 .gitignore 忽略，不提交）
├── docs/        # 仅 docs/testing.md 与 docs/cli.md 纳入版本控制
├── logs/        # 运行日志（日志文件不提交，仅保留 .gitkeep 占位）
├── scripts/     # 仓库维护脚本与 CI 门禁
├── test/        # 测试目录（unit / integration / e2e / regression）
└── README.md    # 仓库根目录说明文档
```

- 测试策略与测试计数以 [docs/testing.md](docs/testing.md) 为唯一事实来源。
- `docs/` 下其余文档、根目录其余文档均被 `.gitignore` 忽略，包括后续新增文件。
- 构建输出统一放在 `build/`，运行日志统一写入 `logs/`；二者及临时文件均不纳入 Git 追踪。

## 日志规范

- **位置**：所有服务与脚本的运行日志统一写入根目录 `logs/`，按 `<服务名>.log` 命名，不提交到仓库。
- **大小与上限**：单文件达到 **10 MiB** 即按大小轮转（`<服务名>-时间戳.log`）；最多保留 **5 个** 历史文件，总占用硬上限 **60 MiB**，超出自动删除最旧文件；超过 **7 天** 的日志自动清理。
- **级别与调试**：默认 `info`；排查问题时通过环境变量 `FIM_LOG_LEVEL=debug` 临时开启（无需改代码），问题解决后恢复 `info`。生产环境禁止输出请求/响应正文和敏感字段（密码、token、手机号等需脱敏）。
- **格式**：每行包含时间、级别、服务名、`request_id`/`trace_id`、消息；错误日志附带 `error` 字段，必要时截断大字段（单字段建议 ≤ 256 字节），避免日志膨胀。
- **实现**：`pkg/logging` 同时写 stdout 与 `logs/<服务名>.log`（JSON/文本由配置决定），自动按上述大小/保留份数/总量/天数轮转；可用 `FIM_LOG_DIR` 临时覆盖目录（默认 `logs`）。日志文件打开失败时降级为仅 stdout，不阻塞服务启动。
- **可观测**：服务启动时打印日志目录、当前文件大小与上限；可执行以下命令查看实时占用：
  ```powershell
  Get-ChildItem logs -File | Select-Object Name, @{n='MB';e={[math]::Round($_.Length/1MB,2)}}
  ```

## 测试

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

## CI 与本地门禁

统一门禁入口为 `scripts/ci.py`，GitHub Actions（`.github/workflows/ci.yml`）与本地 Git 钩子调用同一套检查；规则与阈值见 [.ci/README.md](.ci/README.md)。

```bash
# 运行全量门禁
python scripts/ci.py

# 安装本地钩子：pre-commit 检查文档与计数，pre-push 运行全量门禁
python scripts/ci.py install-hooks

# 仅检查文档预算、重复段落、链接与本地未上传文档
python scripts/ci.py docs
```

- 文档预算：规划/要求文档 ≤ 3000 字，普通文档 ≤ 20000 字，记录/分析/设计文档不限；被 `.gitignore` 忽略的本地文档同样由本机扫描管理。
- CI 规则文件变更须由指定批准人 `@xzgjj` 在 PR 当前 HEAD 上批准，且批准人不能是提交人；规则只严不松，阈值只紧不宽。