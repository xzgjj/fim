#!/usr/bin/env bash
# 预创建 FIM 全部 Kafka topic（幂等）。分区/副本数由部署环境变量提供。
set -euo pipefail

BOOTSTRAP="${KAFKA_BOOTSTRAP:-127.0.0.1:9092}"
PARTITIONS="${KAFKA_PARTITIONS:-3}"
REPLICATION="${KAFKA_REPLICATION:-1}"
KAFKA_TOPICS_BIN="${KAFKA_TOPICS_BIN:-kafka-topics.sh}"

# M2 实际生产/消费 topic + DLQ（im.consumer.dlq 在 spec2-2 中统一为 im.event.dlq）
topics=(
  im.message
  im.event.conversation
  im.event.auth
  im.event.user
  im.event.group
  im.event.presence
  im.event.file
  im.log.service
  im.log.client
  im.event.dlq
)

for topic in "${topics[@]}"; do
  "${KAFKA_TOPICS_BIN}" --bootstrap-server "${BOOTSTRAP}" \
    --create --if-not-exists \
    --topic "${topic}" \
    --partitions "${PARTITIONS}" \
    --replication-factor "${REPLICATION}"
done
echo "kafka topics ready on ${BOOTSTRAP}: ${#topics[@]} topics"
