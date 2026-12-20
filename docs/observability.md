# 可观测性（审查2 · 阶段 C）

## 指标（Metrics / Prometheus 文本格式）

实现：`pkg/observability`，无外部依赖，进程内轻量注册表，标签基数有界。

| 指标名 | 类型 | 标签 | 说明 |
| --- | --- | --- | --- |
| `fim_http_requests_total` | counter | `route`（路由模板）、`method`、`status` | 网关 HTTP 请求数 |
| `fim_http_request_duration_seconds` | histogram | `route`、`method` | 网关 HTTP 耗时（秒） |
| `fim_rpc_requests_total` | counter | `service`、`method`（gRPC FullMethod）、`code`（gRPC 状态码） | RPC 服务端请求数（unary 拦截器） |
| `fim_rpc_request_duration_seconds` | histogram | `service`、`method` | RPC 服务端耗时（秒） |
| `fim_rpc_client_calls_total` | counter | `method`、`code`（OK/ERROR） | RPC 客户端调用数（`pkg/rpcx.Call`） |
| `fim_rpc_client_call_duration_seconds` | histogram | `method` | RPC 客户端耗时（秒） |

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

- `deploy/observability/alerts.yml`：网关 5xx 比例、P99 延迟、RPC 非 OK 比例、
  RPC P99、抓取目标存活等初始规则。**阈值为初始建议值，需压测/线上观测后回填**。
- `deploy/observability/grafana-dashboard.json`：初始总览看板（gateway 请求量/分位延迟、
  RPC 服务端请求量/延迟、客户端调用量、抓取存活）。

## 链路追踪（Tracing / W3C Trace Context）

- `pkg/middleware`：`trace.go` 实现 W3C `traceparent` 解析/生成（32 hex trace-id、
  16 hex parent-id），`RequestID` 中间件优先沿用合法 `traceparent` 的 trace-id，
  否则回退 `X-Request-Id` 或生成 UUID，并回写 `X-Request-Id` 与 `traceparent`
  响应头；上下文保存 `TraceContext`（`TraceID/SpanID/Flags`）。
- 访问日志（`AccessLog`）输出 `requestId` 与 `traceId`；统一响应体的 `traceId`
  保持为请求 ID（`middleware.TraceID`），不改变既有对外契约。
- 网关出站 RPC：`pkg/rpcx.Call` 通过 `observability.InjectOutgoing` 在 gRPC
  metadata 附加 `traceparent`（每跳生成新 SpanID）和 `x-trace-id`。
- RPC 服务端：`observability.UnaryServerInterceptor` 从入站 metadata 提取
  `traceparent`/`x-trace-id` 写入 ctx（缺失时生成），并记录服务端指标。
  已接入 `pkg/rpcboot.NewServer`、`pkg/rpcboot.Run` 及 `app/user/rpc/main.go`。
- 当前为轻量自实现，不引入 OpenTelemetry SDK，也不做采样上报；如需接入
  Jaeger/OTel Collector，可在 `pkg/observability` 内替换导出端，业务与中间件
  调用点无需改动。

## 异常安全

`StartMetricsServer` / `StartFromEnv` 监听失败只记录告警，不阻塞主服务启动；
关闭函数通过 `http.Server.Shutdown`（3s 超时）优雅退出。