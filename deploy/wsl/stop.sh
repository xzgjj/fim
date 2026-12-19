#!/usr/bin/env bash
# 停止 FIM 服务组：stop.sh [--group core|full] [--only <unit>]
# 默认逆依赖顺序停止；精确停止单个组件用 --only。
set -euo pipefail

source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"

GROUP="core"
ONLY=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --group) GROUP="${2:?group required}"; shift 2 ;;
    --only) ONLY="${2:?unit required}"; shift 2 ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done

if [[ -n "${ONLY}" ]]; then
  log "stopping ${ONLY}"
  if [[ "${ONLY}" == "fim-reconcile" ]]; then
    systemctl stop fim-reconcile.timer || true
    systemctl stop fim-reconcile.service || true
    exit 0
  fi
  systemctl stop "${ONLY}.service"
  exit 0
fi

systemctl stop fim-reconcile.timer 2>/dev/null || true
while read -r unit; do
  log "stopping ${unit}"
  systemctl stop "${unit}.service" || true
done < <(stop_order "${GROUP}")
log "group=${GROUP} stopped"