# 可观测性（审查2 · 阶段 C）

## 指标（Metrics / Prometheus 文本格式）

实现：`pkg/observability`，无外部依赖，进程内轻量注册表，标签基数有界（不把 userId/msgId/connId 作为标签）。

| 指标名 | 类型 | 标签 | 说明 |
| --- | --- | --- | --- |
| `fim_http_requests_total` | counter | `route`、`method`、`status` | 网关 HTTP 请求数 |
| `fim_http_request_duration_seconds` | histogram | `route`、`method` | 网关 HTTP 耗时（秒） |
| `fim_rpc_requests_total` | counter | `service`、`method`、`code` | RPC 服务端请求数（unary 拦截器） |
| `fim_rpc_request_duration_seconds` | histogram | `service`、`method` | RPC 服务端耗时（秒） |
| `fim_rpc_client_calls_total` | counter | `method`、`code`（OK/ERROR） | RPC 客户端调用数（`pkg/rpcx.Call`） |
| `fim_rpc_client_call_duration_seconds` | histogram | `method` | RPC 客户端耗时（秒） |
| `fim_ws_connections` | gauge | 无 | 当前网关本地 WS 连接数 |
| `fim_ws_handshake_total` | counter | `result`（ok/rate_limited/invalid/ticket_error/upgrade_failed/draining/rejected） | WS 握手结果数 |
| `fim_ratelimit_triggered_total` | counter | `scope` | 网关限流触发数（预鉴权/鉴权后限流） |
| `fim_outbox_pending` / `fim_outbox_failed` / `fim_outbox_dlq` | gauge | 无 | Outbox 待投递、待写 DLQ、已写 DLQ 事件数（`outbox.RunMonitor` 轮询更新） |
| `fim_outbox_oldest_age_seconds` | gauge | 无 | 最老待投递 Outbox 事件年龄（秒） |
| `fim_kafka_consume_failures_total` | counter | `topic` | 推送消费事件尝试失败次数 |
| `fim_dlq_events_total` | counter | `topic`（源 topic） | 转发到 DLQ 的事件数 |

依赖与资源：Redis/MySQL 可用性由 Prometheus 抓取 `redis_exporter` / `mysqld_exporter` 的 `up` 指标覆盖；进程 goroutine/内存可复用 Prometheus 进程自身或后续接入运行时采集，当前不伪造未实现指标。

暴露方式：

- 网关：`configs/gateway.yaml` 的 `MetricsListenOn`（默认 `127.0.0.1:9100`），
  仅在独立 loopback 端口提供 `/metrics`，主公开端口不暴露；置空可关闭。
- RPC 服务（auth / conversation / group / file / log / system / user）：
  环境变量 `FIM_METRICS_LISTEN`（systemd 单元已配置 `127.0.0.1:9101..9107`），
  只允许 loopback 地址（`localhost`、`127.0.0.0/8`、`::1`）或 `:port` 形式，
  非 loopback 会被拒绝并在日志中告警；不设置该变量则不开启监听。
- 集成到现有部署时，在 Prometheus scrape_config 中为上述 loopback 端口
  配置抓取任务（job 名建议 `fim-gateway-metrics`、`fim-<service>-metrics`，与
  `deploy/observability/alerts.yml` 中的 `up` 规则对齐）；若 Prometheus 不在
  同一主机，请通过反向代理 / SSH 隧道等方式转发，不改为公网监听。

## 告警规则与看板

- `deploy/observability/alerts.yml` 共 3 组规则：
  - `fim-gateway`：5xx 比例、P99 延迟、抓取存活、限流触发、WS 握手失败比例；
  - `fim-rpc`：RPC 非 OK 比例、RPC P99、抓取存活；
  - `fim-reliability`：Outbox 待投递数、最老事件年龄 >30s、Outbox failed/DLQ、
    推送 DLQ 增量、Kafka 消费失败速率、Redis/MySQL 抓取目标不可用。
  **阈值为初始建议值，需压测/线上观测后回填**；Redis/MySQL 规则依赖部署时配置
  `redis_exporter` / `mysqld_exporter` 的抓取 job（未安装/未启动任何新软件）。
- 三张看板（Grafana JSON，导入即可用）：
  - `deploy/observability/grafana-dashboard.json`：总览（HTTP/RPC 流量与分位延迟）；
  - `deploy/observability/grafana-dashboard-pipeline.json`：消息管道（Outbox 积压/年龄/DLQ、Kafka 失败与 DLQ、RPC 延迟）；
  - `deploy/observability/grafana-dashboard-deps.json`：依赖与连接健康（WS 连接/握手、抓取存活、RPC 非 OK、限流）。

