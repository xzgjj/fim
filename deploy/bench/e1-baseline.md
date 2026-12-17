# FIM E1 中间件基线与启动记录（M0 产出）

> 记录规则：只写实测结果。未安装或未启动的组件如实标注“未实测（阻塞原因）”，不补写假数据。

## 1. 当前状态（由 E0 自检与本次执行环境得出）

| 组件 | core/full | 状态 | 说明 |
| --- | --- | --- | --- |
| WSL2 Ubuntu-26.04 + systemd | 基础 | 就绪 | `systemctl is-system-running` = `running` |
| WSL Go 1.26.8 / Python 3.14.4 | 构建 | 就绪 | Go 模块 `go 1.26.0` 可在 WSL 直接构建 Linux 目标 |
| MySQL 8.x（fim-mysql） | core | 未安装，未实测 | 系统未安装 `mysql-server`；需 root 授权后执行 `deploy/wsl/setup.sh` |
| Redis（fim-redis） | core | 未安装，未实测 | 系统未安装 `redis-server` |
| etcd（fim-etcd） | core | 未安装，未实测 | 系统未安装 `etcd-server` |
| 用户服务 / 认证服务 / 网关 | core | 未启动，未实测 | 依赖上述中间件；代码与单测/进程内 E2E 可在无中间件条件下验证 |
| Kafka（fim-kafka） | full | 未安装，未实测 | 需 `KAFKA_VERSION`/`KAFKA_DOWNLOAD_URL` 锁定后由 setup.sh 安装 |
| MinIO（fim-minio） | full | 未安装，未实测 | 需 `MINIO_RELEASE`/`MINIO_DOWNLOAD_URL` 锁定 |
| coturn（fim-coturn） | full | 未安装，未实测 | 阶段 4 才启用 |
| Prometheus / Grafana | full | 未部署 | 阶段 5；deploy/ 仅预留目录 |

## 2. 已完成的脚本级验证

- `bash -n` 检查通过：`deploy/wsl/{lib,setup,start,stop,status}.sh`、`deploy/sql/{kafka-topics,minio-init}.sh`
- `scripts/env_check.ps1` 运行成功并产出 `deploy/bench/env-selfcheck.md`
- 业务表建表脚本：`deploy/sql/00_schemas.sql`、`10_auth.sql`、`20_user.sql`（语法待 MySQL 可用时实测）

## 3. 解除阻塞后的实测命令（需用户授权安装系统软件）

```bash
# 在 WSL Ubuntu-26.04 中，root 权限；Kafka/MinIO 版本与下载地址按官方发布页锁定后传入
export FIM_DB_PASSWORD='<mysql-app-password>'
export KAFKA_VERSION='<verified-version>' KAFKA_DOWNLOAD_URL='<verified-url>'
export MINIO_RELEASE='<verified-release>' MINIO_DOWNLOAD_URL='<verified-url>'
export MINIO_ROOT_USER='fim-admin' MINIO_ROOT_PASSWORD='<minio-secret>'
sudo -E bash deploy/wsl/setup.sh
bash deploy/wsl/start.sh --group full
bash deploy/sql/kafka-topics.sh
bash deploy/wsl/status.sh --group full
```

本文件将在中间件可用后按以上命令回填各组件的启动耗时、内存占用与健康检查实测值。