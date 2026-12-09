<script setup lang="ts">
import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { useQuery } from "@tanstack/vue-query";
import { TabsContent, TabsList, TabsRoot, TabsTrigger } from "reka-ui";
import { computed, ref } from "vue";
import { useRoute } from "vue-router";

import ArtistBlacklistAction from "../catalog/ArtistBlacklistAction.vue";
import PageHero from "../components/PageHero.vue";
import { RankingMetric } from "../gen/yourspotify/v1/statistics_pb";
import { isSpotifyTrack, usePlaybackActions } from "../playback/actions";
import PlaybackFeedback from "../playback/PlaybackFeedback.vue";
import TrackActionMenu from "../playback/TrackActionMenu.vue";
import AlbumTracks from "./AlbumTracks.vue";
import { useEmptyPeriod } from "./emptyPeriod";
import ItemHistory from "./ItemHistory.vue";
import ItemPatternChart from "./ItemPatternChart.vue";
import {
  asListeningPeriod,
  catalog,
  dateLabel,
  formatDuration,
  formatPlays,
  keepSubject,
  metricValue,
  subjectKey,
  timeline,
  type Point,
} from "./model";
import { useStatistics } from "./queries";
import QueryState from "./QueryState.vue";
import RankRows from "./RankRows.vue";
import { useStatisticsLinks } from "./share";
import StatsPeriod from "./StatsPeriod.vue";
import StatsSection from "./StatsSection.vue";
import StatsSkeleton from "./StatsSkeleton.vue";
import StatStrip from "./StatStrip.vue";
import Timeline from "./Timeline.vue";

