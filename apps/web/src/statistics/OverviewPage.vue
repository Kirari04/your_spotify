<script setup lang="ts">
import { TZDate } from "@date-fns/tz";
import { computed } from "vue";

import PageHero from "../components/PageHero.vue";
import { RankingMetric } from "../gen/yourspotify/v1/statistics_pb";
import { dayOf } from "../history/period";
import ListeningHeatmap from "./ListeningHeatmap.vue";
import {
  catalog,
  formatDuration,
  formatPlays,
  hourlyPoints,
  timeline,
} from "./model";
import { useOverview, useStatistics, useTop } from "./queries";
import QueryState from "./QueryState.vue";
import RankRows from "./RankRows.vue";
import { useStatisticsLinks } from "./share";
import StatsPeriod from "./StatsPeriod.vue";
import StatsSection from "./StatsSection.vue";
import StatStrip from "./StatStrip.vue";
import Timeline from "./Timeline.vue";

const context = useStatistics("month", RankingMetric.LISTENS, true);
const { locale, query, bounds, now, zone, weekStartsOn, shared } = context;
const { topLocation, itemLocation } = useStatisticsLinks();
const [song, artist] = catalog;
const overview = useOverview(context);
const previous = useOverview(context, true);
const summaryLimit = () => context.topItems.value || 5;
const artists = useTop(context, () => artist, summaryLimit);
const songs = useTop(context, () => song, summaryLimit);
const lead = computed(() => artists.data.value?.items[0]);
const listens = computed(() => overview.data.value?.total?.listens ?? 0n);
const leadShare = computed(() =>
  listens.value > 0n && lead.value?.total
    ? (Number(lead.value.total.listens) / Number(listens.value)).toLocaleString(
        locale.value,
        { style: "percent", maximumFractionDigits: 1 },
      )
    : undefined,
);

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
      before !== undefined && before > 0n
        ? Number(value - before) / Number(before)
        : undefined;
    return {
      label,
      value: format(value),
      delta,
      note: delta === undefined ? undefined : "vs previous period",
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
      title="Overview"
      :name="lead?.name"
      :cover="lead?.imageUrl"
      :loading="artists.isPending.value"
      :empty="
        artists.isSuccess.value ? 'Nothing played in this period' : undefined
      ">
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

    <StatStrip v-if="overview.data.value" :stats="strip" :locale="locale" />

    <div class="stats-columns">
      <StatsSection title="Listening over time">
        <QueryState
          subject="listening activity"
          :pending="overview.isPending.value"
          :failed="overview.isError.value"
          @retry="overview.refetch()">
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
        link-label="All songs">
        <QueryState
          subject="top songs"
          :pending="songs.isPending.value"
          :failed="songs.isError.value"
          :empty="!songs.data.value?.items.length"
          @retry="songs.refetch()">
          <RankRows
            :query="query"
            :items="songs.data.value?.items ?? []"
            :catalog="song"
            :locale="locale" />
        </QueryState>
      </StatsSection>
      <StatsSection :title="shared ? 'Listening habits' : 'When you listen'">
        <QueryState
          subject="listening activity"
          :pending="overview.isPending.value"
          :failed="overview.isError.value"
          @retry="overview.refetch()">
          <ListeningHeatmap
            :hours="overview.data.value?.heatmap ?? []"
            :locale="locale"
            :week-starts-on="weekStartsOn" />
        </QueryState>
      </StatsSection>
      <StatsSection
        title="Top artists"
        :link="topLocation(artist, query)"
        link-label="All artists">
        <QueryState
          subject="top artists"
          :pending="artists.isPending.value"
          :failed="artists.isError.value"
          :empty="!artists.data.value?.items.length"
          @retry="artists.refetch()">
          <RankRows
            :query="query"
            :items="artists.data.value?.items ?? []"
            :catalog="artist"
            :locale="locale" />
        </QueryState>
      </StatsSection>
    </div>
  </div>
</template>
