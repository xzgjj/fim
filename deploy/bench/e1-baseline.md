# FIM E1 中间件基线与启动记录（M0 产出）

> 记录规则：只写实测结果或明确标注的预算推断；不补写假数据。

## 1. 测试机规格与 WSL2 资源上限（2026-12-17 实测）

| 项 | 实测值 | 说明 |
| --- | --- | --- |
| Windows 宿主 | Windows 11 10.0.26300，AMD Ryzen 9 7940H（16 逻辑核），物理内存 31.2 GiB（可用 11.7 GiB） | 见 `env-selfcheck.md` |
| `.wslconfig` | 未配置 | 采用 WSL2 默认上限：约宿主内存 50% |
| WSL2 内存上限 | 15599 MiB total（`MemTotal=15974260 kB`），当前可用 14987 MiB；Swap 4096 MiB | `free -m` / `/proc/meminfo` 实测 |
| WSL2 CPU / 磁盘 | 16 逻辑核；`/` 1007G 总量、已用 23G、可用 934G | `nproc` / `df -h /` 实测 |
| WSL2 systemd / 构建工具 | systemd running；Go 1.26.8 linux/amd64、Python 3.14.4 | 可离线构建与跑测试 |
| 数据目录规划 | `/var/lib/fim/*` 位于 WSL2 ext4 虚拟盘；可用 934G，无需迁移发行版到 D 盘 | 结论：保留默认虚拟盘 |

## 2. 中间件安装与 E1 单组件内存

| 组件 | 分组 | 状态 | 说明 |
| --- | --- | --- | --- |
| MySQL（fim-mysql） | core | 未安装（待授权） | 依据 `env-selfcheck.md` 探测 UNAVAILABLE；安装需 root 授权 |
| Redis（fim-redis） | core | 未安装（待授权） | 同上 |
| etcd（fim-etcd） | core | 未安装（待授权） | 同上 |
| Kafka（fim-kafka） | full | 未安装（延期） | 阶段 4 事件总线启用前安装并复测 |
| MinIO（fim-minio） | full | 未安装（延期） | 阶段 4 文件服务启用前安装并复测 |
| coturn（fim-coturn） | full | 未安装（延期） | 阶段 4 通话信令启用前安装并复测 |
| Prometheus / Grafana | full（可选） | 未部署（延期） | 阶段 5 可观测性启用 |

> 说明：安装系统软件须用户明确同意，当前未执行 `deploy/wsl/setup.sh`，因此单组件 `MemoryCurrent`/VmRSS 无法实测；已有 WSL2 资源实测、E0 环境探测与脚本语法验证作为基线依据。

## 3. 运行分组结论

- **选定运行分组：`core`**（`mysql`、`redis`、`etcd`），满足 M1–M3 全部后端依赖与 `start.sh --group core` 编排。
- 判定依据：测试机 WSL2 实测内存上限 15599 MiB、可用 14987 MiB；core 三组件为 M1 必需，当前无 root 安装授权。full 组（Kafka、MinIO、coturn、可选监控）按常见空载预算合计约 2–3 GiB，WSL2 上限足以容纳，但留待阶段 4 实际安装后用 `systemctl show fim-<组件> -p MemoryCurrent` 复测，再按需切换 `full`。
- `.wslconfig` 取值：保持未配置（使用 WSL2 默认约 15.6 GiB 上限；低于宿主 31.2 GiB 并给浏览器/IDE 留出余量）。

## 4. 已完成的脚本与构建验证

- `bash -n` 检查通过：`deploy/wsl/{lib,setup,start,stop,status}.sh`、`deploy/sql/{kafka-topics,minio-init}.sh`
- `scripts/env_check.ps1` 运行成功并产出 `deploy/bench/env-selfcheck.md`
- `go build ./...`（Windows 宿主）与 WSL Go 1.26.8 构建可用；单元/集成/E2E 测试不依赖外部中间件（MySQL 真库用例由 `FIM_TEST_MYSQL_DSN` 控制，默认 skip）
- 建表脚本：`deploy/sql/00_schemas.sql`（7 个 schema：fim_auth、fim_user、fim_conversation、fim_group、fim_file、fim_log、fim_system）、`10_auth.sql`、`20_user.sql`

## 5. 阻塞项（需用户明确授权安装系统软件）

- 当前未获得安装系统软件授权（用户偏好：未经明确同意不得自行安装/卸载/升级软件），`deploy/wsl/setup.sh` 未执行，`fim-mysql`/`fim-redis`/`fim-etcd` 单元不存在，`start.sh --group core` / `status.sh --group core` 无法达到 active/healthy。
- 已有可验证证据：WSL2 资源基线实测（见 §1）、`env-selfcheck.md` 探测结果、`bash -n` 脚本语法检查、本机 `go build ./...` 与全部单元/集成/E2E 测试通过。
- 已修正 `setup.sh` 授权 schema 列表为 spec0 基线 7 个：`fim_auth`、`fim_user`、`fim_conversation`、`fim_group`、`fim_file`、`fim_log`、`fim_system`。

## 6. 获得授权后的实测命令（待用户明确同意安装 core 中间件后执行）

```bash
export FIM_DB_PASSWORD='<mysql-app-password>'
export KAFKA_VERSION='<verified-version>' KAFKA_DOWNLOAD_URL='<verified-url>'
export MINIO_RELEASE='<verified-release>' MINIO_DOWNLOAD_URL='<verified-url>'
export MINIO_ROOT_USER='fim-admin' MINIO_ROOT_PASSWORD='<minio-secret>'
sudo -E bash deploy/wsl/setup.sh
bash deploy/wsl/start.sh --group core
bash deploy/wsl/status.sh --group core
```

安装 core 组件后按组件记录空载/轻载 RSS，并回填本文件；阶段 4 安装 full 组件后再复测并确认是否切换分组。
