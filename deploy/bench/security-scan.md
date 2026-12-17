# 依赖与安全扫描记录（M2 / 2026-12-18）

## 执行方式与结果

| 检查 | 命令 / 方法 | 结果 | 说明 |
| --- | --- | --- | --- |
| Go 模块校验 | `go mod verify` | 通过（`all modules verified`） | 本地模块缓存完整，无篡改。 |
| Go 模块清单 | `go list -m all` | 247 行（含主模块） | `M2` 分支模块图。 |
| Go 漏洞扫描（无安装） | 查询 OSV API `/v1/querybatch`，遍历 `go list -m -json all` 的 246 个依赖模块，并用 `go mod why -m` 区分是否被主模块实际引用 | 发现 28 条 OSV 记录，集中在 3 个模块组；详见下表 | 环境未安装 `govulncheck`/`trivy`/`osv-scanner`，遵循不擅自安装软件约束，未安装新工具；OSV 模块级查询不等同于 `govulncheck` 调用图级可达性分析。 |
| 前端依赖审计（无安装） | `pnpm audit --registry https://registry.npmjs.org --json`（`web/`） | 5 条 moderate，0 high/critical；全部位于 `@vue/test-utils > js-beautify` 开发/测试依赖链 | 默认镜像 `registry.npmmirror.com` 不支持 audit 接口，显式切到 npm 官方 registry 执行。 |

## Go 漏洞扫描明细（OSV，模块级）

| 模块 | 版本 | 是否被主模块引用（`go mod why`） | OSV / GHSA | 摘要 / 修复版本 | 处置 |
| --- | --- | --- | --- | --- | --- |
| `github.com/rabbitmq/amqp091-go` | `v1.9.0` | 否（`main module does not need module`） | 11 条 GHSA + 11 条 GO 记录 | 仅存在于模块图、不在构建/运行依赖链；可随依赖整理移除 | 非运行风险；不擅自改依赖锁定，记录待清理。 |
| `github.com/yuin/goldmark` | `v1.4.13` | 否 | `GO-2026-5320`（XSS，修复 `v1.7.17`） | 未被主模块引用 | 非运行风险。 |
| `go.opentelemetry.io/otel` / `otel/sdk` / `otel/trace` | `v1.46.0` | 是（经 go-zero `core/logx`、`core/trace` 间接引入） | `GO-2026-6974`、`GHSA-q7gw-24fr-5p69`（AttributeValueLengthLimit 被 U+FFFD 绕过）、`GO-2026-6975`（W3C baggage 解析内存放大） | 修复版本 `v1.47.0`（patch 级） | **未升级**：用户约束“未经明确同意不得安装/卸载/升级软件”；记录为待批准整改项，建议获准后升级 otel 至 `v1.47.0` 并复跑全量 CI。 |

## 前端依赖审计明细

- `minimatch`（经 `@vue/test-utils > js-beautify > editorconfig > minimatch`，2 条 moderate）：修复 `>=11.0.1` / `>=11.0.8`。
- `glob`（经 `@vue/test-utils > js-beautify > glob`，3 条 moderate）：修复 `>=13.0.7` / `>=14.0.6`。
- 均为测试工具链的开发依赖；运行时首屏产物不包含该链路。按“未经同意不升级依赖”原则仅记录，未执行 `pnpm update`。

## 限制与后续

- 具备 `golangci-lint`、`govulncheck` 与依赖升级审批的环境需重跑：`go run golang.org/x/vuln/cmd/govulncheck ./...`、`pnpm audit`，并验收 otel `v1.47.0` 升级后的测试与覆盖率。
- CI 工作流未接入漏洞门禁脚本（避免在无审批环境擅自新增强制依赖升级规则）；本文件与 `docs/testing.md` 作为当前扫描证据与残余风险台账。