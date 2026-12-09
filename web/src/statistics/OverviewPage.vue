<script setup lang="ts">
import { TZDate } from "@date-fns/tz";
import { computed } from "vue";

import PageHero from "../components/PageHero.vue";
import { RankingMetric } from "../gen/yourspotify/v1/statistics_pb";
import { dayOf } from "../history/period";
import { isSpotifyTrack, usePlaybackActions } from "../playback/actions";
import PlaybackFeedback from "../playback/PlaybackFeedback.vue";
import TrackActionMenu from "../playback/TrackActionMenu.vue";
import { useEmptyPeriod } from "./emptyPeriod";
import ListeningHeatmap from "./ListeningHeatmap.vue";
import {
  catalog,
  formatDuration,
  formatPlays,
  hourlyPoints,
  timeline,
  windowHours,
} from "./model";
import { useOverview, useStatistics, useTop } from "./queries";
import QueryState from "./QueryState.vue";
import RankRows from "./RankRows.vue";
import { useStatisticsLinks } from "./share";
import StatsPeriod from "./StatsPeriod.vue";
import StatsSection from "./StatsSection.vue";
import StatsSkeleton from "./StatsSkeleton.vue";
import StatStrip from "./StatStrip.vue";
import Timeline from "./Timeline.vue";

const context = useStatistics("30d", RankingMetric.LISTENS, true);
const { locale, query, bounds, now, zone, weekStartsOn, shared } = context;
const { topLocation, itemLocation } = useStatisticsLinks();
const playback = usePlaybackActions(() => context.user.value);
const [song, artist] = catalog;
const overview = useOverview(context);
const previous = useOverview(context, true);
const summaryLimit = () => context.topItems.value || 5;
const artists = useTop(context, () => artist, summaryLimit);
const songs = useTop(context, () => song, summaryLimit);
const lead = computed(() => artists.data.value?.items[0]);
const listens = computed(() => overview.data.value?.total?.listens ?? 0n);
const emptyState = useEmptyPeriod(context);
const empty = computed(() => overview.isSuccess.value && listens.value === 0n);
const leadShare = computed(() =>
  listens.value > 0n && lead.value?.total
    ? (Number(lead.value.total.listens) / Number(listens.value)).toLocaleString(
        locale.value,
        { style: "percent", maximumFractionDigits: 1 },
      )
    : undefined,
);

// Compare only figures that belong together: while one side still shows
// the earlier period, the change is left out instead of mixing periods.
const matched = computed(
  () => overview.isPlaceholderData.value === previous.isPlaceholderData.value,
);
const hasPrevious = computed(() => context.lastBounds.value[0] !== undefined);
const strip = computed(() => {
  const data = overview.data.value;
  if (!data) return [];
  const last = previous.data.value;
  const stat = (
    label: string,
    value: bigint,
    before?: bigint,
    format = (n: bigint) => n.toLocaleString(locale.value),
  ) => {
    const delta =
      matched.value && before !== undefined && before > 0n
        ? Number(value - before) / Number(before)
        : undefined;
    return {
      label,
      value: format(value),
      delta,
      note:
        delta === undefined && !(previous.isFetching.value && before)
          ? undefined
          : "vs previous period",
    };
  };
  return [
    stat("Plays", listens.value, last?.total?.listens),
    stat(
      "Time listened",
      data.total?.durationMs ?? 0n,
      last?.total?.durationMs,
      (value) => formatDuration(value, locale.value),
    ),
    stat("Artists", data.distinctArtists, last?.distinctArtists),
    stat("Songs", data.distinctTracks, last?.distinctTracks),
  ];
});

const series = computed(() => {
  const data = overview.data.value;
  const period = bounds.value;
  if (!period) return timeline(data?.days ?? [], false);
  // The last 24 hours, stepped back or not, run across two dates in hours.
  const selected = context.period.value;
  if (selected.kind === "rolling" && selected.span === "24h") {
    const points = data?.days.length
      ? windowHours(period.start, period.end, zone.value, data.heatmap)
      : [];
    return { bucket: "hour" as const, points };
  }
  const first = dayOf(period.start);
  const end = new TZDate(+period.end - 1, zone.value);
  const latest = new TZDate(Math.min(+end, +now.value), zone.value);
  if (data?.days.some((day) => day.date === first) && first === dayOf(end)) {
    const points = hourlyPoints(first, data.heatmap, latest.getHours());
    if (points.length) return { bucket: "hour" as const, points };
  }
  return timeline(data?.days ?? [], false, first, dayOf(latest));
});
</script>

