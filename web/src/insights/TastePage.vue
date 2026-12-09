<script setup lang="ts">
import { computed } from "vue";
import { useRoute } from "vue-router";

import PageHero from "../components/PageHero.vue";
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
import StatsSection from "../statistics/StatsSection.vue";
import StatStrip from "../statistics/StatStrip.vue";
import InsightChart from "./InsightChart.vue";
import InsightSkeleton from "./InsightSkeleton.vue";
import InsightSkeletonSection from "./InsightSkeletonSection.vue";
import { count, percent, topLocation } from "./model";
import {
  insightBucket,
  insightsClient,
  useInsights,
  usePeriodInsight,
} from "./queries";

import "./styles.css";

const route = useRoute();
const context = useInsights("all");
const emptyState = useEmptyPeriod(context);
const { locale, query } = context;
const { data, isPending, isError, isPlaceholderData, refetch } =
  usePeriodInsight(context, "taste", (input, signal) =>
    insightsClient.getTaste(input, { signal }),
  );
const taste = computed(() => data.value?.taste);
const total = computed(
  () =>
    (taste.value?.explicitListens ?? 0n) + (taste.value?.cleanListens ?? 0n),
);
const genres = computed(() => taste.value?.genres ?? []);
const list = computed(() => route.params.list);
const title = computed(() =>
  list.value === "genres"
    ? "Genres"
    : list.value
      ? "Most played release years"
      : "Taste",
);
const artist = computed(
  () => genres.value[0]?.artists[0] ?? taste.value?.topArtists[0],
);
const years = computed(() => taste.value?.releaseYears ?? []);
const rankedYears = computed(() =>
  [...years.value].sort((a, b) => {
    const difference = Number(
      (b.total?.listens ?? 0n) - (a.total?.listens ?? 0n),
    );
    return difference || b.year - a.year;
  }),
);
const dated = computed(() =>
  years.value.reduce((sum, year) => sum + (year.total?.listens ?? 0n), 0n),
);
const steps = computed(() => taste.value?.steps ?? []);
const seriesArtists = computed(() => taste.value?.topArtists.slice(0, 5) ?? []);
const decade = (year: number) => Math.floor(year / 10) * 10;
const decades = computed(() =>
  Array.from(new Set(years.value.map(({ year }) => decade(year)))).sort(
    (a, b) => a - b,
  ),
);
const decadeSeries = computed(() => {
  const shown = decades.value.slice(-4);
  const series = shown.map((value) => ({
    label: `${value}s`,
    accepts: (year: number) => decade(year) === value,
  }));
  if (decades.value.length > shown.length) {
    series.unshift({
      label: `Before ${shown[0]}`,
      accepts: (year) => year < shown[0],
    });
  }
  return series.map(({ label, accepts }) => ({
    label,
    values: steps.value.map(({ releaseYears }) =>
      releaseYears.reduce(
        (sum, row) =>
          accepts(row.year) ? sum + (row.total?.listens ?? 0n) : sum,
        0n,
      ),
    ),
  }));
});
const labels = computed(() =>
  steps.value.map(({ date }) =>
    dateLabel(
      date,
      insightBucket(data.value?.trendStep, context.bucket.value),
      locale.value,
    ),
  ),
);
const genreList = computed(() =>
  genres.value.slice(0, list.value ? undefined : 10),
);
const yearList = computed(() =>
  rankedYears.value.slice(0, list.value ? undefined : 10),
);
const lengths = [
  "Under 2 min",
  "2–3 min",
  "3–4 min",
  "4–5 min",
  "5 min and more",
];
const statValues = computed(() => {
  if (!taste.value) return [];
  const row = taste.value;
  return [
    {
      label: "Musical age",
      value:
        row.musicalAge === undefined
          ? "—"
          : count(row.musicalAge, "year", locale.value),
      note:
        row.medianReleaseYear === undefined
          ? "Release years are unavailable"
          : `Half of dated plays from ${row.medianReleaseYear} or earlier`,
    },
    {
      label: "Nostalgic",
      value: percent(row.nostalgicListens, dated.value, locale.value),
      note: "At least 10 years old when played",
    },
    {
      label: "Fresh",
      value: percent(row.freshListens, dated.value, locale.value),
      note: "Released that year or the year before",
    },
    {
      label: "Explicit",
      value: percent(row.explicitListens, total.value, locale.value),
      note: `${formatPlays(row.cleanListens, locale.value)} marked clean`,
    },
  ];
});
function releaseLabel(value: string) {
  return (
    { album: "Albums", single: "Singles", compilation: "Compilations" }[
      value
    ] ?? value
  );
}
</script>

