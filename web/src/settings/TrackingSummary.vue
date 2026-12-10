<script setup lang="ts">
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { computed, onMounted, onUnmounted, ref } from "vue";

import {
  TrackingInterruption_Cause as Cause,
  type TrackingStatus,
} from "../gen/yourspotify/v1/account_pb";
import type { SessionUser } from "../gen/yourspotify/v1/app_pb";
import { dateLocale, timeZoneOrLocal } from "../history/period";
import {
  causeLabel,
  formatGapDuration,
  importCoverageLabel,
  trackingIntervals,
  trackingTimeline,
  trackingWindowDays,
  type TrackingInterval,
} from "./tracking";

const props = defineProps<{
  tracking?: TrackingStatus;
  viewer: SessionUser;
  reauthRequired: boolean;
}>();

const now = ref(Date.now());
let timer: number | undefined;
onMounted(() => {
  timer = window.setInterval(() => (now.value = Date.now()), 60_000);
});
onUnmounted(() => window.clearInterval(timer));

const locale = computed(() => dateLocale(props.viewer.dateFormat));
const timeZone = computed(() => timeZoneOrLocal(props.viewer.timezone));
const dates = computed(
  () =>
    new Intl.DateTimeFormat(locale.value, {
      dateStyle: "medium",
      timeStyle: "short",
      timeZone: timeZone.value,
    }),
);
const days = computed(
  () =>
    new Intl.DateTimeFormat(locale.value, {
      month: "short",
      day: "numeric",
      timeZone: timeZone.value,
    }),
);

const lastChecked = computed(() => {
  const timestamp = props.tracking?.lastCheckedAt;
  return timestamp && dates.value.format(timestampDate(timestamp));
});
const recordedSince = computed(() => {
  const timestamp = props.tracking?.recordedSince;
  return timestamp && dates.value.format(timestampDate(timestamp));
});
const timeline = computed(
  () => props.tracking && trackingTimeline(props.tracking, now.value),
);
const all = computed(() =>
  props.tracking ? trackingIntervals(props.tracking, now.value) : [],
);
const ongoing = computed(() => all.value.find((interval) => interval.ongoing));
const awaitingCheck = computed(
  () => ongoing.value?.cause === Cause.AUTHORIZATION && !props.reauthRequired,
);

function range(interval: TrackingInterval) {
  const start = new Date(interval.start);
  return interval.ongoing
    ? `Since ${dates.value.format(start)}`
    : dates.value.formatRange(start, new Date(interval.end));
}
function describe(interval: TrackingInterval) {
  const state = interval.ongoing ? "ongoing" : "resolved";
  return `${intervalCause(interval)}, ${state}: ${range(interval)} (${formatGapDuration(interval.end - interval.start)})`;
}
function intervalCause(interval: TrackingInterval) {
  if (interval.ongoing && interval.cause === Cause.AUTHORIZATION)
    return props.reauthRequired
      ? "Spotify sign-in required"
      : "Waiting for a check after sign-in";
  return causeLabel(interval.cause);
}
function iso(at: number) {
  return new Date(at).toISOString();
}

const headline = computed(() => {
  if (ongoing.value?.provisional)
    return `No successful tracking check since ${dates.value.format(new Date(ongoing.value.start))}.`;
  if (ongoing.value)
    return `Tracking interrupted since ${dates.value.format(new Date(ongoing.value.start))}.`;
  const count = timeline.value?.inWindow.length ?? 0;
  if (!count)
    return `No recorded tracking interruptions in the last ${trackingWindowDays} days.`;
  return `${count.toLocaleString(locale.value)} tracking ${count === 1 ? "interruption" : "interruptions"} in the last ${trackingWindowDays} days.`;
});
const chartLabel = computed(() => {
  const view = timeline.value;
  if (!view) return "";
  const parts = [
    `Tracking timeline for the last ${trackingWindowDays} days.`,
    headline.value,
  ];
  if (view.unrecorded > 0)
    parts.push(`Tracking was not recorded before ${recordedSince.value}.`);
  if (view.importOverlap.length)
    parts.push("Highlighted sections overlap dates in completed imports.");
  return parts.join(" ");
});
const total = computed(() => {
  const count = props.tracking?.interruptionCount ?? 0n;
  return `${count.toLocaleString(locale.value)} ${count === 1n ? "interruption" : "interruptions"} recorded in total`;
});
</script>

