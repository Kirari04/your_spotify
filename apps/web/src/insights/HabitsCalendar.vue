<script setup lang="ts">
import { computed, watchEffect, ref } from "vue";

import type { ListeningDay } from "../gen/yourspotify/v1/statistics_pb";
import { dateLabel, formatDuration, formatPlays } from "../statistics/model";
import { dayTop } from "./model";

const props = defineProps<{
  days: ListeningDay[];
  first?: string;
  last?: string;
  locale?: string;
  weekStartsOn: number;
}>();
const year = ref("");
const years = computed(() => {
  const first = Number((props.first ?? props.days[0]?.date)?.slice(0, 4));
  const last = Number((props.last ?? props.days.at(-1)?.date)?.slice(0, 4));
  if (!Number.isInteger(first) || !Number.isInteger(last) || last < first)
    return [];
  return Array.from({ length: last - first + 1 }, (_, index) =>
    String(last - index),
  );
});
watchEffect(() => {
  if (!years.value.includes(year.value)) year.value = years.value[0] ?? "";
});
const totals = computed(
  () => new Map(props.days.map((day) => [day.date, day.total])),
);
const peak = computed(() =>
  props.days.reduce(
    (max, day) =>
      day.date.startsWith(year.value)
        ? Math.max(max, Number(day.total?.durationMs ?? 0n))
        : max,
    1,
  ),
);
const months = computed(() => {
  if (!year.value) return [];
  const result = Array.from({ length: 12 }, (_unused, index) => {
    const first = new Date(Date.UTC(Number(year.value), index, 1));
    const days = new Date(
      Date.UTC(Number(year.value), index + 1, 0),
    ).getUTCDate();
    const prefix = first.toISOString().slice(0, 7);
    return {
      prefix,
      offset: (first.getUTCDay() - props.weekStartsOn + 7) % 7,
      days: Array.from(
        { length: days },
        (_, dayIndex) => `${prefix}-${String(dayIndex + 1).padStart(2, "0")}`,
      ),
    };
  });
  const first = props.first ?? props.days[0]?.date;
  const last = props.last ?? props.days.at(-1)?.date;
  return result.filter(
    ({ prefix }) =>
      (!first || prefix >= first.slice(0, 7)) &&
      (!last || prefix <= last.slice(0, 7)),
  );
});
function label(date: string) {
  const value = totals.value.get(date);
  return `${dateLabel(date, "day", props.locale)} · ${formatPlays(value?.listens ?? 0n, props.locale)} · ${formatDuration(value?.durationMs ?? 0n, props.locale)}`;
}
</script>

<template>
  <div v-if="years.length > 1" class="calendar-controls">
    <label class="insight-control"
      >Calendar year
      <select v-model="year">
        <option v-for="option in years" :key="option">{{ option }}</option>
      </select></label
    >
  </div>
  <p v-if="!months.length" class="stats-message">
    No calendar activity in this period.
  </p>
  <div v-else class="calendar">
    <div v-for="month in months" :key="month.prefix">
      <h3>{{ dateLabel(month.prefix, "month", locale) }}</h3>
      <div class="calendar-month">
        <span
          v-for="blank in month.offset"
          :key="blank"
          aria-hidden="true"></span>
        <template v-for="date in month.days" :key="date">
          <RouterLink
            v-if="totals.get(date)?.listens"
            :to="dayTop(date)"
            :aria-label="label(date)"
            :title="label(date)"
            :style="{
              '--strength': `${30 + 70 * Math.sqrt(Number(totals.get(date)?.durationMs ?? 0n) / peak)}%`,
            }" />
          <span v-else class="calendar-empty" aria-hidden="true"></span>
        </template>
      </div>
    </div>
  </div>
</template>

<style scoped>
.calendar-controls {
  margin-block-end: 14px;
}
.calendar {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(100px, 1fr));
  gap: 12px;
}
h3 {
  margin: 0 0 5px;
  font-size: 12px;
  font-weight: 500;
  color: var(--muted);
}
.calendar-month {
  display: grid;
  grid-template-rows: repeat(7, 1fr);
  grid-auto-flow: column;
  grid-auto-columns: minmax(12px, 1fr);
  gap: 3px;
}
.calendar-month > * {
  min-block-size: 15px;
  border-radius: 2px;
}
.calendar-month a {
  background: color-mix(in srgb, var(--tint) var(--strength), var(--surface));
}
.calendar-month a:focus-visible {
  outline-offset: 0;
}
.calendar-empty {
  background: var(--line);
}
</style>
