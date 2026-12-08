<script setup lang="ts">
import { computed } from "vue";

import type { ListeningHour } from "../gen/yourspotify/v1/statistics_pb";
import { formatDuration } from "./model";

const props = defineProps<{
  hours: ListeningHour[];
  locale?: string;
  weekStartsOn: number;
}>();
const labels = computed(
  () =>
    new Intl.DateTimeFormat(props.locale, {
      weekday: "short",
      timeZone: "UTC",
    }),
);
const rows = computed(() =>
  Array.from({ length: 7 }, (_, index) => {
    const day = (props.weekStartsOn + index) % 7 || 7;
    return {
      day,
      label: labels.value.format(new Date(Date.UTC(2026, 0, 4 + day))),
    };
  }),
);
const cells = computed(
  () =>
    new Map(
      props.hours.map((hour) => [
        hour.weekday * 24 + hour.hour,
        hour.total?.durationMs ?? 0n,
      ]),
    ),
);
const max = computed(() =>
  Math.max(1, ...Array.from(cells.value.values(), Number)),
);
const slots = Array.from({ length: 24 }, (_, hour) => hour);
const displayTime = (hour: number) => `${String(hour).padStart(2, "0")}:00`;
</script>

<template>
  <p v-if="!hours.length" class="stats-message">
    Nothing played in this period.
  </p>
  <table v-else class="heatmap">
    <caption class="stats-sr-only">
      Listening time by weekday and hour
    </caption>
    <thead>
      <tr>
        <th scope="col"><span class="stats-sr-only">Weekday</span></th>
        <th v-for="hour in slots" :key="hour" scope="col">
          <span :class="{ 'stats-sr-only': hour % 6 !== 0 }">{{
            displayTime(hour)
          }}</span>
        </th>
      </tr>
    </thead>
    <tbody>
      <tr v-for="{ day, label } in rows" :key="day">
        <th scope="row">{{ label }}</th>
        <td
          v-for="hour in slots"
          :key="hour"
          :title="`${label} ${displayTime(hour)} · ${formatDuration(cells.get(day * 24 + hour) ?? 0n, locale)}`">
          <span
            class="cell"
            :style="{
              '--strength': `${100 * Math.sqrt(Number(cells.get(day * 24 + hour) ?? 0n) / max)}%`,
            }">
            <span class="stats-sr-only">{{
              formatDuration(cells.get(day * 24 + hour) ?? 0n, locale)
            }}</span>
          </span>
        </td>
      </tr>
    </tbody>
  </table>
</template>

<style scoped>
.heatmap {
  width: 100%;
  table-layout: fixed;
  border-spacing: 2px;
  font-size: 11px;
  color: var(--muted);
  text-align: left;
}

th {
  font-weight: 500;
}
th:first-child {
  width: 36px;
}
td {
  padding: 0;
}

.cell {
  display: block;
  background: color-mix(in srgb, var(--tint) var(--strength), var(--surface));
  border-radius: 2px;
  height: 16px;
}
</style>
