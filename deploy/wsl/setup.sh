#!/usr/bin/env bash
# FIM WSL2 本地环境一次性安装与初始化（Ubuntu 26.04，systemd 已启用）。
# 需要 root 权限；只在用户明确同意安装系统软件后执行。
#
# 版本锁定策略：Kafka / MinIO 的版本号不凭记忆写死，必须由调用者显式提供
# KAFKA_VERSION + KAFKA_DOWNLOAD_URL、MINIO_RELEASE + MINIO_DOWNLOAD_URL，
# 从官方发布页核对后传入。支持 --group core|full，core 仅安装 MySQL/Redis/etcd 与 FIM 核心服务。
set -euo pipefail

if [[ "${EUID:-$(id -u)}" -ne 0 ]]; then
  echo "setup.sh must run as root (use: sudo -E bash deploy/wsl/setup.sh)" >&2
  exit 1
fi

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
ETC_DIR="${FIM_ETC_DIR:-/etc/fim}"
GROUP="full"
while [[ $# -gt 0 ]]; do
  case "$1" in
    --group) GROUP="${2:?group required}"; shift 2 ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done
if [[ "${GROUP}" != "core" && "${GROUP}" != "full" ]]; then
  echo "--group must be core or full" >&2
  exit 2
fi
: "${FIM_DB_PASSWORD:?FIM_DB_PASSWORD is required (MySQL app user password)}"
if [[ "${GROUP}" == "full" ]]; then
  : "${KAFKA_VERSION:?KAFKA_VERSION is required (verified from official release page)}"
  : "${KAFKA_DOWNLOAD_URL:?KAFKA_DOWNLOAD_URL is required}"
  : "${MINIO_RELEASE:?MINIO_RELEASE is required (verified from official release page)}"
  : "${MINIO_DOWNLOAD_URL:?MINIO_DOWNLOAD_URL is required}"
  : "${MINIO_ROOT_USER:?MINIO_ROOT_USER is required}"
  : "${MINIO_ROOT_PASSWORD:?MINIO_ROOT_PASSWORD is required}"
fi

log() { printf '[fim-setup] %s\n' "$*"; }

install_packages() {
  log "installing apt packages"
  export DEBIAN_FRONTEND=noninteractive
  apt-get update
  local packages=(ca-certificates curl openssl mysql-server redis-server etcd-server)
  if [[ "${GROUP}" == "full" ]]; then
    packages+=(coturn openjdk-21-jre-headless)
  fi
  apt-get install -y --no-install-recommends "${packages[@]}"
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

render_unit_file() {
  local unit="$1"
  sed -e "s|@FIM_ROOT@|${REPO_ROOT}|g" -e "s|@FIM_ETC@|${ETC_DIR}|g" \
    "${REPO_ROOT}/deploy/systemd/${unit}" > "/etc/systemd/system/${unit}"
}

render_systemd_units() {
  log "rendering systemd units into /etc/systemd/system"
  mkdir -p "${ETC_DIR}/keys"
  local name
  local units
  if [[ "${GROUP}" == "core" ]]; then
    units=(fim-mysql fim-redis fim-etcd fim-user fim-auth fim-group fim-conversation fim-file fim-log fim-system fim-gateway)
  else
    units=(fim-mysql fim-redis fim-etcd fim-user fim-auth fim-group fim-conversation fim-file fim-log fim-system fim-gateway fim-kafka fim-minio fim-coturn)
  fi
  for name in "${units[@]}"; do
    render_unit_file "${name}.service"
  done
  render_unit_file fim-reconcile.service
  render_unit_file fim-reconcile.timer
  systemctl daemon-reload
}

write_configs() {
  log "writing configs, keys and middleware settings into ${ETC_DIR}"
  mkdir -p "${ETC_DIR}/keys" /var/lib/fim/{etcd,kafka,minio}
  cp "${REPO_ROOT}/configs/gateway.yaml" "${ETC_DIR}/gateway.yaml"
  cp "${REPO_ROOT}/configs/auth.yaml" "${ETC_DIR}/auth.yaml"
  cp "${REPO_ROOT}/configs/user.yaml" "${ETC_DIR}/user.yaml"
  cp "${REPO_ROOT}/configs/conversation.yaml" "${ETC_DIR}/conversation.yaml"
  cp "${REPO_ROOT}/configs/group.yaml" "${ETC_DIR}/group.yaml"
  cp "${REPO_ROOT}/configs/file.yaml" "${ETC_DIR}/file.yaml"
  cp "${REPO_ROOT}/configs/log.yaml" "${ETC_DIR}/log.yaml"
  cp "${REPO_ROOT}/configs/system.yaml" "${ETC_DIR}/system.yaml"

  # JWT RS256 keypair for WSL local environment
  if [[ ! -f "${ETC_DIR}/keys/jwt_private.pem" ]]; then
    openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 \
      -out "${ETC_DIR}/keys/jwt_private.pem"
    openssl rsa -in "${ETC_DIR}/keys/jwt_private.pem" -pubout \
      -out "${ETC_DIR}/keys/jwt_public.pem"
    chmod 600 "${ETC_DIR}/keys/jwt_private.pem"
  fi

  cp "${REPO_ROOT}/deploy/conf/etcd.yaml" "${ETC_DIR}/etcd.yaml"
  if [[ "${GROUP}" == "full" ]]; then
    cp "${REPO_ROOT}/deploy/conf/turnserver.conf" "${ETC_DIR}/turnserver.conf"
    cp "${REPO_ROOT}/deploy/conf/kafka-server.properties" /opt/fim/kafka/config/server.properties
  fi

  umask 077
  local tls_suffix=""
  if [[ "${FIM_DB_REQUIRE_TLS:-0}" == "1" ]]; then
    tls_suffix="&tls=preferred"
  fi
  local auth_pw user_pw conv_pw group_pw file_pw log_pw system_pw admin_token
  auth_pw="${FIM_AUTH_DB_PASSWORD:-${FIM_DB_PASSWORD}-auth}"
  user_pw="${FIM_USER_DB_PASSWORD:-${FIM_DB_PASSWORD}-user}"
  conv_pw="${FIM_CONVERSATION_DB_PASSWORD:-${FIM_DB_PASSWORD}-conversation}"
  group_pw="${FIM_GROUP_DB_PASSWORD:-${FIM_DB_PASSWORD}-group}"
  file_pw="${FIM_FILE_DB_PASSWORD:-${FIM_DB_PASSWORD}-file}"
  log_pw="${FIM_LOG_DB_PASSWORD:-${FIM_DB_PASSWORD}-log}"
  system_pw="${FIM_SYSTEM_DB_PASSWORD:-${FIM_DB_PASSWORD}-system}"
  admin_token="${FIM_ADMIN_TOKEN:-fim-admin-${FIM_DB_PASSWORD}}"
  cat > "${ETC_DIR}/auth.env" <<EOF
FIM_DB_DSN=fim_auth:${auth_pw}@tcp(127.0.0.1:3306)/fim_auth?charset=utf8mb4&parseTime=True&loc=Local${tls_suffix}
FIM_KAFKA_BROKERS=127.0.0.1:9092
EOF
  cat > "${ETC_DIR}/user.env" <<EOF
FIM_DB_DSN=fim_user:${user_pw}@tcp(127.0.0.1:3306)/fim_user?charset=utf8mb4&parseTime=True&loc=Local${tls_suffix}
FIM_ADMIN_TOKEN=${admin_token}
FIM_SYSTEM_RPC_ENDPOINTS=127.0.0.1:9099
EOF
  cat > "${ETC_DIR}/group.env" <<EOF
FIM_GROUP_DB_DSN=fim_group:${group_pw}@tcp(127.0.0.1:3306)/fim_group?charset=utf8mb4&parseTime=True&loc=Local${tls_suffix}
FIM_KAFKA_BROKERS=127.0.0.1:9092
FIM_ADMIN_TOKEN=${admin_token}
FIM_SYSTEM_RPC_ENDPOINTS=127.0.0.1:9099
EOF
  cat > "${ETC_DIR}/conversation.env" <<EOF
FIM_DB_DSN=fim_conversation:${conv_pw}@tcp(127.0.0.1:3306)/fim_conversation?charset=utf8mb4&parseTime=True&loc=Local${tls_suffix}
FIM_KAFKA_BROKERS=127.0.0.1:9092
FIM_ADMIN_TOKEN=${admin_token}
FIM_SYSTEM_RPC_ENDPOINTS=127.0.0.1:9099
EOF
  cat > "${ETC_DIR}/file.env" <<EOF
FIM_FILE_DB_DSN=fim_file:${file_pw}@tcp(127.0.0.1:3306)/fim_file?charset=utf8mb4&parseTime=True&loc=Local${tls_suffix}
FIM_KAFKA_BROKERS=127.0.0.1:9092
FIM_OSS_ENDPOINT=127.0.0.1:9000
FIM_OSS_ACCESS_KEY=${MINIO_ROOT_USER}
FIM_OSS_SECRET_KEY=${MINIO_ROOT_PASSWORD}
EOF
  cat > "${ETC_DIR}/log.env" <<EOF
FIM_LOG_DB_DSN=fim_log:${log_pw}@tcp(127.0.0.1:3306)/fim_log?charset=utf8mb4&parseTime=True&loc=Local${tls_suffix}
FIM_KAFKA_BROKERS=127.0.0.1:9092
FIM_ADMIN_TOKEN=${admin_token}
EOF
  cat > "${ETC_DIR}/system.env" <<EOF
FIM_SYSTEM_DB_DSN=fim_system:${system_pw}@tcp(127.0.0.1:3306)/fim_system?charset=utf8mb4&parseTime=True&loc=Local${tls_suffix}
FIM_KAFKA_BROKERS=127.0.0.1:9092
FIM_ADMIN_TOKEN=${admin_token}
FIM_SYSTEM_JWT_PRIVATE_KEY=${ETC_DIR}/keys/jwt_private.pem
EOF
  cat > "${ETC_DIR}/gateway.env" <<EOF
FIM_ADMIN_TOKEN=${admin_token}
FIM_SYSTEM_RPC_ENDPOINTS=127.0.0.1:9099
FIM_LOG_RPC_ENDPOINTS=127.0.0.1:9098
EOF
  cat > "${ETC_DIR}/reconcile.env" <<EOF
FIM_CONVERSATION_DB_DSN=fim_conversation:${conv_pw}@tcp(127.0.0.1:3306)/fim_conversation?charset=utf8mb4&parseTime=True&loc=Local${tls_suffix}
FIM_GROUP_DB_DSN=fim_group:${group_pw}@tcp(127.0.0.1:3306)/fim_group?charset=utf8mb4&parseTime=True&loc=Local${tls_suffix}
FIM_USER_DB_DSN=fim_user:${user_pw}@tcp(127.0.0.1:3306)/fim_user?charset=utf8mb4&parseTime=True&loc=Local${tls_suffix}
FIM_FILE_DB_DSN=fim_file:${file_pw}@tcp(127.0.0.1:3306)/fim_file?charset=utf8mb4&parseTime=True&loc=Local${tls_suffix}
EOF
  if [[ "${GROUP}" == "full" ]]; then
    cat > "${ETC_DIR}/minio.env" <<EOF
MINIO_ROOT_USER=${MINIO_ROOT_USER}
MINIO_ROOT_PASSWORD=${MINIO_ROOT_PASSWORD}
EOF
  fi
  umask 022
}

apply_migrations() {
  log "applying SQL migrations"
  local file
  for file in "${REPO_ROOT}"/deploy/sql/migrations/*.sql; do
    [[ -f "${file}" ]] || continue
    mysql < "${file}"
  done
}

bcrypt_hash() {
  local binary="${REPO_ROOT}/build/bin/fim"
  if [[ -x "${binary}" ]]; then
    printf '%s' "$1" | "${binary}" admin hash-password
  else
    (cd "${REPO_ROOT}" && printf '%s' "$1" | go run ./cmd/fim admin hash-password)
  fi
}

seed_admin() {
  local admin_pw="${FIM_ADMIN_PASSWORD:-}"
  local generated=0
  if [[ -z "${admin_pw}" ]]; then
    admin_pw="$(openssl rand -hex 12)1a"
    generated=1
  fi
  local admin_hash
  admin_hash="$(bcrypt_hash "${admin_pw}")" || {
    log "failed to hash initial admin password"
    exit 1
  }
  mysql <<SQL
INSERT IGNORE INTO fim_system.sys_admin
  (id, username, password_hash, role, status, must_change_password, created_at, updated_at)
VALUES
  (1, 'admin', '${admin_hash}', 'super', 0, 1, NOW(3), NOW(3));
SQL
  if [[ "${generated}" -eq 1 ]]; then
    umask 077
    printf '%s\n' "${admin_pw}" > "${ETC_DIR}/admin-initial-password"
    chmod 600 "${ETC_DIR}/admin-initial-password"
    umask 022
    log "generated initial admin password in ${ETC_DIR}/admin-initial-password (forced change on first login)"
  else
    log "initial admin seeded from FIM_ADMIN_PASSWORD (forced change on first login)"
  fi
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
  mysql < "${REPO_ROOT}/deploy/sql/30_conversation.sql"
  mysql < "${REPO_ROOT}/deploy/sql/40_group.sql"
  mysql < "${REPO_ROOT}/deploy/sql/50_file.sql"
  mysql < "${REPO_ROOT}/deploy/sql/60_log_system.sql"
  apply_migrations
  FIM_DB_PASSWORD="${FIM_DB_PASSWORD}" bash "${REPO_ROOT}/deploy/wsl/db_accounts.sh"
  seed_admin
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
  local units=(fim-mysql.service fim-redis.service fim-etcd.service \
    fim-auth.service fim-user.service fim-group.service fim-conversation.service fim-file.service fim-log.service fim-system.service fim-gateway.service \
    fim-reconcile.timer)
  if [[ "${GROUP}" == "full" ]]; then
    units+=(fim-kafka.service fim-minio.service fim-coturn.service)
  fi
  systemctl enable "${units[@]}"
}

main() {
  install_packages
  if [[ "${GROUP}" == "full" ]]; then
    install_kafka_and_minio
  fi
  write_configs
  render_systemd_units
  init_mysql
  if [[ "${GROUP}" == "full" ]]; then
    init_kafka
  fi
  enable_units
  log "setup complete. Next: bash deploy/wsl/start.sh --group core"
  if [[ "${GROUP}" == "full" ]]; then
    log "Kafka topics (after starting full group): bash deploy/sql/kafka-topics.sh"
  fi
}

main "$@"