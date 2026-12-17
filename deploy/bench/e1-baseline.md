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

## 2. 中间件安装与 E1 单组件内存（2026-12-17 实测）

用户明确授权安装后执行 `deploy/wsl/setup.sh --group core`（MySQL 8.4.13、Redis 8.0.5、etcd 3.5.16），随后按分组启动并记录实测：

| 组件 | 分组 | 状态 | `MemoryCurrent` | `VmRSS` | 说明 |
| --- | --- | --- | --- | --- | --- |
| MySQL（fim-mysql） | core | active / healthy | 552 MiB（564191232 B 首次实测） | 516 MiB | apt 安装 `mysql-server 8.4.13`；已建 7 schema 与 `fim` 账号授权 |
| Redis（fim-redis） | core | active / healthy | 11 MiB | 14 MiB | apt 安装 `redis-server 8.0.5`；监听 127.0.0.1:6379 |
| etcd（fim-etcd） | core | active / healthy | 51 MiB | 48 MiB | apt 安装 `etcd-server 3.5.16`；监听 127.0.0.1:2379 |
| fim-user | core | active | 44 MiB | 39 MiB | 监听 127.0.0.1:9091 |
| fim-auth | core | active | 45 MiB | 40 MiB | 监听 127.0.0.1:9090 |
| fim-gateway | core | active / `/healthz` 200 | 42 MiB | 37 MiB | 监听 127.0.0.1:8888 |
| Kafka（fim-kafka） | full | 未安装（延期） | — | — | 阶段 4 事件总线启用前安装并复测 |
| MinIO（fim-minio） | full | 未安装（延期） | — | — | 阶段 4 文件服务启用前安装并复测 |
| coturn（fim-coturn） | full | 未安装（延期） | — | — | 阶段 4 通话信令启用前安装并复测 |
| Prometheus / Grafana | full（可选） | 未部署（延期） | — | — | 阶段 5 可观测性启用 |

> 说明：以上为 `start.sh --group core --no-build` 启动后空载/轻载实测（`systemctl show -p MemoryCurrent` 与 `/proc/<MainPID>/status` 的 `VmRSS`），总占用约 745 MiB；MySQL 为主要内存消耗。实测确认 WSL2 15.6 GiB 上限下 core 分组余量充足。

## 3. 运行分组结论

- **选定运行分组：`core`**（`mysql`、`redis`、`etcd`），已实测满足 M1–M3 后端依赖，`start.sh --group core` 后 6 个单元（含 fim-user/fim-auth/fim-gateway）全部 active，端口 3306/6379/2379/9090/9091/8888 均监听，`/healthz` 返回 200。
- full 组（Kafka、MinIO、coturn、可选监控）按常见空载预算合计约 2–3 GiB，WSL2 上限足以容纳，但留待阶段 4 实际安装后用 `systemctl show fim-<组件> -p MemoryCurrent` 复测（`setup.sh --group full` 需提供已核对的 Kafka/MinIO 版本与下载地址）。
- `.wslconfig` 取值：保持未配置（使用 WSL2 默认约 15.6 GiB 上限；低于宿主 31.2 GiB 并给浏览器/IDE 留出余量）。

## 4. 已完成的脚本与构建验证

- `bash -n` 检查通过：`deploy/wsl/{lib,setup,start,stop,status}.sh`、`deploy/sql/{kafka-topics,minio-init}.sh`
- `scripts/env_check.ps1` 运行成功并产出 `deploy/bench/env-selfcheck.md`（安装前探测记录）
- `go build ./...` 与 Linux 交叉编译通过；`python scripts/ci.py` 全量门禁通过
- 真实环境验证：WSL2 内 `FIM_TEST_MYSQL_DSN=... go test -tags=integration ./test/integration/auth` 通过（3 个 GORM store 用例）；通过 gateway REST 实测注册→登录→`/api/v1/users/me` 全链路 `code=0`
- 建表脚本：`deploy/sql/00_schemas.sql`（7 个 schema：fim_auth、fim_user、fim_conversation、fim_group、fim_file、fim_log、fim_system）、`10_auth.sql`、`20_user.sql`
- 已知环境事实：Windows 宿主已有 MySQL 占用 3306（PID 8076），Windows 侧 `127.0.0.1:3306` 会命中宿主实例；WSL2 内集成测试与运行期服务均直连 WSL2 的本机 MySQL。WSL2 内 Go 模块下载受网络限制，构建使用 Windows 侧交叉编译产物，测试复用 `D:\go_project\gopath\pkg\mod` 模块缓存（`GOPROXY=off`）。

## 5. 复现命令（core 分组）

```bash
export FIM_DB_PASSWORD='<mysql-app-password>'
cd /mnt/d/go_project/fim
sudo -E bash deploy/wsl/setup.sh --group core
# 在 Windows 侧执行 Linux 交叉编译后：
bash deploy/wsl/start.sh --group core --no-build
bash deploy/wsl/status.sh --group core
```

## 6. 后续 full 分组安装（阶段 4）

```bash
export FIM_DB_PASSWORD='<mysql-app-password>'
export KAFKA_VERSION='<verified-version>' KAFKA_DOWNLOAD_URL='<verified-url>'
export MINIO_RELEASE='<verified-release>' MINIO_DOWNLOAD_URL='<verified-url>'
export MINIO_ROOT_USER='fim-admin' MINIO_ROOT_PASSWORD='<minio-secret>'
sudo -E bash deploy/wsl/setup.sh --group full
bash deploy/wsl/start.sh --group full --no-build
bash deploy/wsl/status.sh --group full
```
