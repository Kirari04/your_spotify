<script setup lang="ts">
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { computed, ref, watch } from "vue";

import SkeletonBlock from "../components/SkeletonBlock.vue";
import type {
  SpotifyUsageBucket,
  SpotifyUsageWindow,
} from "../gen/yourspotify/v1/maintenance_pb";
import { settingsError, useAdminSettings } from "../settings/account";

import "../statistics/styles.css";
import StatStrip from "../statistics/StatStrip.vue";
import { localPause } from "./budget";
import { useSpotifyUsage, utcDate } from "./maintenance";

const query = useSpotifyUsage();
const { data: usage } = query;
const settings = useAdminSettings();
watch(
  () => {
    const current = settings.data.value?.settings;
    return current
      ? `${current.spotifyHourlyBudget}/${current.spotifyDailyBudget}`
      : undefined;
  },
  (current, old) => {
    if (old !== undefined && current !== undefined && old !== current)
      void query.refetch();
  },
);

const ranges = [
  { key: "hourly", label: "24 hours" },
  { key: "daily", label: "30 days" },
  { key: "weekly", label: "13 weeks" },
] as const;
const range = ref<(typeof ranges)[number]["key"]>("hourly");
const points = computed(() => usage.value?.[range.value] ?? []);
const chartMax = computed(() =>
  Math.max(1, ...points.value.map((point) => Number(point.requests))),
);
const busiest = computed(() =>
  points.value.reduce<SpotifyUsageBucket | undefined>(
    (max, point) => (point.requests > (max?.requests ?? 0n) ? point : max),
    undefined,
  ),
);
const sources = new Map([
  ["polling", "Playback polling"],
  ["import", "History imports"],
  ["isrc", "Duplicate lookups"],
  ["catalog", "Catalog enrichment"],
  ["albums", "Album details"],
  ["auth", "Spotify sign-in"],
  ["player", "In-app player"],
  ["other", "Other"],
]);
const sourceLabel = (source: string) => sources.get(source) ?? source;
const limitLabel = (kind: string) =>
  ({
    ban: "Request block",
    quota: "Quota reached",
    retried: "Short rate limit",
  })[kind] ?? kind;

function pointLabel(point: SpotifyUsageBucket) {
  if (!point.start) return "";
  return timestampDate(point.start).toLocaleString(
    undefined,
    range.value === "hourly"
      ? {
          day: "numeric",
          month: "short",
          hour: "numeric",
          minute: "numeric",
          timeZone: "UTC",
        }
      : { day: "numeric", month: "short", timeZone: "UTC" },
  );
}

function stat(label: string, value?: SpotifyUsageWindow) {
  const previous = value?.previousRequests ?? 0n;
  return {
    label,
    value: (value?.requests ?? 0n).toLocaleString(),
    note: previous ? "vs previous period" : undefined,
    delta: previous
      ? Number(value?.requests ?? 0n) / Number(previous) - 1
      : undefined,
  };
}

const stats = computed(() => [
  stat("Last full hour", usage.value?.lastFullHour),
  stat("Last 24 hours", usage.value?.lastDay),
  stat("Last 7 days", usage.value?.lastWeek),
  {
    label: "Rate limits, 7 days",
    value: (usage.value?.lastWeek?.rateLimited ?? 0n).toLocaleString(),
  },
]);
const sourceTotal = computed(() =>
  Number(usage.value?.lastWeek?.requests ?? 0n),
);
const percent = (used = 0n, limit = 0n) =>
  limit ? Math.min((100 * Number(used)) / Number(limit), 100) : 0;
const paused = computed(() => localPause(usage.value?.budget));
</script>

