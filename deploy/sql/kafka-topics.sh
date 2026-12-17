#!/usr/bin/env bash
# 预创建 FIM 全部 Kafka topic（幂等）。分区/副本数由部署环境变量提供。
set -euo pipefail

BOOTSTRAP="${KAFKA_BOOTSTRAP:-127.0.0.1:9092}"
PARTITIONS="${KAFKA_PARTITIONS:-3}"
REPLICATION="${KAFKA_REPLICATION:-1}"
KAFKA_TOPICS_BIN="${KAFKA_TOPICS_BIN:-kafka-topics.sh}"

topics=(
  im.event.auth
  im.event.file
  im.event.push
  im.event.deliver
  im.message.send
  im.message.recall
  im.message.read
  im.message.sync
  im.group.event
  im.conversation.event
  im.call.event
  im.push.chat
  im.push.offline
)

for topic in "${topics[@]}"; do
  "${KAFKA_TOPICS_BIN}" --bootstrap-server "${BOOTSTRAP}" \
    --create --if-not-exists \
    --topic "${topic}" \
    --partitions "${PARTITIONS}" \
    --replication-factor "${REPLICATION}"
done
echo "kafka topics ready on ${BOOTSTRAP}: ${#topics[@]} topics"