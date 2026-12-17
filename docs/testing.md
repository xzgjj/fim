# 测试策略（Testing Strategy）

本文档是 FIM 项目**测试策略的唯一事实来源**。测试目录分层见 [test/README.md](../test/README.md)。

## 维护规则

- 策略表由人工维护 `Scope`、`Level`、`Runner`、`Args` 与元数据中的非计数字段（如 `dir`）。
- 元数据中的 `files`、`tests`、`benchmarks` 为**脚本生成计数**：由 `scripts/gen_testing.py` 扫描 `test/` 下 `*_test.go` 自动回写，请勿手工修改。
- 计数口径：`files` = `*_test.go` 文件数；`tests` = `func TestXxx(` 数量；`benchmarks` = `func BenchmarkXxx(` 数量。
- 新增/调整策略行或测试后，运行 `python3 scripts/gen_testing.py` 重新生成；CI 通过 `python3 scripts/gen_testing.py --check` 校验是否已同步。
- 测试覆盖策略：依据 `docs/研究/fim需求拆解与交付对标.md` 生成基础测试用例，明确本阶段的单元测试（unit）与集成测试（integration）覆盖目标——核心模块覆盖率不低于 95%，且每个错误码路径与每条 P0/P1 需求验收点均有对应单元/集成用例，阶段验收时以覆盖率报告与需求-用例映射表为准。

## 策略表

<!-- BEGIN:TEST_STRATEGY -->
| Scope 作用域 | Level 级别 | Runner 运行器 | Args 参数 | Metadata 元数据 |
| --- | --- | --- | --- | --- |
| auth | unit | go test | `-tags=unit -race -count=1 -shuffle=on ./test/unit/auth/...` | dir=test/unit/auth; files=10; tests=43; benchmarks=1 |
| conversation | unit | go test | `-tags=unit -race -count=1 -shuffle=on ./test/unit/conversation/...` | dir=test/unit/conversation; files=0; tests=0; benchmarks=0 |
| file | unit | go test | `-tags=unit -race -count=1 -shuffle=on ./test/unit/file/...` | dir=test/unit/file; files=0; tests=0; benchmarks=0 |
| gateway | unit | go test | `-tags=unit -race -count=1 -shuffle=on ./test/unit/gateway/...` | dir=test/unit/gateway; files=10; tests=59; benchmarks=1 |
| group | unit | go test | `-tags=unit -race -count=1 -shuffle=on ./test/unit/group/...` | dir=test/unit/group; files=0; tests=0; benchmarks=0 |
| log | unit | go test | `-tags=unit -race -count=1 -shuffle=on ./test/unit/log/...` | dir=test/unit/log; files=0; tests=0; benchmarks=0 |
| system | unit | go test | `-tags=unit -race -count=1 -shuffle=on ./test/unit/system/...` | dir=test/unit/system; files=0; tests=0; benchmarks=0 |
| user | unit | go test | `-tags=unit -race -count=1 -shuffle=on ./test/unit/user/...` | dir=test/unit/user; files=1; tests=9; benchmarks=0 |
| auth | integration | go test | `-tags=integration -count=1 -timeout=5m ./test/integration/auth/...` | dir=test/integration/auth; files=2; tests=5; benchmarks=0 |
| conversation | integration | go test | `-tags=integration -count=1 -timeout=5m ./test/integration/conversation/...` | dir=test/integration/conversation; files=0; tests=0; benchmarks=0 |
| file | integration | go test | `-tags=integration -count=1 -timeout=5m ./test/integration/file/...` | dir=test/integration/file; files=0; tests=0; benchmarks=0 |
| gateway | integration | go test | `-tags=integration -count=1 -timeout=5m ./test/integration/gateway/...` | dir=test/integration/gateway; files=2; tests=5; benchmarks=0 |
| group | integration | go test | `-tags=integration -count=1 -timeout=5m ./test/integration/group/...` | dir=test/integration/group; files=0; tests=0; benchmarks=0 |
| log | integration | go test | `-tags=integration -count=1 -timeout=5m ./test/integration/log/...` | dir=test/integration/log; files=0; tests=0; benchmarks=0 |
| system | integration | go test | `-tags=integration -count=1 -timeout=5m ./test/integration/system/...` | dir=test/integration/system; files=0; tests=0; benchmarks=0 |
| user | integration | go test | `-tags=integration -count=1 -timeout=5m ./test/integration/user/...` | dir=test/integration/user; files=0; tests=0; benchmarks=0 |
| cross-service | e2e | go test | `-tags=e2e -count=1 -timeout=10m ./test/e2e/...` | dir=test/e2e; files=1; tests=1; benchmarks=0 |
| cross-service | regression | go test | `-tags=regression -count=1 -timeout=10m ./test/regression/...` | dir=test/regression; files=1; tests=1; benchmarks=0 |
<!-- END:TEST_STRATEGY -->