<template>
  <template v-if="query.isPending.value">
    <div class="settings-panel usage-verdict">
      <p class="sr-only" role="status">Loading Spotify API usage…</p>
      <div aria-hidden="true">
        <SkeletonBlock class="settings-skeleton-heading" />
        <SkeletonBlock class="settings-skeleton-note usage-skeleton-note" />
      </div>
    </div>
    <div class="stats-strip" aria-hidden="true">
      <div v-for="cell in 4" :key="cell">
        <SkeletonBlock class="usage-skeleton-label" />
        <SkeletonBlock class="usage-skeleton-value" />
      </div>
    </div>
  </template>
  <div v-if="query.isError.value" class="settings-panel">
    <p class="settings-error" role="alert">
      {{
        settingsError(query.error.value, "Could not load Spotify API usage.")
      }}
    </p>
    <button type="button" class="button" @click="query.refetch()">
      Try again
    </button>
  </div>
  <template v-if="usage">
    <section
      class="settings-panel usage-verdict"
      aria-labelledby="usage-verdict"
      role="status">
      <h2
        id="usage-verdict"
        :class="{
          'settings-danger': usage.block || usage.lastDay?.rateLimited,
        }">
        {{
          usage.block
            ? "Blocked by Spotify"
            : paused
              ? "Background work paused"
              : usage.lastDay?.rateLimited || usage.errorsLastDay >= 10n
                ? "Watch"
                : "Spotify API usage"
        }}
      </h2>
      <p v-if="usage.block" class="settings-note">
        {{
          usage.block.kind === "quota"
            ? "The Spotify app quota is exhausted."
            : "Spotify is temporarily blocking requests."
        }}
        Every request to Spotify, including polling and sign-in, waits until
        around {{ utcDate(usage.block.until) }} UTC. Spotify sets this time, and
        changing the limits below cannot shorten it.
      </p>
      <p v-else-if="paused" class="settings-note">
        Imports and lookups are paused on this instance to stay within the
        {{ paused }} request limit. Spotify is not blocking requests, and
        polling and sign-in continue. Background work resumes around
        {{ utcDate(usage.budget?.resumesAt) }} UTC.
      </p>
      <p
        v-else-if="usage.lastDay?.rateLimited || usage.errorsLastDay >= 10n"
        class="settings-note">
        {{ (usage.lastDay?.rateLimited ?? 0n).toLocaleString() }} rate-limited
        requests and {{ usage.errorsLastDay.toLocaleString() }} failed requests
        in the last 24 hours.
      </p>
      <p v-else class="settings-note">
        {{
          sourceTotal
            ? "No rate limits in the last 24 hours."
            : "No requests to Spotify counted in the last 7 days."
        }}
      </p>
    </section>
    <StatStrip :stats="stats" />

    <section
      v-if="usage.budget"
      class="settings-panel"
      aria-labelledby="budget-usage">
      <h2 id="budget-usage">Request limits</h2>
      <p class="settings-note">
        Requests from every source count. Only background work pauses at a
        limit. The rolling hour is counted in five-minute steps, so a request
        counts for 60 to 65 minutes.
      </p>
      <div class="budget-numbers">
        <span>Rolling hour</span>
        <span class="num"
          >{{ usage.budget.hourlyUsed.toLocaleString() }} /
          {{ usage.budget.hourlyLimit.toLocaleString() }}</span
        >
      </div>
      <progress
        aria-label="Hourly request limit used"
        :value="percent(usage.budget.hourlyUsed, usage.budget.hourlyLimit)"
        max="100" />
      <div class="budget-numbers">
        <span>Last 24 hours</span>
        <span class="num"
          >{{ usage.budget.used.toLocaleString() }} /
          {{ usage.budget.dailyLimit.toLocaleString() }}</span
        >
      </div>
      <progress
        aria-label="Daily request limit used"
        :value="percent(usage.budget.used, usage.budget.dailyLimit)"
        max="100" />
      <p class="settings-note">
        {{ usage.budget.background.toLocaleString() }} background requests in
        the last 24 hours.
        <template v-if="paused"
          >The {{ paused }} limit is reached. Background requests can resume
          around {{ utcDate(usage.budget.resumesAt) }} UTC.</template
        >
      </p>
    </section>
  </template>
  <slot />
  <div class="settings-panels">
    <template v-if="query.isPending.value">
      <div class="settings-panel" aria-hidden="true">
        <div class="chart-head">
          <SkeletonBlock class="settings-skeleton-heading" />
          <SkeletonBlock class="usage-skeleton-range" />
        </div>
        <SkeletonBlock class="usage-skeleton-chart" />
      </div>
      <div class="settings-panel" aria-hidden="true">
        <SkeletonBlock class="settings-skeleton-heading" />
        <SkeletonBlock class="settings-skeleton-note" />
        <div v-for="row in 3" :key="row" class="source-row">
          <SkeletonBlock class="settings-skeleton-label" />
          <SkeletonBlock class="usage-skeleton-bar" />
        </div>
      </div>
    </template>
    <template v-if="usage">
      <section class="settings-panel" aria-labelledby="usage-requests">
        <div class="chart-head">
          <h2 id="usage-requests">Requests</h2>
          <div
            class="settings-segmented"
            role="group"
            aria-label="Request history range">
            <button
              v-for="item of ranges"
              :key="item.key"
              type="button"
              class="button"
              :aria-pressed="range === item.key"
              @click="range = item.key">
              {{ item.label }}
            </button>
          </div>
        </div>
        <figure class="request-chart">
          <div class="bars" aria-hidden="true">
            <div
              v-for="point of points"
              :key="point.start?.seconds.toString()"
              class="bar-slot"
              :title="`${pointLabel(point)} UTC · ${point.requests.toLocaleString()} requests · ${point.rateLimited.toLocaleString()} rate limited`">
              <div
                class="quantity"
                :class="{ limited: point.rateLimited }"
                :style="{
                  height: `${(Number(point.requests) * 100) / chartMax}%`,
                }" />
            </div>
          </div>
          <div v-if="points.length" class="chart-axis" aria-hidden="true">
            <span>{{ pointLabel(points[0]!) }}</span
            ><span>{{ pointLabel(points.at(-1)!) }}</span>
          </div>
          <figcaption class="settings-note">
            <template v-if="busiest"
              >Peak {{ pointLabel(busiest) }} UTC ·
              {{ busiest.requests.toLocaleString() }} requests. A dot marks a
              rate limit.</template
            >
            <template v-else>No requests counted in this period.</template>
          </figcaption>
        </figure>
        <details>
          <summary>Show request counts</summary>
          <table class="usage-table">
            <thead>
              <tr>
                <th scope="col">Start (UTC)</th>
                <th scope="col">Requests</th>
                <th scope="col">Rate limited</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="point in points"
                :key="point.start?.seconds.toString()">
                <td>{{ pointLabel(point) }}</td>
                <td class="num">{{ point.requests.toLocaleString() }}</td>
                <td class="num">{{ point.rateLimited.toLocaleString() }}</td>
              </tr>
            </tbody>
          </table>
        </details>
      </section>
      <section class="settings-panel" aria-labelledby="usage-sources">
        <h2 id="usage-sources">By source</h2>
        <p class="settings-note">The last 7 days</p>
        <p v-if="!sourceTotal" class="settings-note">
          No requests in the last 7 days.
        </p>
        <div
          v-for="source in usage.sources.filter(
            ({ requests }) => requests > 0n,
          )"
          :key="source.source"
          class="source-row">
          <div>
            <span>{{ sourceLabel(source.source) }}</span
            ><span class="num">{{ source.requests.toLocaleString() }}</span>
          </div>
          <progress
            :aria-label="`${sourceLabel(source.source)} share of requests`"
            :value="Number(source.requests)"
            :max="sourceTotal" />
        </div>
      </section>
      <section
        class="settings-panel settings-wide"
        aria-labelledby="recent-limits">
        <h2 id="recent-limits">Recent rate limits</h2>
        <p class="settings-note">
          Up to 50 events from the last 13 weeks. Times are in UTC.
        </p>
        <p v-if="!usage.limits.length" class="settings-note">
          No rate limits recorded.
        </p>
        <details
          v-for="limit in usage.limits"
          :key="limit.id"
          class="limit-row">
          <summary>
            <strong>{{ limitLabel(limit.kind) }}</strong> ·
            {{ utcDate(limit.startedAt) }} · {{ sourceLabel(limit.source) }}
            <code v-if="limit.endpoint">{{ limit.endpoint }}</code>
          </summary>
          <dl>
            <dt>Requests limited</dt>
            <dd class="num">{{ limit.count.toLocaleString() }}</dd>
            <template v-if="limit.gaveUp"
              ><dt>Retries exhausted</dt>
              <dd class="num">{{ limit.gaveUp.toLocaleString() }}</dd></template
            >
            <template v-if="limit.count > 1n && limit.lastAt"
              ><dt>Last attempt</dt>
              <dd>{{ utcDate(limit.lastAt) }}</dd></template
            >
            <template v-if="limit.until"
              ><dt>Blocked until</dt>
              <dd>{{ utcDate(limit.until) }}</dd></template
            >
            <template v-if="limit.retryAfter"
              ><dt>Retry-After</dt>
              <dd>
                <code>{{ limit.retryAfter }}</code>
              </dd></template
            >
            <template v-if="limit.body"
              ><dt>Spotify’s response</dt>
              <dd>
                <pre>{{ limit.body }}</pre>
              </dd></template
            >
          </dl>
        </details>
      </section>
    </template>
  </div>