## 链路追踪（Tracing / W3C Trace Context）

- `pkg/middleware/trace.go` 实现 W3C `traceparent` 解析/生成/格式化（32 hex trace-id、16 hex parent-id），`RequestID` 中间件优先沿用合法 traceparent 的 trace-id，否则回退 `X-Request-Id` 或生成 UUID，并回写 `X-Request-Id` 与 `traceparent`；上下文保存 `TraceContext`。
- 采样：头部采样比例由环境变量 `FIM_TRACE_SAMPLE_RATIO` 控制（默认 `0.01`，即 1%；`0` 关闭，`1` 全采样）；同一 trace-id 的采样位在各跳确定性一致，经 `traceparent` 传播；日志不采样，错误日志始终以 `traceId` 落库。
- 透传链路：HTTP（`traceparent`）→ `pkg/rpcx.Call` 出站 gRPC metadata（`traceparent`+`x-trace-id`，每跳新 SpanID）→ RPC 服务端 `UnaryServerInterceptor` 提取入 ctx → Outbox 事件 JSON `traceId`（`pkg/outbox.Event.TraceID`）→ Kafka 推送信封 `Envelope.TraceID` → 网关推送消费。Kafka 消息头不透传二进制 traceparent，以信封 `traceId` 关联。
- 按 traceId 一键串联入口：管理端 `GET /api/v1/admin/logs?traceId=<id>`（可叠加 `service`/`level`/`from`/`to`/`page`/`limit`），网关转发 `fim.log.Log/QueryLogs` 的 `traceId` 过滤；响应条目中的 `traceId` 与访问日志 `traceId`、响应信封 `traceId`（保持为请求 ID）一致。
- 导出端说明：当前采样仅改变 W3C sampled 标志与日志关联，**未引入 OpenTelemetry SDK、未启动 OTLP/Jaeger 导出进程**；若后续安装 Collector/Jaeger（需用户同意），在 `pkg/observability` 内替换导出端即可，业务与中间件调用点不变。

## 异常安全与异常类型

可观测性组件的异常处理均为“降级不阻塞主流程”，可能发生的错误与条件：

| 组件 | 异常/错误 | 发生条件 | 处理 |
| --- | --- | --- | --- |
| `StartMetricsServer` | `ListenAndServe` 返回非 `ErrServerClosed`（端口占用、权限不足、地址非法） | 启动或运行期监听失败 | 记录 warn 日志，主服务继续运行 |
| `StartFromEnv` | 地址解析失败或非 loopback | `FIM_METRICS_LISTEN` 非法/指向公网 | 记录 warn 并禁用监听 |
| `Shutdown` | `srv.Shutdown` 超时（>3s）返回 error | 优雅退出时有慢连接 | 忽略返回错误，进程退出兜底 |
| `HTTPHandler` | 下游 handler panic | 路由处理 panic | 由外层 `middleware.Recovery` 转统一 80001 错误信封，本中间件不吞 panic |
| `UnaryServerInterceptor` | handler 返回任意 gRPC 错误 | 业务/RPC 错误 | 仅记录 `status.Code` 标签指标后原样返回，不改变错误语义 |
| `ExtractIncoming` / `InjectOutgoing` | 入站 metadata 缺失/非法 | 无 metadata 或 traceparent 非法 | 生成新 trace 上下文（不报错）；出站无 trace 时原样返回 |
| `outbox.RunMonitor` | `QueryStats` 返回 DB 错误 | MySQL 不可用/权限/超时 | 记录 warn 并跳过本轮指标更新与告警评估 |
| `push.ConsumerLoop.attempt` | 事件解析/去重/翻译/投递失败 | 毒消息、Redis 故障、下游网关失败 | 记 `fim_kafka_consume_failures_total` 并按重试策略退避，重试耗尽后写 DLQ 并记 `fim_dlq_events_total` |
| 日志写入 | `ConsumeRaw` 缓冲满/超字节上限、DB 写失败 | 下游故障 | 丢弃并计数（`Dropped()`），Flush 失败退避后重试 |

## 日志字段

访问日志（`middleware.AccessLog`）与网关错误日志统一 JSON 结构化字段：时间、级别、服务、`requestId`、`traceId`、`event`/错误码、耗时、`outcome`；禁止打印令牌与密码。日志服务 `QueryLogs` 支持 `traceId` 过滤实现一键串联。