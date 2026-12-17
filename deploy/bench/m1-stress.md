# 压测 / 基准记录（M1）
- 本阶段已落地微基准：`go test -tags=unit -run '^$' -bench . -benchtime=100x ./test/unit/auth ./test/unit/gateway`
  - `BenchmarkParseAccessToken-16`: 28350 ns/op（RS256 验签）
  - `BenchmarkMemoryLimiterAllow-16`: 224.0 ns/op（Redis 故障内存降级）
- 完整系统压力/容量测试（登录、鉴权、WS 握手/帧、并发连接、Redis 故障）属于 spec 规划的 E3（M5）范围，延期至 E3 执行并在 `docs/testing.md` 与 `deploy/bench/` 记录实测值与配置阈值回填；当前 `configs/gateway.yaml` 相关阈值为 dev 占位，不作为生产默认。
- CI 已配置 unit/integration/e2e 的 `-race` 与 regression 套件；GitHub Actions 通过本机 MySQL 服务注入 `FIM_TEST_MYSQL_DSN` 运行真实 MySQL 集成测试。
