<script setup lang="ts">
import { computed } from "vue";

const props = defineProps<{
  labels: string[];
  series: { label: string; values: (number | bigint | undefined)[] }[];
  locale?: string;
  suffix?: string;
  percent?: boolean;
  empty?: string;
}>();

const max = computed(() =>
  props.percent
    ? 100
    : Math.max(
        1,
        ...props.series.flatMap(({ values }) =>
          values.map((value) => Number(value ?? 0)),
        ),
      ),
);
function display(value?: number | bigint) {
  if (value === undefined) return "—";
  return `${value.toLocaleString(props.locale, { maximumFractionDigits: 1 })}${props.percent ? "%" : (props.suffix ?? "")}`;
}
</script>

<template>
  <p v-if="!labels.length" class="stats-message">
    {{ empty ?? "No data for this period." }}
  </p>
  <template v-else>
    <ul v-if="series.length > 1" class="insight-key" role="list">
      <li
        v-for="({ label }, index) in series"
        :key="label"
        :style="{
          '--series': `var(--series-${(index % 5) + 1}, var(--tint))`,
        }">
        {{ label }}
      </li>
    </ul>
    <div class="insight-chart" aria-hidden="true">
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
              blockSize: `${(100 * Number(row.values[index] ?? 0)) / max}%`,
              '--series':
                series.length === 1
                  ? 'var(--tint)'
                  : `var(--series-${(seriesIndex % 5) + 1}, var(--tint))`,
            }"></span>
        </div>
        <span
          class="insight-axis"
          v-if="
            index === 0 ||
            index === labels.length - 1 ||
            index % Math.ceil(labels.length / 5) === 0
          "
          >{{ label }}</span
        >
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
