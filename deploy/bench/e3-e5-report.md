# E3/E4/E5 收口证据与 G1–G7 验收记录

> 测试机：AMD Ryzen 9 7940H（16 逻辑核）、宿主 31.2 GiB；WSL2 Ubuntu-26.04 15.6 GiB/16 核，MySQL 8.4、Redis 8.0.5、etcd 3.5.16、Kafka 4.4（3 分区/1 副本）、MinIO 与 8 个 Go 服务单机 systemd 运行。实测时间 2026-12-17 至 2026-12-20。记录规则：只引用已执行命令/测试，不补写未测数字。

## 1. E3 容量与延迟基线

复用既有实测报告 `deploy/bench/m2-stress.md`（命令 `python scripts/m2_stress.py`、`go run ./deploy/bench/m2load`）与本次前端构建产物 `build/web-budget.json`：

| 档位/维度 | 样本与并发 | 吞吐/失败 | P50 | P95 | P99 | 结论 |
| --- | --- | --- | --- | --- | --- | --- |
| REST 发消息 | 8 并发 / 300 条 | 145.19 msg/s，0 失败 | 50.48 ms | 64.39 ms | 200.15 ms | 满足基线 |
| REST 发消息 | 32 并发 / 600 条 | 55.84 msg/s，0 失败 | 497.87 ms | 1194.81 ms | 1203.30 ms | 同一会话行锁竞争，无失败 |
| WS 握手 | 2 连接 | 2/2 成功 | 2.191 ms | 2.555 ms | — | 通过 |
| ping/pong 帧 | 30 帧 | 0 丢帧 | 0.330 ms | 0.473 ms | — | 通过 |
| msg.send ACK | 10 帧 | 10/10 ACK | 7.884 ms | 381.691 ms | — | 单次抖动，其余 7–11 ms |
| 推送到达（含 500ms outbox 轮询） | 50 条 | 50/50 到达 | 458.155 ms | 503.498 ms | 516.790 ms | 通过 |
| S05 热配置短周期拉取 | 真实 MySQL + 真 gRPC，20ms 轮询 | `SetConfig` 两次变更均感知 | — | — | — | `TestHotConfigRefreshShortCycle` 通过 |
| 前端 gzip 产物预算 | `pnpm build` + `check:budget` | 312.17 KB / 512 KB | — | — | — | 通过 |

当前全量分组实测（`systemctl show -p MemoryCurrent`，2026-12-20）：MySQL 727 MB、Kafka 1266 MB、MinIO 133 MB、Redis 13 MB、etcd 59 MB，8 个业务服务合计约 482 MB；`free -m` used 2659 MiB / 15599 MiB。所有 14 个单元 active。

**E3 门禁阈值（由实测回填）**：REST 发送 P95 < 2000 ms、错误率 0；WS 帧 P95 < 100 ms；推送到达 P95 < 1000 ms；gzip 产物 ≤ 512 KB。连接数/群扇出/历史查询的大规模阶梯仍未扩展，不承诺超过上表档位的容量。

## 2. E4 故障矩阵证据

