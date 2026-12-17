#!/usr/bin/env bash
# 初始化 MinIO 私有桶（幂等）。凭据仅通过环境变量注入，不落盘到仓库。
set -euo pipefail

: "${MINIO_ENDPOINT:?MINIO_ENDPOINT required, e.g. http://127.0.0.1:9000}"
: "${MINIO_ACCESS_KEY:?MINIO_ACCESS_KEY required}"
: "${MINIO_SECRET_KEY:?MINIO_SECRET_KEY required}"
ALIAS="${MINIO_ALIAS:-fim}"
BUCKET="${MINIO_BUCKET:-fim-private}"
MC_BIN="${MC_BIN:-mc}"

"${MC_BIN}" alias set "${ALIAS}" "${MINIO_ENDPOINT}" "${MINIO_ACCESS_KEY}" "${MINIO_SECRET_KEY}"
"${MC_BIN}" mb --ignore-existing "${ALIAS}/${BUCKET}"
# 私有桶：禁止匿名读写（M1 仅预留，文件服务在 spec2-4 使用）
"${MC_BIN}" anonymous set none "${ALIAS}/${BUCKET}"
echo "minio bucket ready: ${ALIAS}/${BUCKET}"