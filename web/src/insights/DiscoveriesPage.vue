<script setup lang="ts">
import { computed } from "vue";
import { useRoute } from "vue-router";

import PageHero from "../components/PageHero.vue";
import { usePlaybackActions } from "../playback/actions";
import PlaybackFeedback from "../playback/PlaybackFeedback.vue";
import PlaylistAction from "../playback/PlaylistAction.vue";
import { useEmptyPeriod } from "../statistics/emptyPeriod";
import {
  catalog,
  dateLabel,
  formatPlays,
  itemLocation,
} from "../statistics/model";
import QueryState from "../statistics/QueryState.vue";
import RankRows from "../statistics/RankRows.vue";
import StatsPeriod from "../statistics/StatsPeriod.vue";
import StatStrip from "../statistics/StatStrip.vue";
import InsightChart from "./InsightChart.vue";
import InsightSection from "./InsightSection.vue";
import InsightSelect from "./InsightSelect.vue";
import InsightSkeleton from "./InsightSkeleton.vue";
import InsightSkeletonSection from "./InsightSkeletonSection.vue";
import { discoveryRows, localDate, percent } from "./model";
import PhaseRows from "./PhaseRows.vue";
import {
  insightBucket,
  insightsClient,
  useInsights,
  usePeriodInsight,
  useSelector,
} from "./queries";

import "./styles.css";

const route = useRoute();
const context = useInsights();
const emptyState = useEmptyPeriod(context);
const { locale, zone, query, user } = context;
const playback = usePlaybackActions(() => user.value);
const { data, isPending, isError, isPlaceholderData, refetch } =
  usePeriodInsight(context, "discoveries", (input, signal) =>
    insightsClient.getDiscoveries(input, { signal }),
  );
const summary = computed(() => data.value?.discoveries);
const bucket = computed(() =>
  insightBucket(data.value?.trendStep, context.bucket.value),
);
const list = computed(() => route.params.list);
const songTab = useSelector(
  () => (list.value === "new-songs" ? "tab" : "songs"),
  ["new", "known"] as const,
  "new",
);
const phaseTab = useSelector(
  () => (list.value === "hooked" ? "tab" : "hooked"),
  ["songs", "artists"] as const,
  "songs",
);
const titles = {
  "new-artists": "New artists",
  "new-songs": "New songs",
  comebacks: "Back after a break",
  hooked: "Hooked",
} as const;
const title = computed(
  () => titles[list.value as keyof typeof titles] ?? "Discoveries",
);
const lead = computed(() => summary.value?.newArtistsRanked[0]);
const artists = computed(() =>
  discoveryRows(
    summary.value?.newArtistsRanked ?? [],
    zone.value,
    locale.value,
  ),
);
const songs = computed(() =>
  discoveryRows(
    songTab.value === "new"
      ? (summary.value?.newArtistTracks ?? [])
      : (summary.value?.knownArtistTracks ?? []),
    zone.value,
    locale.value,
  ),
);
const comebacks = computed(() =>
  discoveryRows(summary.value?.artistComebacks ?? [], zone.value, locale.value),
);
const sticking = computed(() =>
  discoveryRows(summary.value?.stickingArtists ?? [], zone.value, locale.value),
);
const keptSongs = computed(() =>
  discoveryRows(summary.value?.keptTracks ?? [], zone.value, locale.value),
);
const keptArtists = computed(() =>
  discoveryRows(summary.value?.keptArtists ?? [], zone.value, locale.value),
);
const phases = computed(
  () =>
    (phaseTab.value === "songs"
      ? data.value?.trackPhases
      : data.value?.artistPhases) ?? [],
);
const steps = computed(() => summary.value?.steps ?? []);
const stats = computed(() => {
  const row = summary.value;
  if (!row) return [];
  return [
    {
      label: "New artists",
      value: row.newArtists.toLocaleString(locale.value),
      note: "Heard for the first time",
    },
    {
      label: "New songs",
      value: row.newTracks.toLocaleString(locale.value),
      note: `${row.newTracksByKnownArtists.toLocaleString(locale.value)} by artists you knew`,
    },
    {
      label: "Plays of new songs",
      value: percent(row.newTrackListens, row.listens, locale.value),
      note: `${formatPlays(row.newTrackListens, locale.value)} in this period`,
    },
  ];
});
const limit = computed(() =>
  list.value ? undefined : context.topItems.value || 10,
);
// Never build a playlist from an answer that is about to be replaced.
const skeletonRows = computed(() => (list.value ? 15 : limit.value));
const listLocation = (section: string, tab?: string) => ({
  name: "discoveries-list",
  params: { list: section },
  query: { ...query.value, tab },
});
</script>

