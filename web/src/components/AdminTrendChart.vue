<script setup lang="ts">
import { computed } from "vue";

import type { AdminStatDaily } from "@/api/admin";
import { t } from "@/i18n/locales";

const props = defineProps<{ items: AdminStatDaily[] }>();

const WIDTH = 640;
const HEIGHT = 220;
const PAD_X = 40;
const PAD_Y = 28;

interface Point {
  x: number;
  y: number;
  value: number;
}

const chart = computed(() => {
  const rows = props.items;
  const innerW = WIDTH - PAD_X * 2;
  const innerH = HEIGHT - PAD_Y * 2;
  const max = Math.max(1, ...rows.flatMap((row) => [row.activeUsers, row.messages]));
  const x = (index: number): number =>
    rows.length <= 1 ? PAD_X + innerW / 2 : PAD_X + (index * innerW) / (rows.length - 1);
  const y = (value: number): number => PAD_Y + innerH - (value / max) * innerH;
  const series = (pick: (row: AdminStatDaily) => number): Point[] =>
    rows.map((row, index) => ({ x: x(index), y: y(pick(row)), value: pick(row) }));
  return {
    active: series((row) => row.activeUsers),
    messages: series((row) => row.messages),
    grid: [0, 0.5, 1].map((ratio) => ({ y: PAD_Y + innerH * ratio, label: Math.round(max * (1 - ratio)) })),
    firstDate: rows[0]?.date ?? "",
    lastDate: rows[rows.length - 1]?.date ?? ""
  };
});

function polyline(points: Point[]): string {
  return points.map((p) => `${p.x.toFixed(1)},${p.y.toFixed(1)}`).join(" ");
}
</script>

<template>
  <div class="trend-chart">
    <p v-if="items.length === 0">{{ t("暂无数据") }}</p>
    <template v-else>
      <div class="trend-legend">
        <span><i class="dot active" />{{ t("活跃用户") }}</span>
        <span><i class="dot messages" />{{ t("消息数") }}</span>
      </div>
      <svg
        class="admin-trend-svg"
        role="img"
        :aria-label="t('日统计趋势')"
        :viewBox="`0 0 ${WIDTH} ${HEIGHT}`"
        preserveAspectRatio="xMidYMid meet"
      >
        <g class="grid">
          <template v-for="line in chart.grid" :key="line.y">
            <line :x1="PAD_X" :x2="WIDTH - PAD_X" :y1="line.y" :y2="line.y" />
            <text :x="4" :y="line.y + 4">{{ line.label }}</text>
          </template>
        </g>
        <polyline class="series active" :points="polyline(chart.active)" />
        <polyline class="series messages" :points="polyline(chart.messages)" />
        <circle v-for="(p, i) in chart.active" :key="`a-${i}`" class="point active" :cx="p.x" :cy="p.y" r="3">
          <title>{{ t("活跃用户") }}: {{ p.value }}</title>
        </circle>
        <circle v-for="(p, i) in chart.messages" :key="`m-${i}`" class="point messages" :cx="p.x" :cy="p.y" r="3">
          <title>{{ t("消息数") }}: {{ p.value }}</title>
        </circle>
        <text :x="PAD_X" :y="HEIGHT - 6">{{ chart.firstDate }}</text>
        <text :x="WIDTH - PAD_X" :y="HEIGHT - 6" text-anchor="end">{{ chart.lastDate }}</text>
      </svg>
    </template>
  </div>
</template>

<style scoped>
.trend-chart { margin-bottom: 20px; }
.trend-legend { display: flex; gap: 16px; font-size: 12px; color: #4b5563; }
.trend-legend .dot { display: inline-block; width: 8px; height: 8px; border-radius: 50%; margin-right: 4px; }
.dot.active, .point.active { background: #2563eb; fill: #2563eb; }
.dot.messages, .point.messages { background: #f59e0b; fill: #f59e0b; }
.admin-trend-svg { width: 100%; max-width: 760px; height: auto; background: #fff; border-radius: 8px; }
.grid line { stroke: #e5e7eb; stroke-width: 1; }
.grid text { font-size: 10px; fill: #6b7280; }
.series { fill: none; stroke-width: 2; }
.series.active { stroke: #2563eb; }
.series.messages { stroke: #f59e0b; }
.admin-trend-svg text { font-size: 10px; fill: #6b7280; }
</style>