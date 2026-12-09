<script setup lang="ts">
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { TZDate } from "@date-fns/tz";
import {
  mdiCalendarMonthOutline,
  mdiChevronLeft,
  mdiChevronRight,
  mdiShareVariantOutline,
} from "@mdi/js";
import {
  DropdownMenuContent,
  DropdownMenuPortal,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuRoot,
  DropdownMenuTrigger,
} from "reka-ui";
import { computed, onScopeDispose, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";

import Icon from "../components/Icon.vue";
import LoadingSpinner from "../components/LoadingSpinner.vue";
import PageHero from "../components/PageHero.vue";
import type { RecapRank } from "../gen/yourspotify/v1/insights_pb";
import { RankingMetric } from "../gen/yourspotify/v1/statistics_pb";
import { dayOf, timeZoneOrLocal } from "../history/period";
import { usePlaybackActions } from "../playback/actions";
import PlaybackFeedback from "../playback/PlaybackFeedback.vue";
import PlaylistAction from "../playback/PlaylistAction.vue";
import { emptyPeriod, type EmptyState } from "../statistics/emptyPeriod";
import {
  catalog,
  dateLabel,
  formatDuration,
  formatPlays,
  itemLocation,
  timeline,
} from "../statistics/model";
import QueryState from "../statistics/QueryState.vue";
import RankRows from "../statistics/RankRows.vue";
import StatStrip from "../statistics/StatStrip.vue";
import Timeline from "../statistics/Timeline.vue";
import InsightSection from "./InsightSection.vue";
import InsightSelect from "./InsightSelect.vue";
import InsightSkeleton from "./InsightSkeleton.vue";
import InsightSkeletonSection from "./InsightSkeletonSection.vue";
import {
  bestDay,
  count,
  dayParts,
  dayTop,
  discoveryRows,
  percent,
  ranks,
  topLocation,
} from "./model";
import PhaseRows from "./PhaseRows.vue";
import {
  insightsClient,
  useInsight,
  useInsights,
  useSelector,
} from "./queries";

import "./styles.css";

const route = useRoute();
const router = useRouter();
const context = useInsights();
const { locale, zone, rankingMetric, user } = context;
const playback = usePlaybackActions(() => user.value);
const list = computed(() => route.params.list);
const titles = {
  changes: "Ranking changes",
  discoveries: "Best discoveries",
  hooked: "Hooked this year",
};
const requestedYear = computed(() => {
  const { year } = route.query;
  return typeof year === "string" && /^\d{1,4}$/.test(year) ? Number(year) : 0;
});
const { data, isPending, isError, isPlaceholderData, error, refetch } =
  useInsight(context, "recap", () => {
    const year = requestedYear.value;
    const limit = list.value ? 500 : 30;
    return {
      // A different year is a different recap, so it never stands in.
      retainWithin: [year],
      key: [limit],
      fetch: (signal) => insightsClient.getRecap({ year, limit }, { signal }),
    };
  });
const year = computed(() => data.value?.year || requestedYear.value);
// The range of years stays known while another year loads, so the year
// buttons keep working in between.
const yearRange = ref<{ first: number; last: number }>();
watch(
  data,
  (value) => {
    if (value)
      yearRange.value = { first: value.firstYear, last: value.currentYear };
  },
  { immediate: true },
);
const years = computed(() => {
  if (!yearRange.value) return year.value ? [year.value] : [];
  const { first, last } = yearRange.value;
  return Array.from(
    { length: Math.max(0, last - first + 1) },
    (_, index) => last - index,
  );
});
const yearText = computed(() => (year.value ? `Recap ${year.value}` : "Recap"));
const current = computed(() => data.value?.current);
const previous = computed(() => data.value?.previous);
const recapZone = computed(() =>
  timeZoneOrLocal(current.value?.timezone || zone.value),
);
const periodStart = computed(
  () =>
    data.value?.period?.start &&
    dayOf(
      new TZDate(
        timestampDate(data.value.period.start).getTime() + 1,
        recapZone.value,
      ),
    ),
);
const periodEnd = computed(
  () =>
    data.value?.period?.end &&
    dayOf(
      new TZDate(
        timestampDate(data.value.period.end).getTime() - 1,
        recapZone.value,
      ),
    ),
);
const query = computed(() =>
  periodStart.value && periodEnd.value
    ? { period: "custom", from: periodStart.value, to: periodEnd.value }
    : { period: "year", at: `${year.value}-01-01` },
);
const tracks = computed(() => ranks(data.value?.tracks ?? []));
const artists = computed(() => ranks(data.value?.artists ?? []));
const topArtist = computed(() => artists.value[0]);
const topSong = computed(() => tracks.value[0]);
const topAlbum = computed(() => data.value?.albums[0]);
const total = computed(() => current.value?.total?.listens ?? 0n);
// The recap is chosen by year rather than by period, so only the earlier
// years it covers are offered.
const emptyState = computed<EmptyState>(() => {
  const empty = emptyPeriod(
    { kind: "preset", unit: "year", anchor: `${year.value}-01-01` },
    {
      now: context.now.value,
      zone: zone.value,
      weekStartsOn: context.weekStartsOn.value,
      locale: locale.value,
    },
  );
  const earlier = year.value - 1;
  return {
    title: empty.title,
    detail: empty.detail,
    actions:
      data.value && earlier >= data.value.firstYear
        ? [{ label: `Show ${earlier}`, select: () => goToYear(earlier) }]
        : [],
  };
});
const previousYear = computed(() =>
  data.value?.previousPeriod?.start
    ? new TZDate(
        timestampDate(data.value.previousPeriod.start).getTime() + 1,
        recapZone.value,
      ).getFullYear()
    : year.value - 1,
);
const hasPrevious = computed(() => Boolean(previous.value?.total?.listens));
const comparison = computed(() =>
  data.value?.soFar
    ? `vs the same period in ${previousYear.value}`
    : `vs ${previousYear.value}`,
);
const discoveryTab = useSelector(
  () => (list.value === "discoveries" ? "tab" : "discoveries"),
  ["artists", "songs"] as const,
  "artists",
);
const phaseTab = useSelector(
  () => (list.value === "hooked" ? "tab" : "hooked"),
  ["songs", "artists"] as const,
  "songs",
);
const changesTab = useSelector("tab", ["artists", "songs"] as const, "artists");
const choices = [
  { value: "artists", label: "Artists" },
  { value: "songs", label: "Songs" },
] as const;
const discoveries = computed(() =>
  discoveryRows(
    (discoveryTab.value === "artists"
      ? data.value?.discoveries?.keptArtists
      : data.value?.discoveries?.keptTracks) ?? [],
    recapZone.value,
    locale.value,
  ),
);
const phases = computed(
  () =>
    (phaseTab.value === "songs"
      ? data.value?.trackPhases
      : data.value?.artistPhases) ?? [],
);
const charts = computed(() =>
  timeline(
    data.value?.months ?? [],
    true,
    `${year.value}-01-01`,
    periodEnd.value ?? `${year.value}-12-31`,
  ),
);
const peak = computed(() =>
  charts.value.points.reduce<(typeof charts.value.points)[number] | undefined>(
    (best, row) => (!best || row.durationMs > best.durationMs ? row : best),
    undefined,
  ),
);
const busiest = computed(() => bestDay(current.value?.days ?? []));
const rhythm = computed(() =>
  dayParts.find(({ value }) => value === data.value?.rhythm?.part),
);
const taste = computed(() => data.value?.taste);
const formatNumber = (value: bigint) => value.toLocaleString(locale.value);
const delta = (value: bigint, before = 0n) =>
  before ? Number(value - before) / Number(before) : undefined;
const statValues = computed(() => {
  const row = current.value;
  if (!row) return [];
  const plays = row.total?.listens ?? 0n;
  const duration = row.total?.durationMs ?? 0n;
  return [
    {
      label: "Time listened",
      value: formatDuration(duration, locale.value),
      note:
        data.value?.durationChangePercent !== undefined
          ? comparison.value
          : `${(duration / 60_000n).toLocaleString(locale.value)} min`,
      delta:
        data.value?.durationChangePercent !== undefined
          ? Number(data.value.durationChangePercent) / 100
          : undefined,
    },
    {
      label: "Plays",
      value: formatNumber(plays),
      note: hasPrevious.value ? comparison.value : undefined,
      delta: delta(plays, previous.value?.total?.listens),
    },
    {
      label: "Artists",
      value: formatNumber(row.distinctArtists),
      note: `${formatNumber(data.value?.discoveries?.newArtists ?? 0n)} new${hasPrevious.value ? ` · ${comparison.value}` : ""}`,
      delta: delta(row.distinctArtists, previous.value?.distinctArtists),
    },
    {
      label: "Songs",
      value: formatNumber(row.distinctTracks),
      note: `${formatNumber(data.value?.discoveries?.newTracks ?? 0n)} new${hasPrevious.value ? ` · ${comparison.value}` : ""}`,
      delta: delta(row.distinctTracks, previous.value?.distinctTracks),
    },
  ];
});
const answers = computed(() => {
  if (!data.value) return [];
  const { rhythm: hourShare, longestStreak, goldenHour } = data.value;
  return [
    {
      label: "Time of day",
      value: rhythm.value?.label ?? (hourShare?.compared ? "Same rhythm" : "—"),
      note:
        rhythm.value && hourShare
          ? `${hourShare.sharePercent}% of listening time${hourShare.compared ? ` · ${hourShare.previousSharePercent}% in ${previousYear.value}` : ""}`
          : undefined,
    },
    {
      label: "Musical age",
      value:
        taste.value?.musicalAge === undefined
          ? "—"
          : count(taste.value.musicalAge, "year", locale.value),
      note:
        taste.value?.medianReleaseYear === undefined
          ? "Release years are unavailable"
          : `Half of dated plays from ${taste.value.medianReleaseYear} or earlier`,
    },
    {
      label: "Top genre",
      value: taste.value?.genres[0]?.genre ?? "—",
      note: taste.value?.genres[0]
        ? `${percent(taste.value.genres[0].total?.listens ?? 0n, total.value, locale.value)} of plays`
        : "Genre tags are unavailable",
    },
    {
      label: "Longest streak",
      value: count(
        longestStreak?.days ?? current.value?.longestStreak ?? 0,
        "day",
        locale.value,
      ),
      note: longestStreak?.startDate
        ? `From ${dateLabel(longestStreak.startDate, "day", locale.value)}`
        : undefined,
    },
    {
      label: "Busiest day",
      value: busiest.value
        ? dateLabel(busiest.value.date, "day", locale.value, true)
        : "—",
      note:
        busiest.value &&
        formatDuration(busiest.value.total?.durationMs ?? 0n, locale.value),
    },
    {
      label: "Golden hour",
      value:
        goldenHour === undefined
          ? "—"
          : `${String(goldenHour).padStart(2, "0")}:00`,
      note:
        goldenHour === undefined
          ? undefined
          : "Hour with the most listening time",
    },
  ];
});
const changeKinds = computed(() =>
  list.value ? [changesTab.value] : (["artists", "songs"] as const),
);
function changeRows(kind: "artists" | "songs", dropped = false) {
  const rows =
    kind === "artists"
      ? dropped
        ? data.value?.droppedArtists
        : data.value?.artists
      : dropped
        ? data.value?.droppedTracks
        : data.value?.tracks;
  return (rows ?? [])
    .slice(0, list.value ? undefined : 5)
    .flatMap(({ item, rank, previousRank }: RecapRank) => {
      if (!item) return [];
      const movement = dropped
        ? `Previously #${previousRank}`
        : previousRank === 0
          ? `#${rank} · Outside the ${previousYear.value} top 500`
          : `#${rank} this year · #${previousRank} in ${previousYear.value}`;
      return [
        {
          ...item,
          subtitle: [item.subtitle, movement].filter(Boolean).join(" · "),
        },
      ];
    });
}
const skeletonRows = computed(() => (list.value ? 15 : 5));
function listLink(section: string, tab: string) {
  return {
    name: "recap-list",
    params: { list: section },
    query: { year: year.value, tab },
  };
}
function goToYear(value: number) {
  const requested = value || undefined;
  void router.replace({ query: { ...route.query, year: requested } });
}
const letter = computed(() => {
  if (!current.value) return [];
  const first = [
    `You listened for ${formatDuration(current.value.total?.durationMs ?? 0n, locale.value)} in ${year.value}${data.value?.soFar ? " so far" : ""}.`,
    topArtist.value &&
      `${topArtist.value.name} led your artists with ${formatPlays(topArtist.value.total?.listens ?? 0n, locale.value)}.`,
    topSong.value && `Your top song was ${topSong.value.name}.`,
    topAlbum.value && `Your top album was ${topAlbum.value.name}.`,
  ]
    .filter(Boolean)
    .join(" ");
  const second = [
    data.value?.discoveries?.newArtists
      ? `You discovered ${count(data.value.discoveries.newArtists, "artist", locale.value)}.`
      : "",
    data.value?.longestStreak?.days
      ? `You listened for ${count(data.value.longestStreak.days, "day", locale.value)} in a row at your longest stretch.`
      : "",
    taste.value?.genres[0] &&
      `Your top genre was ${taste.value.genres[0].genre}.`,
  ]
    .filter(Boolean)
    .join(" ");
  return [first, second].filter(Boolean);
});
const copyStatus = ref("");
const imageStatus = ref("");
const imageLocation = ref<"hero" | "letter">("hero");
const sharing = ref(false);
let exportVersion = 0;
onScopeDispose(() => exportVersion++);
watch(year, () => {
  copyStatus.value = "";
  imageStatus.value = "";
  exportVersion++;
});
async function copyLetter() {
  try {
    await navigator.clipboard.writeText(
      [`Your ${yearText.value}`, ...letter.value].join("\n\n"),
    );
    copyStatus.value = "Recap copied.";
  } catch {
    copyStatus.value = "Could not copy the recap.";
  }
}
async function shareImage(location: typeof imageLocation.value) {
  if (sharing.value || total.value === 0n) return;
  sharing.value = true;
  imageStatus.value = "";
  imageLocation.value = location;
  const selected = year.value;
  const version = exportVersion;
  const minutes = (current.value?.total?.durationMs ?? 0n) / 60_000n;
  const stat = data.value?.durationChangePercent;
  const info = {
    title: `${selected}${data.value?.soFar ? " so far" : ""}`,
    artists: artists.value
      .slice(0, 5)
      .map((item) => ({ name: item.name, image: item.imageUrl })),
    songs: tracks.value
      .slice(0, 5)
      .map((item) => ({ name: item.name, image: item.imageUrl })),
    facts: [
      {
        value: count(minutes, "minute", locale.value),
        label:
          stat === undefined
            ? "listened"
            : `${stat > 0 ? "+" : ""}${stat}% vs ${previousYear.value}`,
      },
      ...(topAlbum.value?.name
        ? [
            {
              value: topAlbum.value.name,
              label: "top album",
              image: topAlbum.value.imageUrl,
            },
          ]
        : []),
      ...(rhythm.value
        ? [{ value: rhythm.value.label, label: "time of day" }]
        : []),
      ...(data.value?.longestStreak?.days
        ? [
            {
              value: count(data.value.longestStreak.days, "day", locale.value),
              label: "longest streak",
            },
          ]
        : []),
      ...(taste.value?.genres[0]?.genre
        ? [{ value: taste.value.genres[0].genre, label: "top genre" }]
        : []),
      ...(taste.value?.musicalAge !== undefined
        ? [
            {
              value: count(taste.value.musicalAge, "year", locale.value),
              label: "musical age",
            },
          ]
        : []),
    ],
  };
  try {
    const { renderRecapImage, shareRecapImage } = await import("./recapImage");
    const blob = await renderRecapImage(info);
    if (version === exportVersion) await shareRecapImage(blob, selected);
  } catch {
    if (version === exportVersion)
      imageStatus.value = "Could not create the recap image. Try again.";
  } finally {
    sharing.value = false;
  }
}
</script>

<template>
  <div class="insight-page stats-page recap-page">
    <PageHero
      :title="list ? titles[list as keyof typeof titles] : yearText"
      :name="
        !list
          ? (total > 0n && topArtist?.name) || `Your ${year} in music`
          : undefined
      "
      :cover="!list ? topArtist?.imageUrl : undefined"
      :loading="isPending"
      class="stats-artist-hero">
      <template #controls>
        <div class="recap-controls">
          <div
            v-if="years.length"
            class="control-group recap-year"
            role="group"
            aria-label="Recap year">
            <button
              type="button"
              class="recap-step"
              aria-label="Previous year"
              title="Previous year"
              :disabled="!yearRange || year <= yearRange.first"
              @click="goToYear(year - 1)">
              <Icon :path="mdiChevronLeft" />
            </button>
            <DropdownMenuRoot>
              <DropdownMenuTrigger
                class="recap-year-trigger"
                title="Choose year"
                :aria-label="`Choose year: ${year}`">
                <Icon :path="mdiCalendarMonthOutline" :size="15" />{{ year }}
              </DropdownMenuTrigger>
              <DropdownMenuPortal>
                <DropdownMenuContent
                  class="menu"
                  align="center"
                  :side-offset="6"
                  :collision-padding="8">
                  <DropdownMenuRadioGroup
                    :model-value="String(year)"
                    @update:model-value="goToYear(Number($event))">
                    <DropdownMenuRadioItem
                      v-for="option in years"
                      :key="option"
                      :value="String(option)"
                      class="menu-item">
                      {{ option }}
                    </DropdownMenuRadioItem>
                  </DropdownMenuRadioGroup>
                </DropdownMenuContent>
              </DropdownMenuPortal>
            </DropdownMenuRoot>
            <button
              type="button"
              class="recap-step"
              aria-label="Next year"
              title="Next year"
              :disabled="!yearRange || year >= yearRange.last"
              @click="goToYear(year + 1)">
              <Icon :path="mdiChevronRight" />
            </button>
          </div>
          <button
            v-if="!list && total > 0n"
            type="button"
            class="button on-bar recap-share"
            :aria-label="
              sharing ? 'Creating recap image…' : 'Share recap image'
            "
            :aria-disabled="sharing"
            :aria-busy="sharing"
            @click="shareImage('hero')">
            <LoadingSpinner v-if="sharing" class="recap-share-icon" />
            <Icon
              v-else
              :path="mdiShareVariantOutline"
              :size="16"
              class="recap-share-icon" />
            <span v-if="sharing"
              >Creating<span class="recap-share-more"> image</span>…</span
            >
            <span v-else
              >Share<span class="recap-share-more"> recap image</span></span
            >
          </button>
        </div>
      </template>
      <template #meta>
        <RouterLink
          v-if="topArtist?.id"
          :to="itemLocation(catalog[1], topArtist.id, query)"
          >Your top artist of {{ year
          }}{{ data?.soFar ? " so far" : "" }}</RouterLink
        >
        <span v-if="topArtist">
          · {{ formatPlays(topArtist.total?.listens ?? 0n, locale) }}</span
        >
        <span v-else-if="data?.soFar">Year so far</span>
      </template>
    </PageHero>
    <p
      v-if="imageStatus && imageLocation === 'hero'"
      class="stats-error"
      role="alert">
      {{ imageStatus }}
    </p>
    <RouterLink
      v-if="list"
      class="insight-back"
      :to="{ name: 'recap', query: { year } }"
      >Back to {{ yearText }}</RouterLink
    >
    <div
      v-if="
        requestedYear &&
        isError &&
        ConnectError.from(error).code === Code.InvalidArgument
      "
      class="stats-error"
      role="alert">
      <p>{{ requestedYear }} is outside your listening history.</p>
      <button class="button" type="button" @click="goToYear(0)">
        Show latest recap
      </button>
    </div>
    <QueryState
      v-else
      subject="your annual recap"
      :pending="isPending"
      :failed="isError"
      :empty="total === 0n"
      :empty-state="emptyState"
      @retry="refetch">
      <template #loading>
        <div class="insight-skeleton">
          <template v-if="!list">
            <InsightSkeleton kind="strip" :count="4" />
            <InsightSkeleton kind="strip" :count="6" class="recap-answers" />
            <div class="insight-columns recap-tops">
              <InsightSkeletonSection
                v-for="kind in catalog"
                :key="kind.path"
                :title="`Top ${kind.path}`"
                :controls="1">
                <InsightSkeleton
                  kind="rows"
                  :round="kind.detail === 'artist'"
                  :full="rankingMetric === RankingMetric.DURATION" />
              </InsightSkeletonSection>
            </div>
            <InsightSkeletonSection title="Hours per month" :controls="1">
              <InsightSkeleton kind="note" />
              <InsightSkeleton kind="timeline" />
            </InsightSkeletonSection>
          </template>
          <div
            v-if="!list || list === 'changes'"
            :class="{ 'insight-columns': !list }">
            <InsightSkeletonSection
              v-for="kind in changeKinds"
              :key="kind"
              :controls="1">
              <InsightSkeleton
                kind="rows"
                :count="skeletonRows"
                :round="kind === 'artists'" />
            </InsightSkeletonSection>
          </div>
          <div :class="{ 'insight-columns': !list }">
            <InsightSkeletonSection
              v-if="!list || list === 'discoveries'"
              title="Best discoveries"
              :controls="1">
              <InsightSkeleton
                kind="rows"
                :count="skeletonRows"
                :round="discoveryTab === 'artists'" />
            </InsightSkeletonSection>
            <InsightSkeletonSection
              v-if="!list || list === 'hooked'"
              title="Hooked this year"
              :controls="2">
              <InsightSkeleton kind="list" :count="skeletonRows" />
            </InsightSkeletonSection>
          </div>
          <InsightSkeletonSection v-if="!list" :title="`Your ${yearText}`">
            <InsightSkeleton kind="text" :count="4" />
          </InsightSkeletonSection>
        </div>
      </template>
      <div
        class="insight-body"
        :class="{ 'insight-stale': isPlaceholderData }"
        :aria-busy="isPlaceholderData || undefined">
        <template v-if="!list">
          <StatStrip :stats="statValues" :locale="locale" />
          <StatStrip :stats="answers" :locale="locale" class="recap-answers" />
          <div class="insight-columns recap-tops">
            <InsightSection
              v-for="(rows, index) in [tracks, artists, data?.albums ?? []]"
              :key="catalog[index].path"
              :title="`Top ${catalog[index].path}`"
              :link="topLocation(catalog[index].path, query)"
              :link-label="`See all ${catalog[index].path}`">
              <RankRows
                :playback="playback"
                v-if="rows.length"
                :items="rows.slice(0, 5)"
                :catalog="catalog[index]"
                :metric="rankingMetric"
                :full="rankingMetric === RankingMetric.DURATION"
                :query="query"
                :locale="locale" />
              <p v-else class="stats-message">
                No ranked {{ catalog[index].path }} this year.
              </p>
            </InsightSection>
          </div>
          <InsightSection
            title="Hours per month"
            :link="busiest && dayTop(busiest.date)"
            link-label="Busiest day's top songs">
            <p v-if="peak?.durationMs" class="insight-note">
              Most in {{ dateLabel(peak.date, "month", locale) }}
            </p>
            <Timeline
              :points="charts.points"
              :bucket="charts.bucket"
              :locale="locale"
              :metric="RankingMetric.DURATION"
              bars />
          </InsightSection>
        </template>
        <template v-if="!list || list === 'changes'">
          <div v-if="hasPrevious" :class="{ 'insight-columns': !list }">
            <InsightSection
              v-for="kind in changeKinds"
              :key="kind"
              :title="`Top ${kind} since ${previousYear}`"
              :link="!list ? listLink('changes', kind) : undefined"
              :link-label="`See all ${kind} changes`">
              <template v-if="list" #controls
                ><InsightSelect
                  v-model="changesTab"
                  label="Rank changes catalog"
                  :options="choices"
              /></template>
              <RankRows
                :playback="playback"
                v-if="changeRows(kind).length"
                :items="changeRows(kind)"
                :catalog="catalog[kind === 'artists' ? 1 : 0]"
                :metric="rankingMetric"
                :full="rankingMetric === RankingMetric.DURATION"
                :query="query"
                :locale="locale" />
              <p v-else class="stats-message">
                No ranked {{ kind }} to compare.
              </p>
              <details
                v-if="changeRows(kind, true).length"
                class="insight-data">
                <summary>Dropped out of the rankings</summary>
                <RankRows
                  :playback="playback"
                  :items="changeRows(kind, true)"
                  :catalog="catalog[kind === 'artists' ? 1 : 0]"
                  :metric="rankingMetric"
                  :full="rankingMetric === RankingMetric.DURATION"
                  :query="{ period: 'year', at: `${previousYear}-01-01` }"
                  :locale="locale" />
              </details>
            </InsightSection>
          </div>
          <InsightSection v-else title="Ranking changes">
            <p class="stats-message">
              No plays in the comparison period in {{ previousYear }}.
            </p>
          </InsightSection>
        </template>
        <div :class="{ 'insight-columns': !list }">
          <InsightSection
            v-if="!list || list === 'discoveries'"
            title="Best discoveries"
            :link="
              !list && discoveries.length > 5
                ? listLink('discoveries', discoveryTab)
                : undefined
            "
            link-label="See all best discoveries">
            <template #controls
              ><PlaylistAction
                v-if="list === 'discoveries' && discoveryTab === 'songs'"
                :user="user"
                :pending="isPlaceholderData"
                :track-ids="discoveries.map(({ id }) => id)"
                label="Create playlist from best discoveries" />
              <InsightSelect
                v-model="discoveryTab"
                label="Best discoveries catalog"
                :options="choices"
            /></template>
            <RankRows
              :playback="playback"
              v-if="discoveries.length"
              :items="discoveries.slice(0, list ? undefined : 5)"
              :catalog="catalog[discoveryTab === 'artists' ? 1 : 0]"
              :query="query"
              :locale="locale" />
            <p v-else class="stats-message">
              No new {{ discoveryTab }} had enough repeat plays to appear here.
            </p>
          </InsightSection>
          <InsightSection
            v-if="!list || list === 'hooked'"
            title="Hooked this year"
            :link="
              !list && phases.length > 5
                ? listLink('hooked', phaseTab)
                : undefined
            "
            link-label="See all listening phases">
            <template #controls>
              <PlaylistAction
                v-if="phaseTab === 'songs'"
                :user="user"
                :pending="isPlaceholderData"
                :track-ids="
                  phases
                    .slice(0, list ? undefined : 5)
                    .map(({ item }) => item?.id ?? '')
                "
                label="Create playlist from hooked songs this year" />
              <InsightSelect
                v-model="phaseTab"
                label="Hooked catalog"
                :options="choices"
            /></template>
            <PhaseRows
              :phases="phases.slice(0, list ? undefined : 5)"
              :kind="catalog[phaseTab === 'artists' ? 1 : 0]"
              :query="query"
              :locale="locale"
              :empty="`No ${phaseTab} reached a listening phase this year.`" />
          </InsightSection>
        </div>
        <InsightSection
          v-if="!list"
          :title="`Your ${yearText}`"
          class="recap-letter">
          <p v-for="paragraph in letter" :key="paragraph">{{ paragraph }}</p>
          <div class="insight-controls">
            <button type="button" class="button" @click="copyLetter">
              Copy recap text
            </button>
            <button
              type="button"
              class="button"
              :aria-disabled="sharing"
              @click="shareImage('letter')">
              {{ sharing ? "Creating image…" : "Share recap image" }}
            </button>
            <span role="status">{{ copyStatus }}</span>
          </div>
          <p
            v-if="imageStatus && imageLocation === 'letter'"
            class="stats-error"
            role="alert">
            {{ imageStatus }}
          </p>
        </InsightSection>
      </div>
    </QueryState>
    <PlaybackFeedback :actions="playback" />
  </div>
</template>

<style scoped>
.recap-controls {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
.recap-step {
  inline-size: 32px;
  padding: 0;
  flex: none;
}
.recap-year-trigger {
  flex: 1;
  font-variant-numeric: tabular-nums;
}
.recap-year-trigger svg,
.recap-share-icon {
  flex: none;
  opacity: 0.75;
}
.recap-share {
  flex: none;
}
@media (max-width: 900px) {
  .recap-year {
    flex: 1;
    min-width: 0;
  }
  .recap-step {
    inline-size: 40px;
  }
}
/* The phone layout keeps both controls on one row. */
@media (max-width: 420px) {
  .recap-share-more {
    display: none;
  }
}
.recap-tops {
  --columns: 3;
}
.recap-answers {
  border-block-start: 0;
}
.recap-answers :deep(.stats-stat-value) {
  font-family: inherit;
  font-weight: 650;
  font-size: 19px;
}
.recap-letter p {
  max-inline-size: 65ch;
  line-height: 1.6;
}
.recap-letter .insight-controls {
  margin-block-start: 16px;
}
</style>