<template>
  <div class="insight-page stats-page">
    <PageHero
      :title="title"
      :name="
        !list
          ? (summary?.listens && lead?.item?.name) ||
            'Your listening discoveries'
          : undefined
      "
      :cover="!list ? lead?.item?.imageUrl : undefined"
      :loading="isPending"
      class="stats-artist-hero">
      <template #controls><StatsPeriod :context="context" /></template>
      <template #meta>
        <template v-if="lead?.item?.id">
          <RouterLink :to="itemLocation(catalog[1], lead.item.id, query)"
            >Your top discovery</RouterLink
          >
          · {{ formatPlays(lead.item.total?.listens ?? 0n, locale)
          }}<span v-if="lead.firstPlayedAt">
            · First heard
            {{ localDate(lead.firstPlayedAt, zone, locale) }}</span
          >
        </template>
        <template v-else-if="summary?.listens"
          >No new artist discoveries in this period.</template
        >
        <template v-else>New artists and songs you found.</template>
      </template>
    </PageHero>
    <RouterLink
      v-if="list"
      class="insight-back"
      :to="{ name: 'discoveries', query }"
      >Back to Discoveries</RouterLink
    >
    <QueryState
      subject="listening discoveries"
      :pending="isPending || (isPlaceholderData && !summary?.listens)"
      :failed="isError"
      :empty="!summary?.listens"
      :empty-state="emptyState"
      @retry="refetch">
      <template #loading>
        <div class="insight-skeleton">
          <InsightSkeleton v-if="!list" kind="strip" :count="3" />
          <div :class="{ 'insight-columns': !list }">
            <InsightSkeletonSection
              v-if="!list || list === 'new-artists'"
              title="New artists"
              :controls="list ? 0 : 1">
              <InsightSkeleton kind="rows" :count="skeletonRows" round />
            </InsightSkeletonSection>
            <InsightSkeletonSection
              v-if="!list || list === 'new-songs'"
              title="New songs"
              :controls="2">
              <InsightSkeleton kind="rows" :count="skeletonRows" />
            </InsightSkeletonSection>
          </div>
          <div :class="{ 'insight-columns': !list }">
            <InsightSkeletonSection
              v-if="!list || list === 'hooked'"
              title="Hooked"
              :controls="2">
              <InsightSkeleton kind="note" />
              <InsightSkeleton kind="list" :count="skeletonRows" />
            </InsightSkeletonSection>
            <InsightSkeletonSection
              v-if="!list || list === 'comebacks'"
              title="Back after a break"
              :controls="list ? 0 : 1">
              <InsightSkeleton kind="rows" :count="skeletonRows" round />
            </InsightSkeletonSection>
          </div>
          <template v-if="!list">
            <div class="insight-columns">
              <InsightSkeletonSection title="Did they stick?">
                <InsightSkeleton kind="chart" :count="1" />
                <InsightSkeleton kind="rows" :count="3" round />
              </InsightSkeletonSection>
              <InsightSkeletonSection title="Exploring over time">
                <InsightSkeleton kind="chart" :count="1" />
              </InsightSkeletonSection>
            </div>
            <div class="insight-columns">
              <InsightSkeletonSection title="Artists you kept playing">
                <InsightSkeleton kind="rows" round />
              </InsightSkeletonSection>
              <InsightSkeletonSection
                title="Songs you kept playing"
                :controls="1">
                <InsightSkeleton kind="rows" />
              </InsightSkeletonSection>
            </div>
          </template>
        </div>
      </template>
      <div
        class="insight-body"
        :class="{ 'insight-stale': isPlaceholderData }"
        :aria-busy="isPlaceholderData || undefined">
        <StatStrip v-if="!list" :stats="stats" :locale="locale" />
        <div :class="{ 'insight-columns': !list }">
          <InsightSection
            v-if="!list || list === 'new-artists'"
            title="New artists"
            :link="
              !list && artists.length >= 10
                ? listLocation('new-artists')
                : undefined
            "
            link-label="See all new artists">
            <RankRows
              :playback="playback"
              v-if="artists.length"
              :items="artists.slice(0, limit)"
              :catalog="catalog[1]"
              :query="query"
              :locale="locale" />
            <p v-else class="stats-message">
              You heard no new artists in this period.
            </p>
          </InsightSection>
          <InsightSection
            v-if="!list || list === 'new-songs'"
            title="New songs"
            :link="
              !list && songs.length >= 10
                ? listLocation('new-songs', songTab)
                : undefined
            "
            link-label="See all new songs">
            <template #controls>
              <PlaylistAction
                :user="user"
                :pending="isPlaceholderData"
                :track-ids="songs.slice(0, limit).map(({ id }) => id)"
                label="Create playlist from new songs" />
              <InsightSelect
                v-model="songTab"
                label="New songs by"
                :options="[
                  { value: 'new', label: 'By new artists' },
                  { value: 'known', label: 'By known artists' },
                ]" />
            </template>
            <RankRows
              :playback="playback"
              v-if="songs.length"
              :items="songs.slice(0, limit)"
              :catalog="catalog[0]"
              :query="query"
              :locale="locale" />
            <p v-else class="stats-message">
              No new songs by {{ songTab === "new" ? "new" : "known" }} artists
              in this period.
            </p>
          </InsightSection>
        </div>
        <div :class="{ 'insight-columns': !list }">
          <InsightSection
            v-if="!list || list === 'hooked'"
            title="Hooked"
            :link="
              !list && phases.length >= 10
                ? listLocation('hooked', phaseTab)
                : undefined
            "
            link-label="See all listening phases">
            <template #controls>
              <PlaylistAction
                v-if="phaseTab === 'songs'"
                :user="user"
                :pending="isPlaceholderData"
                :track-ids="
                  phases.slice(0, limit).map(({ item }) => item?.id ?? '')
                "
                label="Create playlist from hooked songs" />
              <InsightSelect
                v-model="phaseTab"
                label="Hooked catalog"
                :options="[
                  { value: 'songs', label: 'Songs' },
                  { value: 'artists', label: 'Artists' },
                ]" />
            </template>
            <p
              v-if="data?.hooks?.hooks && phaseTab === 'songs'"
              class="insight-note">
              {{ data.hooks.hooks.toLocaleString(locale) }} hooks ·
              {{ data.hooks.comebacks.toLocaleString(locale) }} comebacks ·
              {{ data.hooks.clickedLate.toLocaleString(locale) }} clicked late
            </p>
            <PhaseRows
              :phases="phases.slice(0, limit)"
              :kind="catalog[phaseTab === 'songs' ? 0 : 1]"
              :query="query"
              :locale="locale"
              :empty="`No ${phaseTab} reached a listening phase in this period.`" />
          </InsightSection>
          <InsightSection
            v-if="!list || list === 'comebacks'"
            title="Back after a break"
            :link="
              !list && comebacks.length >= 10
                ? listLocation('comebacks')
                : undefined
            "
            link-label="See all comebacks">
            <RankRows
              :playback="playback"
              v-if="comebacks.length"
              :items="comebacks.slice(0, limit)"
              :catalog="catalog[1]"
              :query="query"
              :locale="locale" />
            <p v-else class="stats-message">
              No artists returned after a long break in this period.
            </p>
          </InsightSection>
        </div>
        <template v-if="!list && summary">
          <div class="insight-columns">
            <InsightSection title="Did they stick?">
              <template v-if="summary.newArtists">
                <InsightChart
                  :labels="['Stuck', 'Faded', 'Too early to tell']"
                  :series="[
                    {
                      label: 'Artists',
                      values: [
                        summary.stuckArtists,
                        summary.fadedArtists,
                        summary.earlyArtists,
                      ],
                    },
                  ]"
                  :locale="locale" />
                <RankRows
                  :playback="playback"
                  v-if="sticking.length"
                  :items="sticking"
                  :catalog="catalog[1]"
                  :query="query"
                  :locale="locale" />
                <p v-else class="insight-note">
                  No new artists have plays three months or more after discovery
                  yet.
                </p>
              </template>
              <p v-else class="stats-message">
                No new artists to follow in this period.
              </p>
            </InsightSection>
            <InsightSection title="Exploring over time">
              <InsightChart
                :labels="
                  steps.map(({ date }) => dateLabel(date, bucket, locale))
                "
                :series="[
                  {
                    label: 'Share of plays of songs first heard in this step',
                    values: steps.map(({ newTrackListens, listens }) =>
                      listens
                        ? (Number(newTrackListens) * 100) / Number(listens)
                        : undefined,
                    ),
                  },
                ]"
                percent
                :locale="locale"
                empty="No discovery history is available for this period." />
            </InsightSection>
          </div>
          <div class="insight-columns">
            <InsightSection title="Artists you kept playing">
              <RankRows
                :playback="playback"
                v-if="keptArtists.length"
                :items="keptArtists"
                :catalog="catalog[1]"
                :query="query"
                :locale="locale" />
              <p v-else class="stats-message">
                No new artists had enough repeat plays to appear here.
              </p>
            </InsightSection>
            <InsightSection title="Songs you kept playing">
              <template #controls>
                <PlaylistAction
                  :user="user"
                  :pending="isPlaceholderData"
                  :track-ids="keptSongs.slice(0, 5).map(({ id }) => id)"
                  label="Create playlist from songs you kept playing" />
              </template>
              <RankRows
                :playback="playback"
                v-if="keptSongs.length"
                :items="keptSongs"
                :catalog="catalog[0]"
                :query="query"
                :locale="locale" />
              <p v-else class="stats-message">
                No new songs had enough repeat plays to appear here.
              </p>
            </InsightSection>
          </div>
        </template>
      </div>
    </QueryState>
    <PlaybackFeedback :actions="playback" />
  </div>
</template>