<template>
  <div class="stats-page">
    <PageHero
      class="stats-artist-hero"
      :class="{ 'stats-busy': artists.isPlaceholderData.value }"
      title="Overview"
      :name="lead?.name"
      :cover="lead?.imageUrl"
      :loading="artists.isPending.value">
      <template #controls><StatsPeriod :context="context" /></template>
      <template v-if="lead" #meta>
        <RouterLink
          v-if="lead.id"
          class="stats-hero-link"
          :aria-label="`${shared ? 'Top artist' : 'Your top artist'}: ${lead.name}`"
          :to="itemLocation(artist, lead.id, query)"
          >{{ shared ? "Top artist" : "Your top artist" }}</RouterLink
        >
        ·
        <span class="num">{{
          formatPlays(lead.total?.listens ?? 0n, locale)
        }}</span>
        <template v-if="leadShare">
          · {{ leadShare }} of {{ shared ? "plays" : "your plays" }}
        </template>
      </template>
    </PageHero>

    <StatStrip
      v-if="overview.data.value"
      :stats="strip"
      :locale="locale"
      :busy="
        overview.isPlaceholderData.value || previous.isPlaceholderData.value
      " />
    <StatsSkeleton
      v-else-if="overview.isPending.value"
      kind="strip"
      :count="4"
      :notes="hasPrevious" />

    <QueryState
      subject="listening activity"
      :pending="empty && overview.isPlaceholderData.value"
      :waiting="overview.isPending.value"
      :empty="empty"
      :empty-state="emptyState">
      <template #loading>
        <div class="stats-section"><StatsSkeleton kind="chart" notes /></div>
      </template>
      <div class="stats-columns">
        <StatsSection
          title="Listening over time"
          :busy="overview.isPlaceholderData.value">
          <QueryState
            subject="listening activity"
            :pending="overview.isPending.value"
            :failed="overview.isError.value"
            @retry="overview.refetch()">
            <template #loading><StatsSkeleton kind="chart" notes /></template>
            <Timeline
              v-bind="series"
              :locale="locale"
              :bars="series.bucket === 'hour'"
              :metric="RankingMetric.DURATION" />
          </QueryState>
        </StatsSection>
        <StatsSection
          title="Top songs"
          :link="topLocation(song, query)"
          link-label="All songs"
          :busy="songs.isPlaceholderData.value">
          <QueryState
            subject="top songs"
            :pending="songs.isPending.value"
            :failed="songs.isError.value"
            :empty="!songs.data.value?.items.length"
            @retry="songs.refetch()">
            <template #loading>
              <StatsSkeleton kind="rows" :count="summaryLimit()" />
            </template>
            <RankRows
              :query="query"
              :items="songs.data.value?.items ?? []"
              :catalog="song"
              :locale="locale"
              :playback="playback">
              <template v-if="playback.enabled.value" #actions="{ item }">
                <TrackActionMenu
                  v-if="isSpotifyTrack(item.id)"
                  :name="item.name || 'Unknown track'"
                  :playing="playback.playing.value"
                  @action="
                    (action, opener) => playback.run(action, [item.id], opener)
                  " />
              </template>
            </RankRows>
          </QueryState>
        </StatsSection>
        <StatsSection
          :title="shared ? 'Listening habits' : 'When you listen'"
          :busy="overview.isPlaceholderData.value">
          <QueryState
            subject="listening activity"
            :pending="overview.isPending.value"
            :failed="overview.isError.value"
            @retry="overview.refetch()">
            <template #loading><StatsSkeleton kind="heatmap" /></template>
            <ListeningHeatmap
              :hours="overview.data.value?.heatmap ?? []"
              :locale="locale"
              :week-starts-on="weekStartsOn" />
          </QueryState>
        </StatsSection>
        <StatsSection
          title="Top artists"
          :link="topLocation(artist, query)"
          link-label="All artists"
          :busy="artists.isPlaceholderData.value">
          <QueryState
            subject="top artists"
            :pending="artists.isPending.value"
            :failed="artists.isError.value"
            :empty="!artists.data.value?.items.length"
            @retry="artists.refetch()">
            <template #loading>
              <StatsSkeleton kind="rows" :count="summaryLimit()" round />
            </template>
            <RankRows
              :query="query"
              :items="artists.data.value?.items ?? []"
              :catalog="artist"
              :locale="locale" />
          </QueryState>
        </StatsSection>
      </div>
    </QueryState>
    <PlaybackFeedback :actions="playback" />
  </div>
</template>
