# 压测 / 基准记录（M2）

## 测试环境与命令

- 环境：WSL `Ubuntu-26.04` 单机部署（MySQL 8.4、Redis、etcd、Kafka 4.4 KRaft、fim-auth、fim-user、fim-conversation、fim-gateway 均为 systemd active）；Windows 宿主经 WSL 网桥访问或直接在 WSL 内 `127.0.0.1:8888` 发送。
- 栈版本：后端为分支 `02-会话消息与推送` 的当前构建（含 outbox 行锁 + DLQ 恢复补投、gateway go-zero 路径参数修复）。
- 压测脚本：`scripts/m2_stress.py`（仅 Python 标准库），每次运行注册两个唯一测试账号，创建单聊后以并发线程向同一会话双向发送消息，记录成功数、吞吐与延迟分位，并回查会话 `lastSeq`。
- 命令：
  - 运行 1：`python scripts/m2_stress.py --base http://127.0.0.1:8888/api/v1 --messages 300 --concurrency 8 --warmup 10 --report build/m2_stress_run1.json`
  - 运行 2：`python3 scripts/m2_stress.py --base http://127.0.0.1:8888/api/v1 --messages 600 --concurrency 32 --warmup 10 --report build/m2_stress_run2.json`
- 说明：为测出后端容量而非用户限速护栏，压测时仅临时将 WSL `/etc/fim/gateway.yaml` 的 `RateLimit.APIUser.Limit` 调高；仓库默认仍保持 `120/min`。两次运行前均已通过真实 REST 链路验证账号、登录、建单聊与发送成功。

## 实测结果

| 运行 | 并发 | 消息数（不含 warmup） | 成功/失败 | 耗时 | 吞吐 | p50 | p95 | p99 | max | 会话 lastSeq |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| run1 | 8 | 300 | 300 / 0 | 2.066 s | 145.19 msg/s | 50.48 ms | 64.39 ms | 200.15 ms | 207.45 ms | 310（含 10 条 warmup） |
| run2 | 32 | 600 | 600 / 0 | 10.744 s | 55.84 msg/s | 497.87 ms | 1194.81 ms | 1203.30 ms | 1369.25 ms | 610（含 10 条 warmup） |

- 结论：在单机 WSL、RPC 超时 2s、单会话串行 `seq` 的约束下，8 并发时可稳定达到约 145 msg/s，p95 64ms；32 并发时同一会话锁竞争使 p95/p99 接近 1.2s，但仍无失败且未触发 2s RPC 超时。生产部署应保持客户端重试与多会话分散写入，不建议将单会话高并发当作容量目标；默认用户限速 `120/min` 继续作为网关护栏。
- Outbox 持久化验证：压测后 `SELECT status, COUNT(*) FROM outbox_event GROUP BY status` 显示无 `0=pending` / `2=failed` 残留；最终 600 条消息（含 warmup 共 610 条）对应 outbox 状态均为 `1=published`。此前在压测中途 WSL 重启导致 Kafka 短暂不可用时产生 99 条 `3=dlq_sent`，全部发生在 23:33:36–23:35:34 的故障窗口，符合达到重试上限后转入 DLQ 的设计，证明真实 Kafka 中断下故障隔离生效。
- 局限：单机单实例、未覆盖多网关 fan-out、WS 帧推送容量与大报文边界；这些属于 E3 完整容量压测范围。

## 参数回填（首轮 M2 压测）

| 配置项 | 当前值 | 依据 / 结论 |
| --- | --- | --- |
| `configs/conversation.yaml` `Outbox.RelayInterval` | `500ms` | 600 条 outbox 在压测后 1.5s 内全部清零待投递行，500ms 轮询满足当前吞吐。 |
| `configs/conversation.yaml` `Outbox.RelayBatch` | `50` | 单批 50 行在 145 msg/s 写入下可稳定追平，无需调大；保持批次上限避免长事务持锁。 |
| `configs/conversation.yaml` `Outbox.MaxRetry` | `5` | 故障窗口下重试耗尽进入 DLQ 并由恢复补投机制兜底，验证通过。 |
| `configs/gateway.yaml` `Kafka.Consumer.Batch` / `Timeout` | `50` / `5s` | 消费链路在 610 条事件压测中保持健康，未出现堆积或消费失败。 |
| `configs/gateway.yaml` `RateLimit.APIUser` | `120/min` | 压测临时放开测得 145 msg/s（8 并发）；默认值作为单用户防滥发护栏保留，E3 结合真实多用户分布再复测。 |
| `configs/conversation.yaml` `Conv.TextMaxLen` | `2000` | 压测文本长度远小于上限；上限保持 spec 产品约束，不作为吞吐调参项。 |
| `configs/gateway.yaml` `HTTP.MaxBodyBytes` | `1048576` | 与前端 `maxFrameBytes` 对齐约束保持；M2 发送内容未触达上限，E3 复测大报文。 |
| `configs/gateway.yaml` `WS.HeartbeatInterval` | `30s` | 本轮压测走 REST 发送链路，未覆盖 WS 心跳容量；保留 E3 实测项。 |