#!/usr/bin/env bash
# FIM WSL2 本地环境一次性安装与初始化（Ubuntu 26.04，systemd 已启用）。
# 需要 root 权限；只在用户明确同意安装系统软件后执行。
#
# 版本锁定策略：Kafka / MinIO 的版本号不凭记忆写死，必须由调用者显式提供
# KAFKA_VERSION + KAFKA_DOWNLOAD_URL、MINIO_RELEASE + MINIO_DOWNLOAD_URL，
# 从官方发布页核对后传入。
set -euo pipefail

if [[ "${EUID:-$(id -u)}" -ne 0 ]]; then
  echo "setup.sh must run as root (use: sudo -E bash deploy/wsl/setup.sh)" >&2
  exit 1
fi

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
ETC_DIR="${FIM_ETC_DIR:-/etc/fim}"
: "${FIM_DB_PASSWORD:?FIM_DB_PASSWORD is required (MySQL app user password)}"
: "${KAFKA_VERSION:?KAFKA_VERSION is required (verified from official release page)}"
: "${KAFKA_DOWNLOAD_URL:?KAFKA_DOWNLOAD_URL is required}"
: "${MINIO_RELEASE:?MINIO_RELEASE is required (verified from official release page)}"
: "${MINIO_DOWNLOAD_URL:?MINIO_DOWNLOAD_URL is required}"
: "${MINIO_ROOT_USER:?MINIO_ROOT_USER is required}"
: "${MINIO_ROOT_PASSWORD:?MINIO_ROOT_PASSWORD is required}"

log() { printf '[fim-setup] %s\n' "$*"; }

install_packages() {
  log "installing apt packages"
  export DEBIAN_FRONTEND=noninteractive
  apt-get update
  apt-get install -y --no-install-recommends \
    ca-certificates curl openssl mysql-server redis-server etcd-server coturn \
    openjdk-21-jre-headless
}

install_kafka_and_minio() {
  log "installing Kafka ${KAFKA_VERSION} and MinIO ${MINIO_RELEASE}"
  local tmp; tmp="$(mktemp -d)"
  curl -fsSL "${KAFKA_DOWNLOAD_URL}" -o "${tmp}/kafka.tgz"
  rm -rf /opt/fim/kafka && mkdir -p /opt/fim
  tar -xzf "${tmp}/kafka.tgz" -C /opt/fim
  mv /opt/fim/kafka_* /opt/fim/kafka
  curl -fsSL "${MINIO_DOWNLOAD_URL}" -o /usr/local/bin/minio
  chmod +x /usr/local/bin/minio
  rm -rf "${tmp}"
}

render_systemd_units() {
  log "rendering systemd units into /etc/systemd/system"
  mkdir -p "${ETC_DIR}/keys"
  local unit
  for unit in "${REPO_ROOT}"/deploy/systemd/fim-*.service; do
    sed -e "s|@FIM_ROOT@|${REPO_ROOT}|g" -e "s|@FIM_ETC@|${ETC_DIR}|g" \
      "${unit}" > "/etc/systemd/system/$(basename "${unit}")"
  done
  systemctl daemon-reload
}

write_configs() {
  log "writing configs, keys and middleware settings into ${ETC_DIR}"
  mkdir -p "${ETC_DIR}/keys" /var/lib/fim/{etcd,kafka,minio}
  cp "${REPO_ROOT}/configs/gateway.yaml" "${ETC_DIR}/gateway.yaml"
  cp "${REPO_ROOT}/configs/auth.yaml" "${ETC_DIR}/auth.yaml"
  cp "${REPO_ROOT}/configs/user.yaml" "${ETC_DIR}/user.yaml"

  # JWT RS256 keypair for WSL local environment
  if [[ ! -f "${ETC_DIR}/keys/jwt_private.pem" ]]; then
    openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 \
      -out "${ETC_DIR}/keys/jwt_private.pem"
    openssl rsa -in "${ETC_DIR}/keys/jwt_private.pem" -pubout \
      -out "${ETC_DIR}/keys/jwt_public.pem"
    chmod 600 "${ETC_DIR}/keys/jwt_private.pem"
  fi

  cp "${REPO_ROOT}/deploy/conf/etcd.yaml" "${ETC_DIR}/etcd.yaml"
  cp "${REPO_ROOT}/deploy/conf/turnserver.conf" "${ETC_DIR}/turnserver.conf"
  cp "${REPO_ROOT}/deploy/conf/kafka-server.properties" /opt/fim/kafka/config/server.properties

  umask 077
  cat > "${ETC_DIR}/auth.env" <<EOF
FIM_DB_DSN=fim:${FIM_DB_PASSWORD}@tcp(127.0.0.1:3306)/fim_auth?charset=utf8mb4&parseTime=True&loc=Local
EOF
  cat > "${ETC_DIR}/user.env" <<EOF
FIM_DB_DSN=fim:${FIM_DB_PASSWORD}@tcp(127.0.0.1:3306)/fim_user?charset=utf8mb4&parseTime=True&loc=Local
EOF
  cat > "${ETC_DIR}/minio.env" <<EOF
MINIO_ROOT_USER=${MINIO_ROOT_USER}
MINIO_ROOT_PASSWORD=${MINIO_ROOT_PASSWORD}
EOF
  umask 022
}

init_mysql() {
  log "creating schemas and service tables"
  systemctl enable --now fim-mysql.service
  for _ in $(seq 1 30); do
    mysqladmin ping --silent && break
    sleep 1
  done
  mysql < "${REPO_ROOT}/deploy/sql/00_schemas.sql"
  mysql < "${REPO_ROOT}/deploy/sql/10_auth.sql"
  mysql < "${REPO_ROOT}/deploy/sql/20_user.sql"
  mysql <<EOF
CREATE USER IF NOT EXISTS 'fim'@'127.0.0.1' IDENTIFIED BY '${FIM_DB_PASSWORD}';
GRANT ALL PRIVILEGES ON fim_auth.* TO 'fim'@'127.0.0.1';
GRANT ALL PRIVILEGES ON fim_user.* TO 'fim'@'127.0.0.1';
GRANT ALL PRIVILEGES ON fim_conversation.* TO 'fim'@'127.0.0.1';
GRANT ALL PRIVILEGES ON fim_group.* TO 'fim'@'127.0.0.1';
GRANT ALL PRIVILEGES ON fim_file.* TO 'fim'@'127.0.0.1';
GRANT ALL PRIVILEGES ON fim_log.* TO 'fim'@'127.0.0.1';
GRANT ALL PRIVILEGES ON fim_system.* TO 'fim'@'127.0.0.1';
FLUSH PRIVILEGES;
EOF
}

init_kafka() {
  log "formatting Kafka KRaft storage"
  if [[ ! -f /var/lib/fim/kafka/meta.properties ]]; then
    local cluster_id
    cluster_id="$(/opt/fim/kafka/bin/kafka-storage.sh random-uuid)"
    /opt/fim/kafka/bin/kafka-storage.sh format -t "${cluster_id}" \
      -c /opt/fim/kafka/config/server.properties
  fi
}

enable_units() {
  log "enabling FIM units"
  systemctl enable fim-mysql.service fim-redis.service fim-etcd.service \
    fim-auth.service fim-user.service fim-gateway.service \
    fim-kafka.service fim-minio.service fim-coturn.service
}

main() {
  install_packages
  install_kafka_and_minio
  write_configs
  render_systemd_units
  init_mysql
  init_kafka
  enable_units
  log "setup complete. Next: bash deploy/wsl/start.sh --group core"
  log "Kafka topics (after starting full group): bash deploy/sql/kafka-topics.sh"
}

main "$@"