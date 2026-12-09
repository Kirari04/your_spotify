<script setup lang="ts">
import { TZDate } from "@date-fns/tz";
import { computed } from "vue";
import { useRoute } from "vue-router";

import PageHero from "../components/PageHero.vue";
import {
  RankingMetric,
  type GetOverviewResponse,
} from "../gen/yourspotify/v1/statistics_pb";
import { dayOf } from "../history/period";
import { usePlaybackActions } from "../playback/actions";
import PlaybackFeedback from "../playback/PlaybackFeedback.vue";
import { useEmptyPeriod } from "../statistics/emptyPeriod";
import ListeningHeatmap from "../statistics/ListeningHeatmap.vue";
import {
  catalog,
  dateLabel,
  formatDuration,
  formatPlays,
  itemLocation,
} from "../statistics/model";
import QueryState from "../statistics/QueryState.vue";
import RankRows from "../statistics/RankRows.vue";
import StatsPeriod from "../statistics/StatsPeriod.vue";
import StatStrip from "../statistics/StatStrip.vue";
import HabitsCalendar from "./HabitsCalendar.vue";
import InsightChart from "./InsightChart.vue";
import InsightSection from "./InsightSection.vue";
import InsightSelect from "./InsightSelect.vue";
import InsightSkeleton from "./InsightSkeleton.vue";
import InsightSkeletonSection from "./InsightSkeletonSection.vue";
import { bestDay, count, dayParts, dayTop, localDate, percent } from "./model";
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
const { locale, zone, query, rankingMetric } = context;
const playback = usePlaybackActions(() => context.user.value);
const { data, isPending, isError, isPlaceholderData, refetch } =
  usePeriodInsight(context, "habits", (input, signal) =>
    insightsClient.getHabits(input, { signal }),
  );
