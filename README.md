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

- 后端：go-zero、gorm、Redis、MySQL、Kafka、docker-compose
- 前端：Vue 3 / TypeScript、Element Plus、WebSocket、WebRTC

## 目录约定

```text
.
├── docs/        # 仅 docs/testing.md 与 docs/cli.md 纳入版本控制
├── scripts/     # 仓库维护脚本
├── test/        # 测试目录（按级别与服务分层）
└── README.md    # 仓库根目录唯一纳入版本控制的文档
```

- 测试策略与测试计数以 [docs/testing.md](docs/testing.md) 为唯一事实来源。
- `docs/` 下其余文档、根目录其余文档均被 `.gitignore` 忽略，包括后续新增文件。

## 测试

```bash
# 重新生成 docs/testing.md 中的测试计数
python3 scripts/gen_testing.py

# 校验文档计数是否与 test/ 实际内容一致（CI 使用）
python3 scripts/gen_testing.py --check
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