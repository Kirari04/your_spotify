<script setup lang="ts">
import { computed, ref, shallowRef, watch, type Component } from "vue";

import type { RankingMetric } from "../gen/yourspotify/v1/statistics_pb";
import {
  dateLabel,
  formatDuration,
  formatPlays,
  type Bucket,
  type Point,
} from "./model";
import StatsSkeleton from "./StatsSkeleton.vue";

const props = defineProps<{
  points: Point[];
  bucket: Bucket;
  locale?: string;
  metric: RankingMetric;
  bars?: boolean;
}>();

const plot = shallowRef<Component>();
const failed = ref(false);
const charted = computed(
  () => props.points.length > 1 || (props.bars && props.points.length > 0),
);

// The chart code loads on first use. A failed import is not retried in
// place, because browsers keep returning the failed module until a reload.
watch(
  charted,
  (show) => {
    if (!show || plot.value || failed.value) return;
    import("./ChartPlot.vue").then(
      ({ default: component }) => (plot.value = component),
      () => (failed.value = true),
    );
  },
  { immediate: true },
);

function reload() {
  window.location.reload();
}
</script>

<template>
  <p v-if="!points.length" class="stats-message">
    Nothing played in this period.
  </p>
  <div v-else-if="!charted" class="timeline-single">
    <time :datetime="points[0].date">{{
      dateLabel(points[0].date, bucket, locale)
    }}</time>
    <p>
      <strong class="num">{{
        formatDuration(points[0].durationMs, locale)
      }}</strong>
      listened · {{ formatPlays(points[0].listens, locale) }}
    </p>
  </div>
  <template v-else>
    <div v-if="failed" class="stats-error" role="alert">
      <p>Could not load the chart.</p>
      <button class="button" type="button" @click="reload">Try again</button>
    </div>
    <component
      :is="plot"
      v-else-if="plot"
      :points="points"
      :bucket="bucket"
      :locale="locale"
      :metric="metric"
      :bars="bars" />
    <div v-else role="status">
      <span class="sr-only">Loading listening timeline…</span>
      <StatsSkeleton kind="chart" />
    </div>
    <div
      :class="failed ? 'timeline-data' : 'stats-sr-only'"
      :role="failed ? 'region' : undefined"
      :aria-label="failed ? 'Listening data' : undefined"
      :tabindex="failed ? 0 : undefined">
      <table>
        <caption class="stats-sr-only">
          Listening over time
        </caption>
        <thead>
          <tr>
            <th scope="col">
              {{ bucket === "hour" ? "Date and time" : "Date" }}
            </th>
            <th scope="col">Plays</th>
            <th scope="col">Time listened</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="point in points" :key="point.date">
            <th scope="row">{{ dateLabel(point.date, bucket, locale) }}</th>
            <td class="num">{{ point.listens.toLocaleString(locale) }}</td>
            <td class="num">{{ formatDuration(point.durationMs, locale) }}</td>
          </tr>
        </tbody>
      </table>
    </div>
  </template>
</template>

<style scoped>
.timeline-single {
  border-inline-start: 2px solid var(--tint);
  padding: 8px 14px;
  margin-block: 4px 8px;
  color: var(--muted);
}

.timeline-single p {
  margin: 4px 0 0;
  color: var(--text);
}

.timeline-data {
  max-block-size: 248px;
  overflow: auto;
  overscroll-behavior: contain;
  border: 1px solid var(--line);
  border-radius: var(--radius-s);
  background: var(--surface);
  font-size: 13px;
}

table {
  border-collapse: collapse;
  inline-size: 100%;
}

td,
th {
  border-block-end: 1px solid var(--line);
  padding: 7px 8px;
  font-weight: normal;
  text-align: start;
  white-space: nowrap;
}

td:last-child,
th:last-child {
  padding-inline-end: 12px;
}

td:first-child,
th:first-child {
  padding-inline-start: 12px;
}

td,
th:not(:first-child) {
  text-align: end;
}

thead th {
  position: sticky;
  inset-block-start: 0;
  background: var(--surface);
  color: var(--muted);
  vertical-align: bottom;
  white-space: normal;
}

tbody tr:last-child > * {
  border-block-end: 0;
}
</style>
