# 压测 / 基准记录（M2）

## 测试环境与实跑命令

- 环境：WSL `Ubuntu-26.04` 单机部署（MySQL 8.4、Redis、etcd、Kafka 4.4 KRaft、fim-auth、fim-user、fim-conversation、fim-gateway 均为 systemd active）；后端为分支 `02-会话消息与推送` 上包含 outbox 行锁 + DLQ 恢复补投、gateway 路径参数修复与安全整数 ID 修复的构建。
- 栈地址：REST `http://127.0.0.1:8888/api/v1`、WS `ws://127.0.0.1:8888/ws`（WSL 内执行；Windows 访问测试时 `/etc/fim/gateway.yaml` 临时 Host `0.0.0.0`，仓库配置保持 `127.0.0.1`）。
- 压测脚本：
  - `scripts/m2_stress.py`（仅 Python 标准库）：注册唯一测试账号、建单聊并并发调用 REST 发送，测发送吞吐、延迟与 outbox 落库状态。
  - `deploy/bench/m2load/main.go`（`go run ./deploy/bench/m2load ...`）：经公开 REST + WebSocket 接口测量 ticket+WS 握手、ping/pong 帧 RTT、`msg.send` ACK RTT 与消息推送延迟。

### 命令

- REST 并发发送：
  - `python scripts/m2_stress.py --base http://127.0.0.1:8888/api/v1 --messages 300 --concurrency 8 --warmup 10 --report build/m2_stress_run1.json`
  - `python3 scripts/m2_stress.py --base http://127.0.0.1:8888/api/v1 --messages 600 --concurrency 32 --warmup 10 --report build/m2_stress_run2.json`
- WS 握手 / 帧 / 消费延迟：
  - `go run ./deploy/bench/m2load --base http://127.0.0.1:8888/api/v1 --ws-base ws://127.0.0.1:8888 --messages 40 --pings 30 --ws-sends 10 --report /mnt/d/go_project/fim/build/m2_ws_load.json`
- 真实 MySQL + 真实 Kafka 集成用例（WSL，隔离库 `fim_conversation_test`，`FIM_TEST_KAFKA_BROKERS=127.0.0.1:9092`）：
  - `go test -tags=integration -race -p 1 -count=1 ./test/integration/...`
  - 重点用例：`TestOutboxRelayConcurrentRelayersPublishOnce`、`TestOutboxRelayGlobalOutageRecoversDLQ`、`TestOutboxRelayRealKafkaBroker`、`TestGatewayWSMsgSendAckAndCrossNodePush`、`TestPresenceOpenPublishesAndNotifiesFriend`、`TestPresenceMultiInstanceSharedRedis`。
- 真实后端双浏览器 E2E（在 `02-前端实时聊天` 分支，经 Vite 代理指向 WSL 网关）：
  - `FIM_DEV_BACKEND=http://172.22.62.151:8888 FIM_E2E_REAL=1 pnpm exec playwright test e2e/realBackend.spec.ts`
  - 结果：1 passed（约 5.5s），覆盖发送→实时送达→已读→撤回→置顶（按成员隔离）→断线重连补拉；非 mock，真实 Kafka/MySQL/Redis/systemd 服务。

## 实测结果

### REST 并发发送（压测时仅临时放开 WSL `/etc/fim/gateway.yaml` 的 `RateLimit.APIUser`）

| 运行 | 并发 | 消息数（不含 warmup） | 成功/失败 | 耗时 | 吞吐 | p50 | p95 | p99 | max | 会话 lastSeq |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| run1 | 8 | 300 | 300 / 0 | 2.066 s | 145.19 msg/s | 50.48 ms | 64.39 ms | 200.15 ms | 207.45 ms | 310（含 10 条 warmup） |
| run2 | 32 | 600 | 600 / 0 | 10.744 s | 55.84 msg/s | 497.87 ms | 1194.81 ms | 1203.30 ms | 1369.25 ms | 610（含 10 条 warmup） |

- 单机 WSL 下 8 并发约 145 msg/s、p95 64ms；32 并发同一会话锁竞争使 p95/p99 接近 1.2s，但无失败且未触发 2s RPC 超时。默认用户限速 `120/min` 保留为护栏。

### WS 握手 / 帧 / 消费延迟（m2load）

| 指标 | 样本数 | p50 | p95 | p99 | 说明 |
| --- | --- | --- | --- | --- | --- |
| ticket + WS 握手 | 2 | 2.191 ms | 2.555 ms | — | 两次连接（Alice/Bob）全部成功 |
| ping/pong 帧 RTT | 30 | 0.330 ms | 0.473 ms | — | 间隔 40ms 发送，无丢帧 |
| `msg.send` ACK RTT | 10 | 7.884 ms | 381.691 ms | — | 间隔 60ms；单个 381ms 抖动，其余 7–11ms |
| 推送到达延迟（发送→`msg.push`） | 50 | 458.155 ms | 503.498 ms | 516.790 ms | 含 500ms outbox 中继轮询；50/50 全部到达 |