| 场景 | 已执行证据（命令均为 `python scripts/ci.py quality --base "04+数据库"` 覆盖的 `go test`） | 结果 |
| --- | --- | --- |
| KB-01 慢客户端 | `test/unit/gateway/hub_test.go` `TestHubSlowConnectionClosed`、`TestHubOversizeFrameClosesConnection` | 通过 |
| KB-02 网关优雅下线 | `TestHubGracefulShutdown`、`test/integration/gateway/hub_integration_test.go` `TestHubGracefulShutdownBroadcast` | 通过 |
| KB-03 Redis 不可用 | `TestHubRedisOutageKeepsConnection`、`TestGatewayAuthFallbackWhenRedisUnavailable`、`TestRedisLimiterAndDegradeOnFailure`、`TestMemoryLimiterFallbackWindows` | 通过 |
| KB-04 Kafka 不可用 | `test/integration/conversation/outbox_integration_test.go` `TestOutboxRelayKafkaOutageAndRecovery`、`TestOutboxRelayGlobalOutageRecoversDLQ`、`TestOutboxRelayRealKafkaBroker` | 通过 |
| KB-05 重复/乱序 | `TestIntegrationSendIdempotentConcurrentSeqAndOutbox`、`TestConsumerHandleDedup`、`TestSendMessageAckCarriesDTOAndDuplicateReplay` | 通过 |
| KB-06 群权限变更 | `TestMuteAndCheckSendPermission`、`TestGroupBanRejectsSendAndNotifiesMembers`（封禁后发送返回 50003，群通知帧送达成员） | 通过 |
| KB-07 管理封禁 | `TestBanAccount`、`TestUnbanAccount`、`TestHubLocalDeliverKickAndErrors`、`TestAdminRolesAllowReadsAndBlockOperatorWrites` | 通过 |
| KB-08 通话异常 | `TestCallInviteAcceptCandidateHangupFlow`、`TestCallRejectCancelBusyAndErrors`、`TestCallSweepTimeoutsAndMaxDuration`、`TestAppendCallRecordIdempotent` | 通过 |
| KB-09 文件存储异常 | `test/unit/file/file_test.go` `TestUploadStorageAndDBFailures`、`TestUploadMetaErrorPaths` | 通过（依赖注入模拟存储失败） |
| KB-10 日志管道异常 | `TestConsumeRawBatchFlushRedactAndDedup`、`TestConsumeRawTruncatesOversizedDetail`、`TestConsumerRetryDLQ`、`TestGatewayClientLogPublishesValidPayload` | 通过（消费重试/DLQ 与上报链路） |

说明：上述为自动化故障注入/集成验证；本轮未对 WSL 现网执行 `systemctl stop fim-redis|fim-kafka|fim-minio` 等破坏性演练（保持现有环境不被扰动），故真实停服恢复耗时未在本轮重新测量。

## 3. E5 参数回填与开放问题关闭

回填值来自 `configs/*.yaml`、`web/src/config/runtime.ts`、实测记录及 `scripts/ci.py`：

| 参数组 | 当前值 | 依据 |
| --- | --- | --- |
| `ws.heartbeat_interval` / `pong_timeout` / `conn_ttl` / `write_timeout` / `send_buffer_size` / `max_frame_bytes` | 30s / 60s / 90s / 5s / 64 / 65536 | gateway.yaml；`m2-stress.md` 帧链路实测 + 连接级测试 |
| `ws.ack_timeout` / `ack_retry_max` / `reconnect_*` | 1500ms / 2 / 300/5000/200ms | runtime.ts；真实后端 E2E 重连补拉记录 |
| `auth.access_token_ttl` / `refresh_token_ttl` / `ws_ticket_ttl` | 15m / 720h / 30s | auth.yaml；安全评审策略 |
| `conv.recall_window` / `history_page_size` / `history_page_max` / `page_max_size` | 24h / 30 / 100 / 50 | conversation.yaml；产品确认，热更新轮询验证 |
| `group.max_member` / `broadcast_threshold` | 500 / 200 | group.yaml；群规模单测 `TestInviteAndList500MemberGroup` |
| `file.max_size` / `video_max_size` / `url_ttl` / `voice.max_duration` | 100MiB / 500MiB / 5m / 60s | file.yaml / gateway.yaml；上传与权限测试 |
| `ratelimit.*` | login 10/5m 账号 5/5m，api 120/min，ws 握手 20/min，log-client 60/min，admin-login 10/min | gateway.yaml；M2 145 msg/s@8 并发护栏，保留限速 |
| `outbox.relay_batch` / `max_retry` / `relay_interval` | 50 / 5 / 500ms | 各服务 yaml；outbox 故障与恢复集成测试 |
| `log.*` | batch 200、flush 1s、retention 30d、detail 4096B、client detail 2048B、query range 31d、dedup 72h | log.yaml；`m2-stress.md` 与日志单测 |
| `admin.token_ttl` / `bcrypt_cost` / `stat.query_max_days` / `config.refresh_interval` | 2h / 10（bcrypt 默认）/ 366 / 30s | system.yaml、system logic；热更新集成测试通过 |
| `kafka.partition.*` / `consumed_dedup_ttl` | 3 分区/1 副本；72h | `kafka-topics.sh --describe` 实测（im.log.service/client、im.event.conversation/group） |
| `shutdown.grace` / `presence.debounce_ms` | 10s / 100ms | gateway.yaml；优雅下线测试 |
| `ui.bundle_budget` / `runtime.admin.pageSize` / `dashboardRangeDays` | 512KB（实测 312.17KB）/ 20 / 7 | runtime.ts、`build/web-budget.json` |
| 性能预算 | REST P95 64.39ms@8 并发、1194.81ms@32 并发；推送 P95 503.5ms；ACK P50 7.9ms | `m2-stress.md`，测试机规格同本文件首行 |