<template>
  <div class="tracking-summary">
    <template v-if="tracking && timeline">
      <p class="tracking-headline">
        <span
          v-if="ongoing"
          class="tracking-swatch tracking-swatch-ongoing"
          aria-hidden="true" />
        {{ headline }}
      </p>
      <p class="tracking-meta">
        <template v-if="lastChecked"
          >Last successful check {{ lastChecked }} ·
        </template>
        {{ total }}.
      </p>
      <p v-if="awaitingCheck" class="tracking-meta">
        Waiting for the first successful check after Spotify sign-in.
      </p>
      <figure class="tracking-chart">
        <div class="tracking-track" role="img" :aria-label="chartLabel">
          <span
            v-if="timeline.unrecorded > 0"
            class="tracking-unrecorded"
            :style="{ width: `${timeline.unrecorded}%` }"
            :title="`Not recorded before ${recordedSince}`" />
          <span
            v-for="segment in timeline.segments"
            :key="segment.intervals[0].start"
            class="tracking-gap"
            :class="{ 'tracking-gap-ongoing': segment.ongoing }"
            :style="{
              left: `min(${segment.left}%, calc(100% - 4px))`,
              width: `${segment.width}%`,
            }"
            :title="segment.intervals.map(describe).join('\n')" />
          <span
            v-for="range in timeline.importOverlap"
            :key="`${range.left}:${range.width}`"
            class="tracking-import"
            :style="{
              left: `min(${range.left}%, calc(100% - 2px))`,
              width: `${range.width}%`,
            }"
            title="Dates overlap a completed import file" />
        </div>
        <div class="tracking-axis" aria-hidden="true">
          <span
            v-for="(tick, index) in timeline.ticks"
            :key="tick.at"
            class="tracking-tick"
            :class="{
              'tracking-tick-start': index === 0,
              'tracking-tick-end': index === timeline.ticks.length - 1,
              'tracking-tick-minor': index % 2 === 1,
            }"
            :style="{ left: `${tick.position}%` }"
            >{{
              index === timeline.ticks.length - 1 ? "Now" : days.format(tick.at)
            }}</span
          >
        </div>
        <figcaption class="tracking-legend">
          <span
            ><span class="tracking-swatch tracking-swatch-clear" />No gap
            recorded</span
          >
          <span v-if="timeline.segments.some((segment) => !segment.ongoing)"
            ><span
              class="tracking-swatch tracking-swatch-resolved" />Interrupted,
            resolved</span
          >
          <span v-if="ongoing"
            ><span
              class="tracking-swatch tracking-swatch-ongoing" />Interrupted,
            ongoing</span
          >
          <span v-if="timeline.unrecorded > 0"
            ><span class="tracking-swatch tracking-swatch-unrecorded" />Not
            recorded</span
          >
          <span v-if="timeline.importOverlap.length"
            ><span class="tracking-swatch tracking-swatch-import" />Import range
            overlap</span
          >
        </figcaption>
      </figure>
      <details v-if="all.length" class="tracking-details">
        <summary>
          Interruption details ({{ all.length.toLocaleString(locale) }})
        </summary>
        <ol>
          <li
            v-for="(interval, index) in all"
            :key="`${interval.start}:${interval.cause}:${index}`">
            <span class="tracking-cause">
              {{ intervalCause(interval) }}
              <strong v-if="interval.ongoing" class="tracking-badge"
                >Ongoing</strong
              >
            </span>
            <span>
              <time :datetime="iso(interval.start)">{{ range(interval) }}</time>
              ·
              {{ formatGapDuration(interval.end - interval.start) }}
            </span>
            <span
              v-if="interval.importOverlap.length"
              class="tracking-import-label">
              {{ importCoverageLabel(interval) }}
            </span>
          </li>
        </ol>
      </details>
      <p class="tracking-note">
        Tracking has been recorded since {{ recordedSince }}. Some plays may be
        missing during an interruption. Spotify can return recent plays when
        collection resumes.
      </p>
      <p
        v-if="all.some((interval) => interval.importOverlap.length)"
        class="tracking-note">
        Import overlap uses the first and last music timestamps in each file.
      </p>
    </template>
    <p v-else-if="reauthRequired" class="tracking-note">
      A Spotify sign-in is required before tracking can resume. The interruption
      start is unknown.
    </p>
    <p v-else class="tracking-note">
      No successful tracking check recorded yet. The timeline starts with the
      first check.
    </p>
  </div>
</template>