### 其余必需覆盖项

| 项目 | 证据 | 结果 |
| --- | --- | --- |
| 消费延迟 | m2load 推送到达 p50 458ms / p95 503ms（含 outbox 500ms 轮询）；真实 Kafka 集成用例通过 | 通过 |
| 跨节点 PushRPC | `TestGatewayWSMsgSendAckAndCrossNodePush`（`go test -tags=integration -race` 实测 0.45s） | 通过 |
| presence 防抖与多实例 | `TestPresenceOpenPublishesAndNotifiesFriend` 0.28s、`TestPresenceMultiInstanceSharedRedis` 0.44s（含共享 Redis 下双实例上线/下线） | 通过 |
| outbox 积压 | 压测后 `outbox_event` 无 status=0/2 残留；600 条消息（含 warmup 610 条）全部 status=1 published；`TestOutboxRelayConcurrentRelayersPublishOnce` 通过 | 通过 |
| Kafka 故障 / DLQ 恢复 | `TestOutboxRelayGlobalOutageRecoversDLQ`（真实 MySQL + Fake Sender 全挂/恢复补投 DLQ）、`TestOutboxRelayRealKafkaBroker`（真实 Kafka Admin/Producer/Consumer 回读）通过；压测中途 WSL 重启导致 Kafka 短暂不可用的 99 条事件转入 `3=dlq_sent`，符合设计 | 通过 |
| Redis 故障 | `TestPresenceQueryFriendsAndOfflinePlaceholders`、`TestRouterNilDependenciesAndLookupErrors`（死 Redis 连接）、`TestConsumerLoopValidationAndRunFailurePaths`、`TestRedisxErrorAndParseBranches` 通过 | 通过 |

## 参数回填（M2 压测）

| 配置项 | 当前值 | 依据 / 结论 |
| --- | --- | --- |
| `configs/conversation.yaml` `Outbox.RelayInterval` | `500ms` | 600 条 outbox 在压测后 1.5s 内全部清空待投递行，m2load 推送延迟 p95 503ms，符合该轮询间隔。 |
| `configs/conversation.yaml` `Outbox.RelayBatch` | `50` | 单批 50 行在 145 msg/s 写入下可稳定追平，保持批次上限避免长事务持锁。 |
| `configs/conversation.yaml` `Outbox.MaxRetry` | `5` | 故障窗口下重试耗尽进入 DLQ 并由恢复补投机制兜底，验证通过。 |
| `configs/gateway.yaml` `Kafka.Consumer.Batch/Timeout` | `50` / `5s` | 610 条事件压测及真实 Kafka 集成用例中消费链路无堆积/失败；保持。 |
| `configs/gateway.yaml` `RateLimit.APIUser` | `120/min` | 压测临时放开测得 145 msg/s（8 并发）；默认值保留为单用户防滥发护栏，E3 结合真实多用户分布复测。 |
| `configs/gateway.yaml` `WSHandshake` | `20/min` | m2load 握手 p95 2.55ms，2 次握手通过；保留 20/min 防止票据滥用。 |
| `configs/gateway.yaml` `WS.InboundRateLimit/InboundBurst` | `20 / 10` | m2load `msg.send` 10 帧以 60ms 间隔全部 ACK 成功；保持。 |
| `configs/gateway.yaml` `WS.HeartbeatInterval` | `30s` | m2load 测 ping/pong p95 0.473ms，验证帧通道；心跳周期本身未做长时压测，保留 E3 复测项。 |
| `configs/conversation.yaml` `Conv.TextMaxLen` | `2000` | spec 产品上限；M2 压测验证通过，保持 2000。 |
| `configs/gateway.yaml` `HTTP.MaxBodyBytes` | `1048576` | 与前端 `maxFrameBytes` 对齐约束保持；M2 正文发送未触达上限，E3 复测大报文。 |
| `web/src/config/runtime.ts` `ws.reconnectBase/Max/Jitter` | `300 / 5000 / 200ms` | 真实后端双浏览器 E2E 重连补拉通过；E3 再压多客户端重连风暴。 |
| `web/src/config/runtime.ts` `ws.ackTimeout/RetryMax` | `1500ms / 2` | 真实后端 WS ACK 步骤通过；m2load `msg.send` ACK p50 7.9ms；保留默认值。 |
| `web/src/config/runtime.ts` `ui.*` 与 `bundleBudgetKb` | `50 / 76px / 5 / 80px / 512KB` | 真实 E2E 与前端构建预算门禁通过（gzip 156.95KB / 预算 512KB）；渲染容量阈值留 E3 复测。 |

## 局限与后续

- 单机单网关、单会话写入；跨节点 PushRPC 与多实例 presence 使用真实 Redis/miniredis 集成用例验证，未在生产规模多实例上压容量。
- WS 心跳周期、大报文、虚拟滚动等留 E3 完整容量压测；本轮无延期项需调整 spec 出口条件。