<template>
  <div class="insight-page stats-page">
    <PageHero
      :title="title"
      :name="
        !list
          ? (total > 0n && (genres[0]?.genre ?? artist?.name)) ||
            'Your listening taste'
          : undefined
      "
      :cover="!list ? artist?.imageUrl : undefined"
      :loading="isPending"
      class="stats-artist-hero">
      <template #controls><StatsPeriod :context="context" /></template>
      <template #meta>
        <template v-if="genres[0]"
          >Your top genre ·
          {{ percent(genres[0].total?.listens ?? 0n, total, locale) }} of your
          plays</template
        >
        <template v-else-if="total > 0n"
          >No genre tags are available for this period.</template
        >
        <template v-else>The genres and eras you play.</template>
        <template v-if="artist?.id">
          ·
          <RouterLink :to="itemLocation(catalog[1], artist.id, query)">{{
            artist.name || artist.id
          }}</RouterLink></template
        >
      </template>
    </PageHero>
    <RouterLink v-if="list" class="insight-back" :to="{ name: 'taste', query }"
      >Back to Taste</RouterLink
    >
    <QueryState
      subject="listening taste"
      :pending="isPending || (isPlaceholderData && total === 0n)"
      :failed="isError"
      :empty="total === 0n"
      :empty-state="emptyState"
      @retry="refetch">
      <template #loading>
        <div class="insight-skeleton">
          <InsightSkeleton v-if="!list" kind="strip" :count="4" />
          <div :class="{ 'insight-columns': !list }">
            <InsightSkeletonSection
              v-if="!list || list === 'genres'"
              title="Genres"
              :controls="list ? 0 : 1">
              <InsightSkeleton kind="genres" :count="list ? 15 : 10" />
            </InsightSkeletonSection>
            <InsightSkeletonSection
              v-if="!list || list === 'release-years'"
              title="Most played release years"
              :controls="list ? 0 : 1">
              <InsightSkeleton kind="years" :count="list ? 15 : 10" />
            </InsightSkeletonSection>
          </div>
          <template v-if="!list">
            <InsightSkeletonSection title="Top artists over time" :controls="1">
              <InsightSkeleton kind="chart" :count="3" />
              <InsightSkeleton kind="rows" round />
            </InsightSkeletonSection>
            <InsightSkeletonSection title="Release years">
              <InsightSkeleton kind="chart" :count="1" />
            </InsightSkeletonSection>
            <div class="insight-columns">
              <InsightSkeletonSection title="Release decades over time">
                <InsightSkeleton kind="chart" :count="3" />
              </InsightSkeletonSection>
              <InsightSkeletonSection title="Musical age over time">
                <InsightSkeleton kind="chart" :count="1" />
              </InsightSkeletonSection>
            </div>
            <div class="insight-columns">
              <InsightSkeletonSection title="Release types">
                <InsightSkeleton kind="chart" :count="1" />
              </InsightSkeletonSection>
              <InsightSkeletonSection title="Song length">
                <InsightSkeleton kind="chart" :count="1" />
              </InsightSkeletonSection>
            </div>
          </template>
        </div>
      </template>
      <div
        class="insight-body"
        :class="{ 'insight-stale': isPlaceholderData }"
        :aria-busy="isPlaceholderData || undefined">
        <StatStrip v-if="!list" :stats="statValues" :locale="locale" />
        <div :class="{ 'insight-columns': !list }">
          <StatsSection
            v-if="!list || list === 'genres'"
            title="Genres"
            :link="
              !list && genres.length >= 10
                ? { name: 'taste-list', params: { list: 'genres' }, query }
                : undefined
            "
            link-label="See all genres">
            <p v-if="!genres.length" class="stats-message">
              No genre tags are available for these plays.
            </p>
            <template v-else>
              <p class="insight-note">
                {{ percent(taste?.genreCoveredListens ?? 0n, total, locale) }}
                of plays have a known genre. Artists can have multiple genre
                tags.
              </p>
              <ol class="taste-genres" role="list">
                <li v-for="genre in genreList" :key="genre.genre">
                  <div class="genre-line">
                    <strong>{{ genre.genre }}</strong>
                    <span class="genre-track" aria-hidden="true"
                      ><span
                        :style="{
                          inlineSize: percent(
                            genre.total?.listens ?? 0n,
                            genres[0]?.total?.listens ?? 0n,
                            'en-US',
                          ),
                        }"></span
                    ></span>
                    <span class="num">{{
                      percent(genre.total?.listens ?? 0n, total, locale)
                    }}</span>
                  </div>
                  <div v-if="genre.artists.length" class="genre-artists">
                    <template
                      v-for="example in genre.artists"
                      :key="example.id">
                      <RouterLink
                        v-if="example.id"
                        :to="itemLocation(catalog[1], example.id, query)"
                        >{{ example.name || example.id }}</RouterLink
                      >
                      <span v-else>{{ example.name || "Unknown artist" }}</span>
                    </template>
                  </div>
                </li>
              </ol>
            </template>
          </StatsSection>
          <StatsSection
            v-if="!list || list === 'release-years'"
            title="Most played release years"
            :link="
              !list && years.length > 10
                ? {
                    name: 'taste-list',
                    params: { list: 'release-years' },
                    query,
                  }
                : undefined
            "
            link-label="See all release years">
            <p v-if="!years.length" class="stats-message">
              Release years are unavailable for these plays.
            </p>
            <ol v-else class="insight-list release-years" role="list">
              <li v-for="row in yearList" :key="row.year">
                <strong class="num">{{ row.year }}</strong>
                <span>
                  <RouterLink
                    v-if="row.topTrack?.id"
                    :to="itemLocation(catalog[0], row.topTrack.id, query)"
                    >{{ row.topTrack.name || row.topTrack.id }}</RouterLink
                  >
                  <span v-else>{{
                    row.topTrack?.name || "Unknown top song"
                  }}</span>
                  <small v-if="row.topTrack" class="insight-note">{{
                    [
                      row.topTrack.subtitle,
                      formatPlays(row.topTrack.total?.listens ?? 0n, locale),
                    ]
                      .filter(Boolean)
                      .join(" · ")
                  }}</small>
                </span>
                <span
                  class="num release-total"
                  :aria-label="formatPlays(row.total?.listens ?? 0n, locale)"
                  >{{ (row.total?.listens ?? 0n).toLocaleString(locale) }}</span
                >
              </li>
            </ol>
          </StatsSection>
        </div>
        <template v-if="!list">
          <StatsSection
            title="Top artists over time"
            :link="
              seriesArtists.length ? topLocation('artists', query) : undefined
            "
            link-label="See artist rankings">
            <InsightChart
              :labels="seriesArtists.length ? labels : []"
              :series="
                seriesArtists.map((artist) => ({
                  label: artist.name || artist.id,
                  values: steps.map(
                    ({ artists }) =>
                      artists.find(({ id }) => id === artist.id)?.total
                        ?.listens,
                  ),
                }))
              "
              :locale="locale"
              empty="No artist listening history is available." />
            <p
              v-if="seriesArtists.length && labels.length"
              class="insight-note">
              A dash marks an artist outside that period's returned rankings.
            </p>
            <RankRows
              v-if="seriesArtists.length"
              :items="seriesArtists"
              :catalog="catalog[1]"
              :query="query"
              :locale="locale" />
          </StatsSection>
          <StatsSection title="Release years">
            <InsightChart
              :labels="years.map(({ year }) => String(year))"
              :series="[
                {
                  label: 'Plays',
                  values: years.map(({ total }) => total?.listens),
                },
              ]"
              :locale="locale"
              empty="Release years are unavailable for these plays." />
          </StatsSection>
          <div class="insight-columns">
            <StatsSection title="Release decades over time">
              <InsightChart
                :labels="decadeSeries.length ? labels : []"
                :series="decadeSeries"
                :locale="locale"
                empty="No release decades are available." />
            </StatsSection>
            <StatsSection title="Musical age over time">
              <InsightChart
                :labels="
                  steps.some(({ musicalAge }) => musicalAge !== undefined)
                    ? labels
                    : []
                "
                :series="[
                  {
                    label: 'Musical age in years',
                    values: steps.map(({ musicalAge }) => musicalAge),
                  },
                ]"
                :locale="locale"
                empty="No musical ages are available for this period." />
            </StatsSection>
          </div>
          <div class="insight-columns">
            <StatsSection title="Release types">
              <InsightChart
                :labels="
                  taste?.releaseTypes.map(({ releaseType }) =>
                    releaseLabel(releaseType),
                  ) ?? []
                "
                :series="[
                  {
                    label: 'Plays',
                    values:
                      taste?.releaseTypes.map(({ listens }) => listens) ?? [],
                  },
                ]"
                :locale="locale"
                empty="Release types are unavailable for these plays." />
            </StatsSection>
            <StatsSection title="Song length">
              <InsightChart
                :labels="
                  taste?.lengthBucketListens.some((value) => value > 0n)
                    ? lengths
                    : []
                "
                :series="[
                  { label: 'Plays', values: taste?.lengthBucketListens ?? [] },
                ]"
                :locale="locale"
                empty="Song lengths are unavailable for these plays." />
            </StatsSection>
          </div>
        </template>
      </div>
    </QueryState>
  </div>
</template>

<style scoped>
.taste-genres,
.release-years {
  list-style: none;
  padding: 0;
  margin: 0;
}
.taste-genres li {
  padding: 7px 0;
  border-block-end: 1px solid var(--line);
}
.genre-line {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(32px, 1.5fr) 4.6em;
  gap: 8px;
  align-items: center;
}
.genre-line > span:last-child,
.release-total {
  text-align: end;
}
.genre-track,
.genre-track > span {
  display: block;
  block-size: 4px;
  background: var(--line);
  border-radius: 2px;
}
.genre-track > span {
  background: var(--tint);
  transition: inline-size 0.3s ease;
}
@media (prefers-reduced-motion: reduce) {
  .genre-track > span {
    transition: none;
  }
}
.genre-artists {
  display: flex;
  flex-wrap: wrap;
  gap: 2px 10px;
  margin-block-start: 4px;
  font-size: 12px;
  color: var(--muted);
}
.release-years li {
  display: grid;
  grid-template-columns: 3.2em minmax(0, 1fr) max-content;
  gap: 8px;
  align-items: center;
}
.release-years small {
  display: block;
  margin: 0;
}
</style>
