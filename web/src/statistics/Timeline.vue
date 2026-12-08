<script setup lang="ts">
import { defineAsyncComponent, h, ref } from "vue";

import type { RankingMetric } from "../gen/yourspotify/v1/statistics_pb";
import {
  dateLabel,
  formatDuration,
  formatPlays,
  type Bucket,
  type Point,
} from "./model";
import StatsSkeleton from "./StatsSkeleton.vue";

defineProps<{
  points: Point[];
  bucket: Bucket;
  locale?: string;
  metric: RankingMetric;
  bars?: boolean;
}>();

const open = ref(false);
const chartUnavailable = () =>
  h(
    "p",
    { class: "stats-message", role: "status" },
    "Chart unavailable. Open the listening data table to see the values.",
  );
const ChartPlot = defineAsyncComponent({
  loader: () =>
    import("./ChartPlot.vue")
      .then(({ default: plot }) => plot)
      .catch(() => chartUnavailable),
  loadingComponent: () =>
    h("div", { role: "status" }, [
      h("span", { class: "sr-only" }, "Loading listening timeline…"),
      h(StatsSkeleton, { kind: "chart" }),
    ]),
  delay: 0,
});
</script>

<template>
  <p v-if="!points.length" class="stats-message">
    Nothing played in this period.
  </p>
  <div v-else-if="!bars && points.length === 1" class="timeline-single">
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
    <ChartPlot
      :points="points"
      :bucket="bucket"
      :locale="locale"
      :metric="metric"
      :bars="bars" />
    <details
      class="timeline-data"
      @toggle="open = ($event.currentTarget as HTMLDetailsElement).open">
      <summary>Listening data table</summary>
      <table v-if="open">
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
    </details>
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
  color: var(--muted);
  font-size: 13px;
}

summary {
  cursor: pointer;
  inline-size: fit-content;
}

table {
  border-collapse: collapse;
  width: 100%;
  margin-top: 12px;
}

td,
th {
  border-block-end: 1px solid var(--line);
  padding: 6px 4px;
  font-weight: normal;
  text-align: start;
}

td,
th:not(:first-child) {
  text-align: end;
}
</style>