</template>

<style scoped>
.usage-verdict {
  border-bottom: 0;
}
.usage-verdict p {
  margin-bottom: 0;
}
.usage-skeleton-note {
  margin-bottom: 0;
}
.usage-skeleton-label {
  width: 7rem;
  max-width: 100%;
  height: 12px;
  margin-block: 2px;
}
.usage-skeleton-value {
  width: 4rem;
  height: 24px;
  margin-top: 6px;
}
.usage-skeleton-range {
  width: min(100%, 15rem);
  height: 38px;
  border-radius: var(--radius);
}
.usage-skeleton-chart {
  height: 155px;
  margin-top: 20px;
  border-radius: var(--radius-s) var(--radius-s) 0 0;
}
.usage-skeleton-bar {
  height: 7px;
  margin-block: 8px 8px;
  border-radius: 999px;
}
.budget-numbers,
.source-row div,
.chart-axis,
.chart-head {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
}
.source-row {
  margin-bottom: 12px;
}
progress {
  display: block;
  width: 100%;
  height: 7px;
  margin-block: 4px 8px;
  border: 0;
  border-radius: 999px;
  overflow: hidden;
  background: var(--line);
  color: var(--tint);
  accent-color: var(--tint);
}
progress::-webkit-progress-bar {
  background: var(--line);
}
progress::-webkit-progress-value {
  background: var(--tint);
}
progress::-moz-progress-bar {
  background: var(--tint);
}
.request-chart {
  margin: 20px 0 0;
}
.bars {
  display: flex;
  gap: 2px;
  height: 155px;
  border-bottom: 1px solid var(--line);
  padding-top: 12px;
}
.bar-slot {
  display: flex;
  align-items: end;
  flex: 1;
  min-width: 0;
}
.quantity {
  position: relative;
  width: 100%;
  background: var(--tint);
  border-radius: 2px 2px 0 0;
}
.limited::before {
  content: "";
  position: absolute;
  width: 5px;
  height: 5px;
  border-radius: 50%;
  left: 50%;
  top: -8px;
  transform: translateX(-50%);
  background: var(--down);
}
.chart-axis {
  font-size: 12px;
  color: var(--muted);
  margin: 4px 0 8px;
}
summary {
  padding: 8px 0;
  cursor: pointer;
  overflow-wrap: anywhere;
}
.usage-table {
  width: 100%;
  margin-top: 8px;
  border-collapse: collapse;
}
.usage-table th,
.usage-table td {
  padding: 6px 4px;
  border-bottom: 1px solid var(--line);
  text-align: start;
}
.limit-row {
  border-bottom: 1px solid var(--line);
}
.limit-row dl {
  display: grid;
  grid-template-columns: minmax(0, 9rem) minmax(0, 1fr);
  gap: 6px;
  margin: 4px 0 14px;
}
.limit-row dt {
  color: var(--muted);
}
.limit-row dd {
  margin: 0;
  overflow-wrap: anywhere;
}
.limit-row pre {
  margin: 0;
  white-space: pre-wrap;
}
</style>
