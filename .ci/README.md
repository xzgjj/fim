# CI 规则与门禁说明

本目录存放 CI 机器可读策略 `policy.json`。所有检查由 `scripts/ci.py` 统一执行，GitHub Actions 与本地 Git 钩子调用同一入口，阈值以 `policy.json` 为准。

## 自动门禁

| 检查 | 规则 | 阈值/判定 | 豁免方式 |
| --- | --- | --- | --- |
| 文档预算 | 规划/要求文档 `CLAUDE.md`、`implementation_plan*.md`、`AGENT_EXECUTION_PROTOCOL.md`、`SPEC.md`、`cli.md` | ≤ 3000 字符 | 人工评审后调整，不允许私自放宽 |
| 文档预算 | 记录/分析/设计类文档（文件名含 分析/记录/调研/构想/设计/架构/需求拆解/对标/analysis/record/notes/design/architecture） | 不设上限 | 无需豁免 |
| 文档预算 | 其他文档（含 README、testing.md 与被忽略的本地文档） | ≤ 20000 字符 | 拆分文档 |
| 文档质量 | 重复段落、失效的相对 Markdown 链接、`docs/testing.md` 计数一致性 | 重复段落（≥30 字符）零容忍；链接必须可解析；计数必须同步 | 删除重复或运行生成脚本 |
| 重复与抽象 | Go 代码重复行块比例、未使用代码、`golangci-lint` | 重复率 ≤ 5%（≥8 行连续块）；lint 零错误 | 重构 |
| 改动范围 | 小任务不得膨胀为大范围重构；Diff 预算（白名单含 `app/**`、`web/**`） | ≤ 25 个文件、≤ 800 行改动，且命中路径白名单 | PR 标签 `ci:override-diff-budget` 或 `ci:override-scope` + 指定批准人评审；非 PR 运行仅记录不拦截，PR CI 强制审批 |
| 代码可读性 | `gofmt`、`go vet`、`go build`、类型检查、圈复杂度、Go 单测 | 圈复杂度 ≤ 15（剔除 `_test.go` 重复率）；`go test -tags=unit -count=1 ./test/unit/...` 零失败；CI 中有 Go 模块时启用 `golangci-lint` | 重构 |
| 测试保护 | 受保护回归目录 `test/regression/**`、测试函数删除、已有测试新增 `t.Skip` | 改动/删除/跳过必须告警 | PR 标签 `ci:override-protected-test` 或 `ci:override-test-change` + 指定批准人评审 |
| CI 规则变更 | `.github/**`、`.ci/**`、`.githooks/**`、CI 脚本、策略文档等 | 必须由指定批准人 `@xzgjj` 批准；非单人场景下批准人不能是提交人 | 指定批准人评审通过；单人仓库支持当前 HEAD 绑定的 `/ci approve <HEAD_SHA>` 自批评论；规则只严不松、阈值只紧不宽 |
| 内存安全 | 检测 C/C++ 源码与 Go cgo；若存在则要求 CI 具备 ASan/UBSan/TSan 任务 | 无 C/C++/cgo 时仅要求 Go `-race`；出现后强制补齐 sanitizer 任务 | 不得豁免 |
| 本地文档 | 被 `.gitignore` 忽略的文档（如 `docs/fim构想.md`） | 由本机扫描纳入同一套文档预算/重复检查 | 无需上传 |

## 约定

- 首次引入即基线：基线提交引入策略时不要求历史审批，此后规则文件变更全部受控。
- 判定只认实测：计数、Diff、重复率、复杂度均从仓库与 Git 差异实时计算，不采信手工声明。
- 例外由人批准：PR 标签只表示申请豁免，仍需指定批准人给出当前 HEAD 的通过评审。单人仓库（PR 作者即指定批准人）因 GitHub 禁止自审，可在 PR 评论中单独一行写入 `/ci approve <完整当前 HEAD SHA>` 作为提交绑定的自批记录；新推送会使旧记录失效，且仅当 `policy.json` 中 `ci.allow_self_approval` 为 `true` 时生效。该机制同样需要配合对应豁免标签，不能跳过门禁本身。
- 重试限制：CI 工作流设置 `concurrency` 与 `timeout-minutes: 20`，不包含自动重试循环；人工重跑最多 2 次，超过需排查根因。
- 本地钩子：运行 `python scripts/ci.py install-hooks` 启用 `.githooks/`；`pre-commit` 检查文档/计数/语法，`pre-push` 运行全量门禁。
- 统一入口：`python scripts/ci.py`（Windows）或 `python3 scripts/ci.py`（Linux/macOS），也可用 `make ci`。
- PR 审批类治理（规则文件变更、Diff 预算/范围豁免、受保护测试变更的 override、策略放宽豁免）只在 GitHub `pull_request` 上下文判定：标签、指定批准人在当前 HEAD 的批准或 `/ci approve <完整当前 HEAD sha>` 评论都绑定 PR，本地 pre-push 阶段无法满足。因此本地/非 PR 运行（包括设置了 `CI` 环境变量的本地运行）与合并后的 `push main` 一样，对这些项只输出 `[SKIP] ... PR CI enforces ...` 记录，不拦截 `git push`；推送分支后请开 PR，由 PR CI 严格检查并在合并前拦截。文档、质量、Go 单测、前端测试等实际检查在本地仍严格判定。规则变更请走 PR 并取得 `@xzgjj` 在当前 HEAD 的批准。
- 远端仅在 `push main` 与 `pull_request` 触发完整 CI：`push main` 是合并后验证，跳过仅能在 PR 上下文完成的审批/范围豁免门禁；`pull_request` 严格检查规则审批、Diff 预算与测试保护。
