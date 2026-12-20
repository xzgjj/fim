#!/usr/bin/env bash
# FIM WSL2 服务组启停公共函数（被 start.sh / stop.sh / status.sh 复用）。
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
CORE_UNITS=(fim-mysql fim-redis fim-etcd fim-user fim-auth fim-group fim-conversation fim-file fim-log fim-system fim-gateway)
FULL_EXTRA_UNITS=(fim-kafka fim-minio fim-coturn)

log() { printf '[fim] %s\n' "$*"; }

# sync_configs copies the tracked service configs into /etc/fim so start.sh
# never boots stale deployed configs after a repo config change (e.g. a new
# required section such as SystemRPC).
sync_configs() {
  local etc_dir="${FIM_ETC_DIR:-/etc/fim}"
  mkdir -p "${etc_dir}"
  local name
  for name in gateway auth user conversation group file log system; do
    install -m 0644 "${REPO_ROOT}/configs/${name}.yaml" "${etc_dir}/${name}.yaml"
  done
}

# start_order outputs units in dependency order (middleware first).
start_order() {
  local group="$1"
  printf '%s\n' fim-mysql fim-redis fim-etcd
  if [[ "${group}" == "full" ]]; then
    printf '%s\n' fim-kafka fim-minio fim-coturn
  fi
  printf '%s\n' fim-user fim-auth fim-group fim-conversation fim-file fim-log fim-system fim-gateway
}

stop_order() {
  local group="$1"
  printf '%s\n' fim-gateway fim-system fim-log fim-file fim-conversation fim-group fim-auth fim-user
  if [[ "${group}" == "full" ]]; then
    printf '%s\n' fim-coturn fim-minio fim-kafka
  fi
  printf '%s\n' fim-etcd fim-redis fim-mysql
}

build_binaries() {
  local out="${REPO_ROOT}/build/bin"
  mkdir -p "${out}"
  log "building linux binaries into ${out}"
  (cd "${REPO_ROOT}" && GOOS=linux GOARCH=amd64 go build -o "${out}/fim-auth" ./app/auth/rpc \
    && GOOS=linux GOARCH=amd64 go build -o "${out}/fim-user" ./app/user/rpc \
    && GOOS=linux GOARCH=amd64 go build -o "${out}/fim-group" ./app/group/rpc \
    && GOOS=linux GOARCH=amd64 go build -o "${out}/fim-log" ./app/log/rpc \
    && GOOS=linux GOARCH=amd64 go build -o "${out}/fim-system" ./app/system/rpc \
    && GOOS=linux GOARCH=amd64 go build -o "${out}/fim-gateway" ./app/gateway \
    && GOOS=linux GOARCH=amd64 go build -o "${out}/fim-conversation" ./app/conversation/rpc \
    && GOOS=linux GOARCH=amd64 go build -o "${out}/fim-file" ./app/file/rpc \
    && GOOS=linux GOARCH=amd64 go build -o "${out}/fim" ./cmd/fim)
}