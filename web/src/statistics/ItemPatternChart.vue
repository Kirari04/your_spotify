<script setup lang="ts">
import type { Day } from "date-fns";
import { computed } from "vue";

import {
  type GetItemListeningPatternResponse,
  type ListeningTotal,
  RankingMetric,
} from "../gen/yourspotify/v1/statistics_pb";

import "../insights/styles.css";
import InsightChart from "../insights/InsightChart.vue";
import { metricValue } from "./model";

const props = defineProps<{
  pattern: GetItemListeningPatternResponse;
  category: "weekdays" | "hours";
  metric: RankingMetric;
  weekStartsOn: Day;
  locale?: string;
}>();

function shares(rows: ListeningTotal[]) {
  const values = rows.map((row) => metricValue(row, props.metric));
  const total = values.reduce((sum, value) => sum + value, 0n);
  return values.map((value) =>
    total === 0n ? 0 : (100 * Number(value)) / Number(total),
  );
}

const indices = computed(() => {
  if (props.category === "hours")
    return Array.from({ length: 24 }, (_, hour) => hour);
  const first = (props.weekStartsOn + 6) % 7;
  return Array.from({ length: 7 }, (_, index) => (first + index) % 7);
});
const labels = computed(() => {
  const hours = props.category === "hours";
  const format = new Intl.DateTimeFormat(
    props.locale,
    hours
      ? {
          timeZone: "UTC",
          hour: "2-digit",
          minute: "2-digit",
          hourCycle: "h23",
        }
      : { timeZone: "UTC", weekday: "long" },
  );
  return indices.value.map((index) =>
    format.format(Date.UTC(2024, 0, hours ? 1 : 1 + index, hours ? index : 0)),
  );
});
const series = computed(() => {
  const by = props.category;
  const item = shares(props.pattern.item?.[by] ?? []);
  const overall = shares(props.pattern.overall?.[by] ?? []);
  return [
    {
      label: "This item",
      color: "var(--tint)",
      values: indices.value.map((i) => item[i]),
    },
    {
      label: "All listening",
      color: "var(--muted)",
      values: indices.value.map((i) => overall[i]),
    },
  ];
});
</script>

<template>
  <p class="insight-note">
    Each bar shows the share of
    {{ metric === RankingMetric.DURATION ? "listening time" : "plays" }}
    in that {{ category === "hours" ? "hour" : "weekday" }}. All listening
    covers the time between the item's first and last play in this period.
  </p>
  <InsightChart
    :labels="labels"
    :series="series"
    :locale="locale"
    percent
    fit-percent />
</template>