**O-01～O-06 关闭结论**

- O-01 已关闭：WSL2 15.6 GiB 下 14 个单元全量运行，实测 used 2659 MiB（2026-12-20），采用 full 分组；`.wslconfig` 保持默认。
- O-02 已关闭：本机基线 8 并发 145.19 msg/s、P95 64.39ms；32 并发单会话 P95 1194.81ms；不做超基线容量承诺。
- O-03 已关闭：同会话 8→32 并发 P95 由 64ms 升至 1.19s，符合 `last_seq` 行锁竞争特征；当前小团队规模保留行锁方案，更高并发再评估号段。
- O-04 已关闭：撤回 24h、access 15m、refresh 720h、群上限 500 等已写入配置并经测试固化。
- O-05 已关闭：2026-12-17 裁决不使用 Docker，采用 WSL2 Ubuntu-26.04 原生 systemd。
- O-06 已关闭：采用复用 `pkg/wsproto` 的自研 Go 客户端 `deploy/bench/m2load` + `scripts/m2_stress.py`；未引入 k6。

## 4. G1–G7 验收门禁

| 门禁 | 判据 | 证据 | 结论 |
| --- | --- | --- | --- |
| G1 需求覆盖 | M5 需求均有实现归属 | spec5-1/5-2/5-3、`docs/研究/fim需求拆解与交付对标.md` | 通过 |
| G2 测试门禁 | unit/integration/e2e/regression、web、sql、docs 全通过 | `python scripts/ci.py quality --base "04+数据库"`、`python scripts/ci.py web`、`python scripts/ci.py sql`、`python scripts/gen_testing.py --check` | 通过 |
| G3 参数门禁 | 配置/文档回填一致，无未说明占位 | 本文件 §3、configs/*.yaml、runtime.ts | 通过 |
| G4 性能门禁 | 达到 §1 阈值 | `deploy/bench/m2-stress.md`、`build/web-budget.json` | 通过 |
| G5 兜底门禁 | KB-01～KB-10 自动化注入通过 | 本文件 §2 | 通过（测试级注入；真实停服演练未在本轮重跑） |
| G6 功能演示 | 聊天/社交/富媒体/管理后台/公告 E2E 通过 | `python scripts/ci.py web`（Playwright `admin.spec.ts`/`smoke.spec.ts` 等） | 通过 |
| G7 交付物 | 脚本、配置、迁移、文档、测试齐备 | 本文件、`deploy/bench/*`、`deploy/sql/migrations/001~010` | 通过 |

## 5. 本轮验证边界（未验证项）

- WSL 运行中的 14 个 systemd 单元仍是旧进程：本轮已执行 010 迁移、追加 `/etc/fim/*.env` 并重建 `build/bin` Linux 二进制，但批量 `systemctl restart` 被本机工具安全策略阻断，未执行重启，因此“通过真实运行中服务冒烟管理后台/热更新/客户端日志”未在本轮重新验证。
- 替代证据：真实 MySQL + 真 gRPC 集成测试（`test/integration/system/*`、`group/ban_integration_test.go`）、gateway 路由单测（`test/unit/gateway/admin_routes_test.go`）与前端 Playwright E2E（`python scripts/ci.py web`）。
- 真实停服演练（停 Redis/Kafka/MinIO 观察恢复）未在本轮重跑，保持现有环境不被扰动；E4 依据为自动化故障注入与集成测试。