const parts = dayParts.map(({ id }) => id);
const part = useSelector("part", parts, "morning");
const type = useSelector("type", ["artists", "tracks"] as const, "artists");
const week = useSelector("week", ["period", "usual"] as const, "period");
const overview = computed(() => data.value?.overview);
const usual = computed(() => data.value?.usual);
function weekendShare(row?: GetOverviewResponse) {
  const duration = row?.total?.durationMs ?? 0n;
  const weekend = (row?.heatmap ?? []).reduce(
    (sum, cell) =>
      sum + (cell.weekday >= 6 ? (cell.total?.durationMs ?? 0n) : 0n),
    0n,
  );
  return percent(weekend, duration, locale.value);
}
const total = computed(() => overview.value?.total?.listens ?? 0n);
const emptyState = useEmptyPeriod(context);
const days = computed(() => overview.value?.days ?? []);
const busiest = computed(() => bestDay(days.value));
const weekStartsOn = computed(
  () => (data.value?.weekStartsOn || context.weekStartsOn.value) % 7,
);
const first = computed(
  () => context.bounds.value && dayOf(context.bounds.value.start),
);
const last = computed(
  () =>
    context.bounds.value &&
    dayOf(
      new TZDate(
        Math.min(
          context.now.value.getTime(),
          context.bounds.value.end.getTime() - 1,
        ),
        zone.value,
      ),
    ),
);
const selectedParts = computed(() =>
  route.params.list === "parts-of-day"
    ? dayParts.filter(({ id }) => id === part.value)
    : dayParts,
);
const lead = computed(() =>
  data.value?.dayParts.reduce<
    NonNullable<typeof data.value>["dayParts"][number] | undefined
  >(
    (best, item) =>
      !best || (item.total?.durationMs ?? 0n) > (best.total?.durationMs ?? 0n)
        ? item
        : best,
    undefined,
  ),
);
const artist = computed(() => lead.value?.artists[0]);
const leadPart = computed(() =>
  dayParts.find(({ value }) => value === lead.value?.part),
);
const list = computed(() => route.params.list);
const title = computed(() =>
  list.value === "sessions"
    ? "Longest sessions"
    : list.value
      ? "Who you listen to when"
      : "Habits",
);
const stats = computed(() => {
  const active = days.value.length;
  const streak = data.value?.longestStreak;
  const weekTotals = Array.from({ length: 7 }, () => 0n);
  for (const cell of overview.value?.heatmap ?? []) {
    if (cell.weekday >= 1 && cell.weekday <= 7) {
      weekTotals[cell.weekday - 1] += cell.total?.durationMs ?? 0n;
    }
  }
  const favorite = weekTotals.reduce(
    (best, value, index) => (value > weekTotals[best] ? index : best),
    0,
  );
  const favoriteLabel = new Intl.DateTimeFormat(locale.value, {
    timeZone: "UTC",
    weekday: "long",
  }).format(new Date(Date.UTC(2026, 0, 5 + favorite)));
  const observedFirst = usual.value?.days[0]?.date ?? days.value[0]?.date;
  const start =
    observedFirst && first.value
      ? [observedFirst, first.value].sort().at(-1)
      : (observedFirst ?? first.value);
  const stop = last.value ?? days.value.at(-1)?.date;
  const span =
    start && stop
      ? Math.max(
          active,
          (Date.parse(stop) - Date.parse(start)) / 86_400_000 + 1,
        )
      : active;
  const isCurrent = isCurrentPeriod.value;
  return [
    {
      label: "Busiest day",
      value: busiest.value
        ? dateLabel(busiest.value.date, "day", locale.value)
        : "—",
      note:
        busiest.value &&
        formatDuration(busiest.value.total?.durationMs ?? 0n, locale.value),
    },
    {
      label: "Longest streak",
      value: count(
        streak?.days ?? overview.value?.longestStreak ?? 0,
        "day",
        locale.value,
      ),
      note:
        streak?.startDate && streak?.endDate
          ? `${dateLabel(streak.startDate, "day", locale.value)} – ${dateLabel(streak.endDate, "day", locale.value)}`
          : undefined,
    },
    ...(isCurrent
      ? [
          {
            label: "Current streak",
            value: count(
              overview.value?.currentStreak ?? 0,
              "day",
              locale.value,
            ),
            note: "Days in a row through today",
          },
        ]
      : []),
    ...(span >= 7 && weekTotals[favorite] > 0n
      ? [
          {
            label: "Favourite weekday",
            value: favoriteLabel,
            note: formatDuration(weekTotals[favorite], locale.value),
          },
        ]
      : []),
    {
      label: "Active days",
      value: span ? percent(BigInt(active), BigInt(span), locale.value) : "—",
      note: `${active.toLocaleString(locale.value)} of ${count(span, "day", locale.value)}`,
    },
  ];
});
const hookSteps = computed(() => data.value?.hooks?.steps ?? []);
const variety = computed(() => data.value?.variety ?? []);
const stepLabel = (date: string) =>
  dateLabel(
    date,
    insightBucket(data.value?.trendStep, context.bucket.value),
    locale.value,
  );
const hookLabel = (date: string) =>
  dateLabel(date, date.length === 4 ? "year" : "month", locale.value);
const timeWindow = (timestamp: Parameters<typeof localDate>[0], time = false) =>
  localDate(timestamp, zone.value, locale.value, time);
const isCurrentPeriod = computed(
  () =>
    !context.bounds.value ||
    context.bounds.value.end.getTime() > context.now.value.getTime(),
);
const skeletonMonths = computed(() => {
  if (!first.value || !last.value) return 12;
  const months =
    (Number(last.value.slice(0, 4)) - Number(first.value.slice(0, 4))) * 12 +
    Number(last.value.slice(5, 7)) -
    Number(first.value.slice(5, 7)) +
    1;
  return Math.min(12, Math.max(1, months));
});
const pace = (value: number) =>
  value.toLocaleString(locale.value, { maximumFractionDigits: 1 });
</script>

