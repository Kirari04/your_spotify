<script setup lang="ts">
import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { useQuery } from "@tanstack/vue-query";
import { computed } from "vue";
import { useRoute } from "vue-router";

import ArtistBlacklistAction from "../catalog/ArtistBlacklistAction.vue";
import PageHero from "../components/PageHero.vue";
import { RankingMetric } from "../gen/yourspotify/v1/statistics_pb";
import { isSpotifyTrack, usePlaybackActions } from "../playback/actions";
import PlaybackFeedback from "../playback/PlaybackFeedback.vue";
import TrackActionMenu from "../playback/TrackActionMenu.vue";
import {
  asListeningPeriod,
  catalog,
  dateLabel,
  formatDuration,
  formatPlays,
  metricValue,
  timeline,
  type Point,
} from "./model";
import { useStatistics } from "./queries";
import QueryState from "./QueryState.vue";
import RankRows from "./RankRows.vue";
import { useStatisticsLinks } from "./share";
import StatsPeriod from "./StatsPeriod.vue";
import StatsSection from "./StatsSection.vue";
import StatStrip from "./StatStrip.vue";
import Timeline from "./Timeline.vue";

const route = useRoute();
const context = useStatistics("all", RankingMetric.LISTENS);
const { locale, query, zone, metric, changeMetric, shared } = context;
const { topLocation } = useStatisticsLinks();
const playback = usePlaybackActions(() => context.user.value);
const category = computed(
  () => catalog.find((item) => item.detail === route.params.item) ?? catalog[0],
);
const item = useQuery(
  computed(() => {
    const [start, end] = context.requestBounds.value;
    const { kind } = category.value;
    const id = String(route.params.id);
    return {
      queryKey: [...context.sessionScope.value, "item", start, end, kind, id],
      enabled: context.enabled.value,
      staleTime: 0,
      queryFn: ({ signal }: { signal: AbortSignal }) =>
        context.request(
          signal,
          context.client.getItem(
            { period: asListeningPeriod(start, end), kind, id },
            { signal },
          ),
        ),
    };
  }),
);
const { data, isPending, isError, error, refetch } = item;
const result = computed(() => data.value?.item);
const notFound = computed(
  () => isError.value && ConnectError.from(error.value).code === Code.NotFound,
);
const monthLabel = computed(
  () => `${category.value.singular} listening history`,
);
const series = computed(() => timeline(data.value?.days ?? [], true));

function formatDate(value?: Timestamp) {
  return value
    ? new Intl.DateTimeFormat(locale.value, {
        dateStyle: "medium",
        timeZone: zone.value,
      }).format(timestampDate(value))
    : "—";
}

const strip = computed(() => {
  const best = series.value.points.reduce<Point | undefined>(
    (top, point) =>
      !top || metricValue(point, metric.value) > metricValue(top, metric.value)
        ? point
        : top,
    undefined,
  );
  const plays = result.value?.total?.listens ?? 0n;
  const ms = result.value?.total?.durationMs ?? 0n;
  return [
    { label: "Plays", value: plays.toLocaleString(locale.value) },
    { label: "Time listened", value: formatDuration(ms, locale.value) },
    { label: "First play", value: formatDate(data.value?.firstPlayedAt) },
    { label: "Last play", value: formatDate(data.value?.lastPlayedAt) },
    {
      label: "Best month",
      value: best
        ? dateLabel(best.date, series.value.bucket, locale.value)
        : "—",
      note:
        best &&
        (metric.value === RankingMetric.DURATION
          ? formatDuration(best.durationMs, locale.value)
          : formatPlays(best.listens, locale.value)),
    },
  ];
});
</script>

<template>
  <div class="stats-page">
    <PageHero
      :title="category.singular"
      :class="{ 'stats-artist-hero': category.detail === 'artist' }"
      :cover="result?.imageUrl"
      :name="result?.name"
      :loading="isPending">
      <template #controls>
        <div class="item-actions">
          <StatsPeriod :context="context" />
          <ArtistBlacklistAction
            v-if="result && category.detail === 'artist' && context.user.value"
            :id="result.id"
            :name="result.name" />
          <TrackActionMenu
            v-if="
              playback.enabled.value &&
              category.detail === 'song' &&
              result &&
              isSpotifyTrack(result.id)
            "
            :name="result.name || 'Unknown track'"
            :playing="playback.playing.value"
            @action="
              (action, opener) =>
                result && playback.run(action, [result.id], opener)
            " />
        </div>
      </template>
      <template #meta>
        <span v-if="result?.subtitle">{{ result.subtitle }} · </span>
        <RouterLink class="stats-hero-link" :to="topLocation(category, query)"
          >Top {{ category.label.toLowerCase() }}</RouterLink
        >
      </template>
    </PageHero>
    <StatStrip v-if="result" :stats="strip" :locale="locale" />
    <StatsSection title="Monthly listening">
      <template v-if="result && series.points.length" #controls>
        <div class="item-metric" role="group" aria-label="Timeline metric">
          <button
            type="button"
            :aria-pressed="metric === RankingMetric.LISTENS"
            @click="changeMetric(RankingMetric.LISTENS)">
            Plays
          </button>
          <button
            type="button"
            :aria-pressed="metric === RankingMetric.DURATION"
            @click="changeMetric(RankingMetric.DURATION)">
            Time
          </button>
        </div>
      </template>
      <QueryState
        :subject="monthLabel.toLowerCase()"
        :pending="isPending"
        :failed="isError && !notFound"
        :empty="!result"
        :empty-text="
          shared
            ? 'This item could not be found in the shared listening history.'
            : 'This item could not be found in your listening history.'
        "
        @retry="refetch()">
        <Timeline v-bind="series" :locale="locale" :metric="metric" bars />
      </QueryState>
    </StatsSection>
    <StatsSection
      v-if="
        result && (category.detail !== 'song' || data?.relatedTracks.length)
      "
      title="Most played songs"
      class="stats-related">
      <RankRows
        :query="query"
        v-if="data?.relatedTracks.length"
        :items="data.relatedTracks"
        :catalog="catalog[0]"
        :locale="locale" />
      <p v-else class="stats-message">No related songs in this period.</p>
    </StatsSection>
    <PlaybackFeedback :actions="playback" />
  </div>
</template>

<style scoped>
.item-actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  align-items: center;
  gap: 8px;
}

.item-metric {
  display: flex;
  gap: 4px;
}

.item-metric button {
  padding: 5px 10px;
  border: 0;
  border-radius: var(--radius-s);
  background: transparent;
  cursor: pointer;
  color: var(--muted);
}

.item-metric button[aria-pressed="true"] {
  background: var(--surface);
  color: var(--text);
}

.stats-related {
  border-block-start: 1px solid var(--line);
}
</style>
