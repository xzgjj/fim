#!/usr/bin/env bash
# P0-3 数据库最小权限账号初始化（可重复执行）。
# - 每个服务账号只拥有本库的 SELECT/INSERT/UPDATE/DELETE，不含 DDL/GRANT。
# - 迁移/DDL 使用独立的 fim_migrator 账号。
# - 移除历史通配账号 fim_test@'%'、旧的跨库全权限账号 fim、以及远程 root 入口。
# - FIM_DB_REQUIRE_TLS=1 时要求服务与迁移账号必须使用 TLS（客户端 DSN 需带 tls=preferred）。
# 仅通过本机 root socket 执行：mysql -uroot < deploy/wsl/db_accounts.sh 不适用；
# 请运行：FIM_DB_PASSWORD=*** bash deploy/wsl/db_accounts.sh [--print]
set -euo pipefail

PRINT_ONLY=0
if [[ "${1:-}" == "--print" ]]; then
  PRINT_ONLY=1
fi

: "${FIM_DB_PASSWORD:?FIM_DB_PASSWORD is required}"

service_password() {
  local svc="$1"
  local upper
  upper="$(printf '%s' "${svc}" | tr '[:lower:]-' '[:upper:]_')"
  local var="FIM_${upper}_DB_PASSWORD"
  local value="${!var:-}"
  if [[ -z "${value}" ]]; then
    value="${FIM_DB_PASSWORD}-${svc}"
  fi
  printf '%s' "${value}"
}

sql_escape() {
  local value="$1"
  printf '%s' "${value//\'/\'\'}"
}

REQUIRE_CLAUSE=""
if [[ "${FIM_DB_REQUIRE_TLS:-0}" == "1" ]]; then
  REQUIRE_CLAUSE=" REQUIRE SSL"
fi

accounts=(auth user conversation group file log system)
sql_parts=()
for svc in "${accounts[@]}"; do
  pw="$(sql_escape "$(service_password "${svc}")")"
  for host in 127.0.0.1 localhost; do
    sql_parts+=("CREATE USER IF NOT EXISTS 'fim_${svc}'@'${host}' IDENTIFIED BY '${pw}'${REQUIRE_CLAUSE};")
    sql_parts+=("ALTER USER 'fim_${svc}'@'${host}' IDENTIFIED BY '${pw}'${REQUIRE_CLAUSE};")
    sql_parts+=("REVOKE ALL PRIVILEGES, GRANT OPTION FROM 'fim_${svc}'@'${host}';")
    sql_parts+=("GRANT SELECT, INSERT, UPDATE, DELETE ON fim_${svc}.* TO 'fim_${svc}'@'${host}';")
  done
done

migrate_pw="$(sql_escape "${FIM_MIGRATE_DB_PASSWORD:-${FIM_DB_PASSWORD}-migrator}")"
for host in 127.0.0.1 localhost; do
  sql_parts+=("CREATE USER IF NOT EXISTS 'fim_migrator'@'${host}' IDENTIFIED BY '${migrate_pw}'${REQUIRE_CLAUSE};")
  sql_parts+=("ALTER USER 'fim_migrator'@'${host}' IDENTIFIED BY '${migrate_pw}'${REQUIRE_CLAUSE};")
  sql_parts+=("REVOKE ALL PRIVILEGES, GRANT OPTION FROM 'fim_migrator'@'${host}';")
  for svc in "${accounts[@]}"; do
    sql_parts+=("GRANT ALL PRIVILEGES ON fim_${svc}.* TO 'fim_migrator'@'${host}';")
  done
done

sql_parts+=(
  "DROP USER IF EXISTS 'fim_test'@'%';"
  "DROP USER IF EXISTS 'fim'@'127.0.0.1';"
  "DROP USER IF EXISTS 'fim'@'localhost';"
  "DROP USER IF EXISTS 'root'@'%';"
  "DROP USER IF EXISTS 'root'@'127.0.0.1';"
  "FLUSH PRIVILEGES;"
)

if [[ "${PRINT_ONLY}" == "1" ]]; then
  printf '%s\n' "${sql_parts[@]}"
  exit 0
fi
for statement in "${sql_parts[@]}"; do
  # REVOKE 在账号尚无任何授权时可能返回 1141，忽略该幂等噪声。
  if [[ "${statement}" == REVOKE* ]]; then
    mysql -uroot -e "${statement}" 2>/dev/null || true
  else
    mysql -uroot -e "${statement}"
  fi
done
printf '[fim-db] least-privilege accounts applied\n'