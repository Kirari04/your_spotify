<script setup lang="ts">
import { computed } from "vue";

const props = defineProps<{
  labels: string[];
  series: {
    label: string;
    values: (number | bigint | undefined)[];
    color?: string;
  }[];
  locale?: string;
  suffix?: string;
  percent?: boolean;
  fitPercent?: boolean;
  empty?: string;
}>();

const scale = computed(() => {
  if (props.percent && !props.fitPercent) return 100;
  const max = props.series.reduce(
    (largest, { values }) =>
      values.reduce<number>(
        (peak, value) => Math.max(peak, Number(value ?? 0)),
        largest,
      ),
    0,
  );
  const step = Math.max(1, max / 4);
  const magnitude = 10 ** Math.floor(Math.log10(step));
  const interval = [1, 2, 5, 10].find((factor) => factor >= step / magnitude)!;
  const top = 4 * interval * magnitude;
  return props.percent ? Math.min(100, top) : top;
});
const yTicks = computed(() =>
  Array.from({ length: 5 }, (_, index) => (scale.value * (4 - index)) / 4),
);
const dense = computed(() => props.labels.length > 5);
const xTicks = computed(() => {
  const last = props.labels.length - 1;
  return Array.from({ length: 5 }, (_, tick) => Math.round((last * tick) / 4));
});
function seriesColor(index: number) {
  const color = props.series[index]?.color;
  if (color) return color;
  return props.series.length === 1
    ? "var(--tint)"
    : `var(--series-${(index % 5) + 1}, var(--tint))`;
}
function display(value?: number | bigint, compact = false) {
  if (value === undefined) return "—";
  if (props.percent) {
    return (Number(value) / 100).toLocaleString(props.locale, {
      style: "percent",
      maximumFractionDigits: 1,
    });
  }
  const formatted = value.toLocaleString(props.locale, {
    maximumFractionDigits: 1,
    notation: compact ? "compact" : "standard",
  });
  return `${formatted}${props.suffix ?? ""}`;
}
</script>

<template>
  <p v-if="!labels.length" class="stats-message">
    {{ empty ?? "No data for this period." }}
  </p>
  <template v-else>
    <ul class="insight-key" role="list">
      <li
        v-for="({ label }, index) in series"
        :key="label"
        :style="{ '--series': seriesColor(index) }">
        {{ label }}
      </li>
    </ul>
    <div class="insight-chart" aria-hidden="true">
      <div class="insight-y-axis">
        <span v-for="tick in yTicks" :key="tick">
          {{ display(tick, scale >= 10_000) }}
        </span>
      </div>
      <div class="insight-plot" :class="{ 'insight-plot-dense': dense }">
        <div
          v-for="(label, index) in labels"
          :key="index"
          class="insight-chart-column"
          :title="
            [
              label,
              ...series.map(
                (row) => `${row.label}: ${display(row.values[index])}`,
              ),
            ].join(' · ')
          ">
          <div class="insight-bars">
            <span
              v-for="(row, seriesIndex) in series"
              :key="row.label"
              :style="{
                blockSize: `${(100 * Number(row.values[index] ?? 0)) / scale}%`,
                '--series': seriesColor(seriesIndex),
              }"></span>
          </div>
          <span
            v-if="!dense || xTicks.includes(index)"
            class="insight-x-axis"
            :class="{
              'insight-x-axis-extra':
                index === xTicks[1] || index === xTicks[3],
            }">
            {{ label }}
          </span>
        </div>
      </div>
    </div>
    <details class="insight-data">
      <summary>Chart data</summary>
      <table class="insight-table">
        <thead>
          <tr>
            <th scope="col">Category</th>
            <th v-for="row in series" :key="row.label" scope="col">
              {{ row.label }}
            </th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="(label, index) in labels" :key="index">
            <th scope="row">{{ label }}</th>
            <td v-for="row in series" :key="row.label" class="num">
              {{ display(row.values[index]) }}
            </td>
          </tr>
        </tbody>
      </table>
    </details>
  </template>
</template>