<template>
  <div class="insight-page stats-page">
    <PageHero
      :title="title"
      :name="
        !list
          ? (total > 0n && leadPart?.label) || 'Your listening rhythm'
          : undefined
      "
      :cover="!list ? artist?.imageUrl : undefined"
      :loading="isPending"
      class="stats-artist-hero">
      <template #controls><StatsPeriod :context="context" /></template>
      <template #meta>
        <template v-if="artist?.id">
          Most played in the {{ leadPart?.label.toLowerCase() }} ·
          <RouterLink :to="itemLocation(catalog[1], artist.id, query)">{{
            artist.name || artist.id
          }}</RouterLink>
        </template>
        <template v-else>When you listen and what you return to.</template>
      </template>
    </PageHero>
    <RouterLink v-if="list" class="insight-back" :to="{ name: 'habits', query }"
      >Back to Habits</RouterLink
    >
    <QueryState
      subject="listening habits"
      :pending="isPending || (isPlaceholderData && total === 0n)"
      :failed="isError"
      :empty="total === 0n"
      :empty-state="emptyState"
      @retry="refetch">
      <template v-if="!list" #summary>
        <StatStrip :stats="stats" :locale="locale" />
      </template>
      <template #loading>
        <div class="insight-skeleton">
          <template v-if="!list">
            <InsightSkeleton kind="strip" :count="isCurrentPeriod ? 5 : 4" />
            <InsightSkeletonSection title="Calendar" :controls="1">
              <InsightSkeleton kind="calendar" :count="skeletonMonths" />
            </InsightSkeletonSection>
            <InsightSkeletonSection title="Week" :controls="1">
              <InsightSkeleton kind="heatmap" />
            </InsightSkeletonSection>
          </template>
          <InsightSkeletonSection
            v-if="list !== 'sessions'"
            title="Who you listen to when"
            :controls="list ? 2 : 1">
            <InsightSkeleton
              kind="parts"
              :count="list ? 1 : dayParts.length"
              :full="Boolean(list)"
              round />
          </InsightSkeletonSection>
          <template v-if="!list">
            <InsightSkeletonSection title="Variety">
              <InsightSkeleton kind="note" full />
              <InsightSkeleton kind="chart" :count="2" />
            </InsightSkeletonSection>
            <InsightSkeletonSection title="How you get hooked" :controls="1">
              <InsightSkeleton kind="note" full />
              <InsightSkeleton kind="chart" :count="3" />
            </InsightSkeletonSection>
          </template>
          <InsightSkeletonSection
            v-if="list !== 'parts-of-day'"
            title="Longest sessions"
            :controls="list ? 0 : 1">
            <InsightSkeleton kind="list" :count="list ? 10 : 5" />
          </InsightSkeletonSection>
        </div>
      </template>
      <div
        class="insight-body"
        :class="{ 'insight-stale': isPlaceholderData }"
        :aria-busy="isPlaceholderData || undefined">
        <template v-if="!list">
          <StatStrip :stats="stats" :locale="locale" />
          <InsightSection
            title="Calendar"
            :link="busiest && dayTop(busiest.date)"
            link-label="Busiest day's top songs">
            <HabitsCalendar
              :days="days"
              :first="first"
              :last="last"
              :locale="locale"
              :week-starts-on="weekStartsOn" />
          </InsightSection>
          <InsightSection title="Week">
            <template #controls>
              <InsightSelect
                v-model="week"
                label="Week view"
                :options="[
                  { value: 'period', label: 'This period' },
                  { value: 'usual', label: 'Compared with usual' },
                ]" />
            </template>
            <p
              v-if="
                week === 'usual' &&
                usual?.total?.durationMs &&
                overview?.total?.durationMs
              "
              class="insight-note">
              {{ weekendShare(overview) }} of listening time was on weekends in
              this period, compared with {{ weekendShare(usual) }} across your
              history.
            </p>
            <div
              :class="{
                'insight-comparison': week === 'usual' && usual?.heatmap.length,
              }">
              <div>
                <p v-if="week === 'usual'" class="insight-note">This period</p>
                <ListeningHeatmap
                  :hours="overview?.heatmap ?? []"
                  :week-starts-on="weekStartsOn"
                  :locale="locale" />
              </div>
              <div v-if="week === 'usual' && usual?.heatmap.length">
                <p class="insight-note">Whole listening history</p>
                <ListeningHeatmap
                  :hours="usual.heatmap"
                  :week-starts-on="weekStartsOn"
                  :locale="locale" />
              </div>
            </div>
            <p
              v-if="week === 'usual' && !usual?.heatmap.length"
              class="insight-note">
              No usual listening pattern is available for comparison.
            </p>
          </InsightSection>
        </template>

        <InsightSection
          v-if="list !== 'sessions'"
          title="Who you listen to when"
          :link="
            !list
              ? {
                  name: 'habits-list',
                  params: { list: 'parts-of-day' },
                  query: { ...query, type },
                }
              : undefined
          "
          link-label="See all day-part rankings">
          <template #controls>
            <div class="insight-controls">
              <InsightSelect
                v-if="list"
                v-model="part"
                label="Part of day"
                :options="
                  dayParts.map(({ id, label }) => ({ value: id, label }))
                " />
              <InsightSelect
                v-model="type"
                label="Rank by catalog"
                :options="[
                  { value: 'artists', label: 'Artists' },
                  { value: 'tracks', label: 'Songs' },
                ]" />
            </div>
          </template>
          <div class="habits-parts">
            <div v-for="dayPart in selectedParts" :key="dayPart.id">
              <h3>
                {{ dayPart.label }}
                <small class="insight-note">{{ dayPart.hours }}</small>
              </h3>
              <template
                v-for="rank in [
                  data?.dayParts.find(({ part }) => part === dayPart.value),
                ]"
                :key="dayPart.id">
                <p v-if="!rank?.[type].length" class="insight-note">
                  No {{ type === "artists" ? "artists" : "songs" }} played.
                </p>
                <template v-else>
                  <p class="insight-note">
                    {{ formatPlays(rank.total?.listens ?? 0n, locale) }} ·
                    {{ formatDuration(rank.total?.durationMs ?? 0n, locale) }}
                  </p>
                  <RankRows
                    :playback="playback"
                    :items="rank[type].slice(0, list ? undefined : 5)"
                    :catalog="catalog[type === 'artists' ? 1 : 0]"
                    :metric="rankingMetric"
                    :full="rankingMetric === RankingMetric.DURATION"
                    :locale="locale"
                    :query="query" />
                </template>
              </template>
            </div>
          </div>
        </InsightSection>

        <template v-if="!list">
          <InsightSection title="Variety">
            <p v-if="data" class="insight-note">
              {{ count(data.newTracks, "new song", locale) }} ·
              {{ count(data.newArtists, "new artist", locale) }} ·
              {{ pace(data.playsPerListenedHour) }} plays per listened hour<span
                v-if="usual?.total?.listens">
                · {{ pace(data.usualPlaysPerListenedHour) }} usually</span
              >
            </p>
            <InsightChart
              :labels="variety.map(({ date }) => stepLabel(date))"
              :series="[
                {
                  label: 'Distinct songs',
                  values: variety.map(({ distinctTracks }) => distinctTracks),
                },
                {
                  label: 'Distinct artists',
                  values: variety.map(({ distinctArtists }) => distinctArtists),
                },
              ]"
              :locale="locale"
              empty="No variety data for this period." />
            <details v-if="variety.length" class="insight-data">
              <summary>Plays and variety</summary>
              <table class="insight-table">
                <thead>
                  <tr>
                    <th scope="col">Period</th>
                    <th scope="col">Plays</th>
                    <th scope="col">Distinct songs</th>
                    <th scope="col">Distinct artists</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="point in variety" :key="point.date">
                    <th scope="row">{{ stepLabel(point.date) }}</th>
                    <td>{{ point.listens.toLocaleString(locale) }}</td>
                    <td>{{ point.distinctTracks.toLocaleString(locale) }}</td>
                    <td>{{ point.distinctArtists.toLocaleString(locale) }}</td>
                  </tr>
                </tbody>
              </table>
            </details>
          </InsightSection>
          <InsightSection
            title="How you get hooked"
            :link="
              data?.hooks?.hooks
                ? {
                    name: 'discoveries-list',
                    params: { list: 'hooked' },
                    query,
                  }
                : undefined
            "
            link-label="See the songs">
            <template v-if="data?.hooks?.hooks">
              <p class="insight-note">
                {{ count(data.hooks.hooks, "hook", locale) }} ·
                {{ count(data.hooks.comebacks, "comeback", locale) }} ·
                {{ data.hooks.clickedLate.toLocaleString(locale) }} clicked
                late<span v-if="data.hooks.averageWeeks !== undefined">
                  · {{ pace(data.hooks.averageWeeks) }} weeks on average</span
                ><span v-if="data.hooks.countedAYearLater">
                  · {{ data.hooks.keptAYearLater }} of
                  {{ data.hooks.countedAYearLater }} still played a year
                  later</span
                >
              </p>
              <InsightChart
                :labels="hookSteps.map(({ date }) => hookLabel(date))"
                :series="[
                  {
                    label: 'New finds',
                    values: hookSteps.map(({ newFinds }) => newFinds),
                  },
                  {
                    label: 'Clicked late',
                    values: hookSteps.map(({ clickedLate }) => clickedLate),
                  },
                  {
                    label: 'Came back',
                    values: hookSteps.map(({ cameBack }) => cameBack),
                  },
                ]"
                :locale="locale" />
            </template>
            <p v-else class="stats-message">
              No songs reached a listening phase in this period.
            </p>
          </InsightSection>
        </template>

        <InsightSection
          v-if="list !== 'parts-of-day'"
          title="Longest sessions"
          :link="
            !list
              ? { name: 'habits-list', params: { list: 'sessions' }, query }
              : undefined
          "
          link-label="See all sessions">
          <p v-if="!data?.sessions.length" class="stats-message">
            No listening sessions in this period.
          </p>
          <ol v-else class="insight-list">
            <li
              v-for="(session, index) in data.sessions.slice(
                0,
                list ? undefined : 5,
              )"
              :key="index">
              <details class="insight-data">
                <summary>
                  <strong>{{
                    timeWindow(session.summary?.start) || "Listening session"
                  }}</strong>
                  ·
                  {{
                    formatDuration(
                      session.summary?.total?.durationMs ?? 0n,
                      locale,
                    )
                  }}
                  listened ·
                  {{
                    formatPlays(session.summary?.total?.listens ?? 0n, locale)
                  }}
                </summary>
                <p class="insight-note">
                  {{ timeWindow(session.summary?.start, true) }} –
                  {{ timeWindow(session.summary?.end, true) }} ·
                  {{ formatDuration(session.elapsedMs, locale) }} elapsed
                </p>
                <ol class="insight-list">
                  <li v-for="(play, position) in session.plays" :key="position">
                    <RouterLink
                      v-if="play.track?.id"
                      :to="itemLocation(catalog[0], play.track.id, query)"
                      >{{ play.track.name || play.track.id }}</RouterLink
                    >
                    <span v-else>{{ play.track?.name || "Unknown song" }}</span>
                    <span class="insight-note">
                      · {{ timeWindow(play.playedAt, true) }} ·
                      {{ formatDuration(play.durationMs, locale) }}</span
                    >
                  </li>
                </ol>
                <p v-if="!session.plays.length" class="insight-note">
                  No song details are available for this session.
                </p>
                <p v-if="session.playsTruncated" class="insight-note">
                  This preview shows
                  {{ count(session.plays.length, "play", locale) }}.
                </p>
              </details>
            </li>
          </ol>
        </InsightSection>
      </div>
    </QueryState>
    <PlaybackFeedback :actions="playback" />
  </div>
</template>

<style scoped>
.habits-parts {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 220px), 1fr));
  gap: 16px;
}
.habits-parts h3 {
  margin: 0;
  font-size: 15px;
}
.habits-parts small {
  margin-inline-start: 4px;
  font-weight: normal;
}
.insight-comparison {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 420px), 1fr));
  gap: 16px;
}
</style>
