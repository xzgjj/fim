#!/usr/bin/env bash
# 构建并启动 FIM 服务组：start.sh [--group core|full] [--only <unit>] [--no-build]
set -euo pipefail

source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"

GROUP="core"
ONLY=""
BUILD=1
while [[ $# -gt 0 ]]; do
  case "$1" in
    --group) GROUP="${2:?group required}"; shift 2 ;;
    --only) ONLY="${2:?unit required}"; shift 2 ;;
    --no-build) BUILD=0; shift ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done

if [[ "${GROUP}" != "core" && "${GROUP}" != "full" ]]; then
  echo "--group must be core or full" >&2
  exit 2
fi

sync_configs

if [[ "${BUILD}" -eq 1 ]]; then
  build_binaries
fi

if [[ -n "${ONLY}" ]]; then
  log "starting ${ONLY}"
  if [[ "${ONLY}" == "fim-reconcile" ]]; then
    systemctl start fim-reconcile.timer
    exit 0
  fi
  systemctl start "${ONLY}.service"
  exit 0
fi

while read -r unit; do
  log "starting ${unit}"
  systemctl start "${unit}.service"
done < <(start_order "${GROUP}")

systemctl start fim-reconcile.timer 2>/dev/null || true
log "group=${GROUP} started. Check: bash deploy/wsl/status.sh --group ${GROUP}"
log "For full group: bash deploy/sql/kafka-topics.sh after Kafka is healthy"