<style scoped>
.tracking-summary {
  --gap-clear: color-mix(in srgb, var(--tint) 28%, var(--surface));
  --gap-resolved: color-mix(in srgb, var(--down) 60%, var(--surface));
  --gap-ongoing: var(--down);
  --gap-import: var(--up);
  --gap-unrecorded: repeating-linear-gradient(
    135deg,
    color-mix(in srgb, var(--muted) 35%, transparent) 0 2px,
    transparent 2px 6px
  );
  display: grid;
  gap: 8px;
  margin-top: 14px;
  min-width: 0;
  color: var(--muted);
  font-size: 14px;
}
.tracking-summary p {
  margin: 0;
  line-height: 1.5;
}
.tracking-headline {
  display: flex;
  align-items: center;
  gap: 8px;
  color: var(--text);
  font-weight: 600;
}
.tracking-chart {
  margin: 4px 0 0;
  min-width: 0;
  container-type: inline-size;
}
@container (max-width: 360px) {
  .tracking-tick-minor {
    visibility: hidden;
  }
}
.tracking-track {
  position: relative;
  height: 16px;
  border-radius: var(--radius-s);
  background: var(--gap-clear);
  overflow: hidden;
}
.tracking-unrecorded {
  position: absolute;
  inset-block: 0;
  inset-inline-start: 0;
  background: var(--gap-unrecorded), var(--surface);
  box-shadow: inset -2px 0 0 var(--surface);
}
.tracking-gap {
  position: absolute;
  inset-block: 0;
  background: var(--gap-resolved);
  min-width: 4px;
}
.tracking-gap-ongoing {
  background:
    repeating-linear-gradient(
      45deg,
      color-mix(in srgb, var(--surface) 35%, transparent) 0 2px,
      transparent 2px 6px
    ),
    var(--gap-ongoing);
}
.tracking-import {
  position: absolute;
  inset-block-end: 0;
  height: 6px;
  min-width: 2px;
  border-top: 1px solid var(--surface);
  background: var(--gap-import);
}
.tracking-axis {
  position: relative;
  height: 22px;
  margin-top: 4px;
  border-top: 1px solid var(--line);
  font-family: var(--font-num);
  font-size: 11px;
}
.tracking-tick {
  position: absolute;
  top: 4px;
  transform: translateX(-50%);
  white-space: nowrap;
}
.tracking-tick::before {
  content: "";
  position: absolute;
  top: -9px;
  left: 50%;
  height: 4px;
  border-left: 1px solid var(--line);
}
.tracking-tick-start {
  transform: none;
}
.tracking-tick-start::before {
  left: 0;
}
.tracking-tick-end {
  transform: translateX(-100%);
}
.tracking-tick-end::before {
  left: auto;
  right: 0;
}
.tracking-legend {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 14px;
  margin-top: 4px;
  font-size: 13px;
}
.tracking-legend > span {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.tracking-swatch {
  display: inline-block;
  flex: none;
  width: 12px;
  height: 12px;
  border-radius: 3px;
}
.tracking-swatch-clear {
  background: var(--gap-clear);
}
.tracking-swatch-resolved {
  background: var(--gap-resolved);
}
.tracking-swatch-ongoing {
  background:
    repeating-linear-gradient(
      45deg,
      color-mix(in srgb, var(--surface) 35%, transparent) 0 2px,
      transparent 2px 6px
    ),
    var(--gap-ongoing);
}
.tracking-swatch-unrecorded {
  background: var(--gap-unrecorded), var(--surface);
  box-shadow: inset 0 0 0 1px var(--line);
}
.tracking-swatch-import {
  height: 6px;
  background: var(--gap-import);
}
.tracking-details summary {
  width: fit-content;
  min-height: 32px;
  padding-block: 6px;
  color: var(--text);
  cursor: pointer;
}
.tracking-details summary:focus-visible {
  outline: 2px solid var(--tint);
  outline-offset: 2px;
  border-radius: var(--radius-s);
}
.tracking-details ol {
  display: grid;
  gap: 6px;
  margin: 4px 0 0;
  padding: 0;
  list-style: none;
}
.tracking-details li {
  display: grid;
  gap: 2px;
  padding: 8px 10px;
  border: 1px solid var(--line);
  border-radius: var(--radius);
  background: var(--surface);
  overflow-wrap: anywhere;
}
.tracking-cause {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  color: var(--text);
}
.tracking-badge {
  padding: 0 6px;
  border-radius: 999px;
  background: color-mix(in srgb, var(--down) 18%, var(--surface));
  color: var(--down);
  font-size: 12px;
  font-weight: 600;
}
.tracking-note {
  font-size: 13px;
}
.tracking-import-label {
  color: var(--text);
}
@media (forced-colors: active) {
  .tracking-track {
    border: 1px solid CanvasText;
  }
  .tracking-gap,
  .tracking-swatch-resolved,
  .tracking-swatch-ongoing {
    background: Highlight;
    forced-color-adjust: none;
  }
  .tracking-import,
  .tracking-swatch-import {
    background: CanvasText;
    forced-color-adjust: none;
  }
}
</style>