const route = useRoute();
const context = useStatistics("all", RankingMetric.LISTENS);
const { locale, query, zone, metric, changeMetric, shared } = context;
const { topLocation, itemLocation } = useStatisticsLinks();
const playback = usePlaybackActions(() => context.user.value);
const category = computed(
  () => catalog.find((item) => item.detail === route.params.item) ?? catalog[0],
);
const item = useQuery(
  computed(() => {
    const [start, end] = context.requestBounds.value;
    const { kind } = category.value;
    const id = String(route.params.id);
    // Another period of the same item keeps its page until the answer
    // arrives; another item always starts from placeholders.
    const subject = [...context.sessionScope.value, "item", kind, id];
    return {
      queryKey: [...context.sessionScope.value, "item", start, end, kind, id],
      enabled: context.enabled.value,
      staleTime: 0,
      meta: { subject: subjectKey(subject) },
      placeholderData: keepSubject(subject),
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
const { data, isPending, isError, error, refetch, isPlaceholderData } = item;
const result = computed(() => data.value?.item);
const notFound = computed(
  () => isError.value && ConnectError.from(error.value).code === Code.NotFound,
);
const historyLabel = computed(
  () => `${category.value.singular} listening history`,
);
const series = computed(() => timeline(data.value?.days ?? [], true));
const tabs = [
  { value: "months", label: "Months", title: "Monthly listening" },
  { value: "weekdays", label: "Weekdays", title: "Day of the week" },
  { value: "hours", label: "Hours", title: "Time of day" },
] as const;
const selectedTab = ref<(typeof tabs)[number]["value"]>("months");
const chartTitle = computed(
  () =>
    tabs.find((tab) => tab.value === selectedTab.value)?.title ?? tabs[0].title,
);
const hasPlays = computed(() => series.value.points.length > 0);
const emptyState = useEmptyPeriod(context);
const pattern = useQuery(
  computed(() => {
    const [start, end] = context.requestBounds.value;
    const { kind } = category.value;
    const id = String(route.params.id);
    const subject = [...context.sessionScope.value, "item-pattern", kind, id];
    return {
      queryKey: [
        ...context.sessionScope.value,
        "item-pattern",
        start,
        end,
        kind,
        id,
      ],
      meta: { subject: subjectKey(subject) },
      placeholderData: keepSubject(subject),
      enabled:
        context.enabled.value &&
        hasPlays.value &&
        selectedTab.value !== "months",
      staleTime: 30_000,
      queryFn: ({ signal }: { signal: AbortSignal }) =>
        context.request(
          signal,
          context.client.getItemListeningPattern(
            { period: asListeningPeriod(start, end), kind, id },
            { signal },
          ),
        ),
    };
  }),
);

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
    {
      label: "Plays",
      value: plays.toLocaleString(locale.value),
      note:
        category.value.detail === "artist" && data.value
          ? `${data.value.primaryPlays.toLocaleString(locale.value)} as main artist · ${data.value.featuredPlays.toLocaleString(locale.value)} featured`
          : undefined,
    },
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
      :class="{
        'stats-artist-hero': category.detail === 'artist',
        'stats-busy': isPlaceholderData,
      }"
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
        <template v-if="data?.artists.length">
          <template v-for="(artist, index) in data.artists" :key="index">
            <span v-if="index">, </span>
            <RouterLink
              class="stats-hero-link"
              :to="itemLocation(catalog[1], artist.id, query)"
              >{{ artist.name || artist.id }}</RouterLink
            >
          </template>
          <span> · </span>
        </template>
        <span v-else-if="result?.subtitle">{{ result.subtitle }} · </span>
        <template v-if="data?.album">
          <RouterLink
            class="stats-hero-link"
            :to="itemLocation(catalog[2], data.album.id, query)"
            >{{ data.album.name }}</RouterLink
          >
          <span> · </span>
        </template>
        <span v-if="data?.trackDurationMs"
          >{{ formatDuration(data.trackDurationMs, locale) }} ·
        </span>
        <span v-if="data?.genres.length">{{ data.genres.join(", ") }} · </span>
        <RouterLink class="stats-hero-link" :to="topLocation(category, query)"
          >Top {{ category.label.toLowerCase() }}</RouterLink
        >
      </template>
    </PageHero>
    <StatStrip
      v-if="result"
      :stats="strip"
      :locale="locale"
      :busy="isPlaceholderData" />
    <StatsSkeleton
      v-else-if="isPending"
      kind="strip"
      :count="5"
      :notes="category.detail === 'artist'" />
    <StatsSection :title="chartTitle" :busy="isPlaceholderData">
      <template v-if="result && hasPlays" #controls>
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
        :subject="historyLabel.toLowerCase()"
        :pending="isPending"
        :failed="isError && !notFound"
        :empty="!result"
        :empty-text="
          shared
            ? 'This item could not be found in the shared listening history.'
            : 'This item could not be found in your listening history.'
        "
        @retry="refetch()">
        <template #loading><StatsSkeleton kind="chart" notes /></template>
        <TabsRoot v-model="selectedTab" activation-mode="manual">
          <TabsList
            v-if="hasPlays || selectedTab !== 'months'"
            class="item-metric item-intervals"
            aria-label="Listening chart interval">
            <TabsTrigger
              v-for="tab in tabs"
              :key="tab.value"
              :value="tab.value">
              {{ tab.label }}
            </TabsTrigger>
          </TabsList>
          <TabsContent value="months">
            <QueryState
              :subject="historyLabel.toLowerCase()"
              :pending="!hasPlays && isPlaceholderData"
              :empty="!hasPlays"
              :empty-state="emptyState"
              :heading-level="3">
              <template #loading><StatsSkeleton kind="chart" notes /></template>
              <Timeline
                v-bind="series"
                :locale="locale"
                :metric="metric"
                bars />
            </QueryState>
          </TabsContent>
          <template v-for="tab in tabs" :key="tab.value">
            <TabsContent v-if="tab.value !== 'months'" :value="tab.value">
              <QueryState
                subject="listening patterns"
                :pending="hasPlays && pattern.isPending.value"
                :failed="hasPlays && pattern.isError.value"
                :empty="!hasPlays || !pattern.data.value?.item"
                @retry="pattern.refetch()">
                <template #loading>
                  <StatsSkeleton kind="pattern" />
                </template>
                <div
                  class="stats-busy"
                  :aria-busy="pattern.isPlaceholderData.value || undefined">
                  <ItemPatternChart
                    v-if="pattern.data.value?.item"
                    :pattern="pattern.data.value"
                    :category="tab.value"
                    :week-starts-on="context.weekStartsOn.value"
                    :locale="locale"
                    :metric="metric" />
                </div>
              </QueryState>
            </TabsContent>
          </template>
        </TabsRoot>
      </QueryState>
    </StatsSection>
    <AlbumTracks
      v-if="result && category.detail === 'album'"
      :id="result.id"
      :context="context"
      :query="query"
      :playback="playback"
      @refreshed="refetch()" />
    <StatsSection
      v-if="isPending && category.detail !== 'song'"
      title="Most played songs"
      class="stats-related">
      <StatsSkeleton kind="rows" />
    </StatsSection>
    <StatsSection
      v-else-if="
        result && (category.detail !== 'song' || data?.relatedTracks.length)
      "
      title="Most played songs"
      class="stats-related"
      :busy="isPlaceholderData">
      <RankRows
        :query="query"
        v-if="data?.relatedTracks.length"
        :items="data.relatedTracks"
        :catalog="catalog[0]"
        :locale="locale"
        :playback="playback">
        <template v-if="playback.enabled.value" #actions="{ item: track }">
          <TrackActionMenu
            v-if="isSpotifyTrack(track.id)"
            :name="track.name || 'Unknown track'"
            :playing="playback.playing.value"
            @action="
              (action, opener) => playback.run(action, [track.id], opener)
            " />
        </template>
      </RankRows>
      <p v-else class="stats-message">No related songs in this period.</p>
    </StatsSection>
    <StatsSection
      v-if="data?.relatedAlbums.length"
      title="Albums"
      class="stats-detail-section"
      :busy="isPlaceholderData">
      <RankRows
        :query="query"
        :items="data.relatedAlbums"
        :catalog="catalog[2]"
        :locale="locale" />
    </StatsSection>
    <StatsSection
      v-if="data?.elsewhere.length"
      title="Played from other releases"
      class="stats-detail-section"
      :busy="isPlaceholderData">
      <ul class="item-detail-list" role="list">
        <li
          v-for="row in data.elsewhere"
          :key="`${row.track?.id}:${row.album?.id}`">
          <div>
            <RouterLink
              v-if="row.track"
              :to="itemLocation(catalog[0], row.track.id, query)"
              >{{ row.track.name }}</RouterLink
            >
            <small v-if="row.album">
              <RouterLink :to="itemLocation(catalog[2], row.album.id, query)">{{
                row.album.name
              }}</RouterLink>
              <template v-if="row.onlyElsewhere">
                · Only played on another release</template
              >
            </small>
          </div>
          <span class="num">{{
            formatPlays(row.track?.total?.listens ?? 0n, locale)
          }}</span>
        </li>
      </ul>
    </StatsSection>
    <StatsSection
      v-if="data?.rank"
      :title="`Around it in your top ${category.label.toLowerCase()}`"
      class="stats-detail-section"
      :busy="isPlaceholderData">
      <template #controls>
        <span class="num"
          >#{{ data.rank.position.toLocaleString(locale) }} of
          {{ data.rank.population.toLocaleString(locale) }}</span
        >
      </template>
      <ol class="item-detail-list" role="list">
        <li
          v-for="neighbor in data.rank.neighbors"
          :key="neighbor.position.toString()"
          :aria-current="neighbor.id === result?.id ? 'true' : undefined">
          <div>
            <span class="num"
              >#{{ neighbor.position.toLocaleString(locale) }}
            </span>
            <RouterLink
              v-if="neighbor.id && neighbor.id !== result?.id"
              :to="itemLocation(category, neighbor.id, query)"
              >{{ neighbor.name || neighbor.id }}</RouterLink
            >
            <strong v-else>{{ neighbor.name || "Uncredited" }}</strong>
          </div>
          <span class="num">{{ formatPlays(neighbor.listens, locale) }}</span>
        </li>
      </ol>
    </StatsSection>
    <ItemHistory
      v-if="result && !shared"
      :key="`${category.detail}:${result.id}`"
      :id="result.id"
      :category="category"
      :context="context"
      :recent="data?.recentPlays ?? []"
      :query="query" />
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

.item-metric button[aria-pressed="true"],
.item-intervals button[data-state="active"] {
  background: var(--surface);
  color: var(--text);
}

.item-intervals {
  flex-wrap: wrap;
  margin-block-end: 10px;
}

.stats-related {
  border-block-start: 1px solid var(--line);
}

.stats-detail-section {
  border-block-start: 1px solid var(--line);
}
.item-detail-list {
  list-style: none;
  padding: 0;
  margin: 0;
}
.item-detail-list li {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: 12px;
  padding: 10px 0;
  border-bottom: 1px solid var(--line);
  overflow-wrap: anywhere;
}
.item-detail-list small {
  display: block;
  color: var(--muted);
}
</style>
