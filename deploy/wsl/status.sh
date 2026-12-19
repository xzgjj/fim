#!/usr/bin/env bash
# 查看 FIM 服务组状态、监听端口与网关健康检查：status.sh [--group core|full]
set -euo pipefail

source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"

GROUP="core"
while [[ $# -gt 0 ]]; do
  case "$1" in
    --group) GROUP="${2:?group required}"; shift 2 ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done

units=("${CORE_UNITS[@]}")
if [[ "${GROUP}" == "full" ]]; then
  units+=("${FULL_EXTRA_UNITS[@]}")
fi

failed=0
printf '%-16s %-10s %s\n' "UNIT" "STATE" "MAINPID"
for unit in "${units[@]}"; do
  state="$(systemctl is-active "${unit}.service" 2>/dev/null || true)"
  pid="$(systemctl show -p MainPID --value "${unit}.service" 2>/dev/null || true)"
  printf '%-16s %-10s %s\n' "${unit}" "${state:-unknown}" "${pid:-0}"
  if [[ "${state}" != "active" ]]; then
    failed=1
  fi
done

log "listening ports (core subset)"
ss -ltnp 2>/dev/null | grep -E ':(3306|6379|2379|9090|9091|9092|9093|9094|9095|9097|8888|9000|3478)\b' || true

if command -v curl >/dev/null 2>&1; then
  if curl -fsS --max-time 3 http://127.0.0.1:8888/healthz >/dev/null 2>&1; then
    log "gateway /healthz OK"
  else
    log "gateway /healthz FAILED"
    failed=1
  fi
fi

exit "${failed}"