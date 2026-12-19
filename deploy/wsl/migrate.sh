#!/usr/bin/env bash
# 应用 deploy/sql/migrations 下的幂等增量迁移；用于已有环境的升级。
# 默认使用本机 root 的 mysql 客户端（与 setup.sh 一致），可用 MYSQL_BIN 覆盖。
set -euo pipefail

if [[ "${EUID:-$(id -u)}" -ne 0 ]]; then
  echo "migrate.sh must run as root (use: sudo bash deploy/wsl/migrate.sh)" >&2
  exit 1
fi

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
MYSQL_BIN="${MYSQL_BIN:-mysql}"

shopt -s nullglob
files=("${REPO_ROOT}"/deploy/sql/migrations/*.sql)
if [[ "${#files[@]}" -eq 0 ]]; then
  echo "[fim-migrate] no migration files found" >&2
  exit 1
fi
for file in "${files[@]}"; do
  echo "[fim-migrate] applying $(basename "${file}")"
  "${MYSQL_BIN}" < "${file}"
done
echo "[fim-migrate] done (${#files[@]} migrations)"