<script setup lang="ts">
import { computed } from "vue";
import { useRoute } from "vue-router";

import PageHero from "../components/PageHero.vue";
import { useScrollPagination } from "../components/useScrollPagination";
import { RankingMetric } from "../gen/yourspotify/v1/statistics_pb";
import { isSpotifyTrack, usePlaybackActions } from "../playback/actions";
import PlaybackFeedback from "../playback/PlaybackFeedback.vue";
import TrackActionMenu from "../playback/TrackActionMenu.vue";
import { useEmptyPeriod } from "./emptyPeriod";
import { catalog, formatDuration, formatPlays } from "./model";
import { useStatistics, useTopPages } from "./queries";
import QueryState from "./QueryState.vue";
import RankRows from "./RankRows.vue";
import { useStatisticsLinks } from "./share";
import StatsPeriod from "./StatsPeriod.vue";
import StatsSection from "./StatsSection.vue";
import StatsSkeleton from "./StatsSkeleton.vue";

const route = useRoute();
const context = useStatistics("all", RankingMetric.LISTENS, true);
const { locale, query, metric, changeMetric, shared } = context;
const { topLocation, itemLocation } = useStatisticsLinks();
const playback = usePlaybackActions(() => context.user.value);
const category = computed(
  () => catalog.find((item) => item.path === route.params.kind) ?? catalog[0],
);
const top = useTopPages(context, () => category.value, 50);
const pageEnd = useScrollPagination(top, () => context.enabled.value);
const items = computed(() => {
  const seen = new Set<string>();
  return (top.data.value?.pages.flatMap((page) => page.items) ?? []).filter(
    (item) => {
      if (seen.has(item.id)) return false;
      seen.add(item.id);
      return true;
    },
  );
});
const lead = computed(() => items.value[0]);
const emptyState = useEmptyPeriod(context);
const empty = computed(() => top.isSuccess.value && !lead.value);
const trackIds = computed(() =>
  category.value.detail === "song"
    ? items.value.map((item) => item.id).filter(isSpotifyTrack)
    : [],
);
const trackActions = computed(
  () => playback.enabled.value && trackIds.value.length > 0,
);
const title = computed(() => `Top ${category.value.label.toLowerCase()}`);
// Earlier figures stay on screen while a new period or metric loads.
const refreshing = computed(() => top.isPlaceholderData.value);
const tabQuery = computed(() => ({
  ...query.value,
  metric: route.query.metric,
}));
</script>

<template>
  <div class="stats-page">
    <PageHero
      :class="{
        'stats-artist-hero': category.detail === 'artist',
        'stats-busy': refreshing,
      }"
      :title="title"
      :name="lead?.name"
      :cover="lead?.imageUrl"
      :loading="top.isPending.value">
      <template #controls><StatsPeriod :context="context" /></template>
      <template v-if="lead" #meta>
        <RouterLink
          v-if="lead.id"
          class="stats-hero-link"
          :aria-label="`View ${lead.name}`"
          :to="itemLocation(category, lead.id, tabQuery)">
          {{
            lead.subtitle ||
            `${shared ? "Top" : "Your top"} ${category.singular.toLowerCase()}`
          }}
        </RouterLink>
        · {{ formatPlays(lead.total?.listens ?? 0n, locale) }} ·
        {{ formatDuration(lead.total?.durationMs ?? 0n, locale) }}
      </template>
    </PageHero>
    <nav class="stats-tabs" aria-label="Charts">
      <RouterLink
        v-for="tab in catalog"
        :key="tab.path"
        :to="topLocation(tab, tabQuery)"
        >{{ tab.label }}</RouterLink
      >
    </nav>
    <QueryState
      :subject="title.toLowerCase()"
      :pending="empty && refreshing"
      :waiting="top.isPending.value"
      :empty="empty"
      :empty-state="emptyState">
      <template #loading>
        <StatsSkeleton
          class="stats-section"
          kind="rows"
          :count="10"
          :round="category.detail === 'artist'"
          full />
      </template>
      <StatsSection :title="category.label" :busy="refreshing">
        <template v-if="trackActions" #controls>
          <button
            type="button"
            class="button"
            :disabled="refreshing"
            @click="
              playback.run(
                'playlist',
                trackIds,
                $event.currentTarget as HTMLElement,
                true,
              )
            ">
            Create playlist
          </button>
        </template>
        <div
          v-if="lead || top.isPending.value"
          class="stats-ranking-head"
          :class="{ 'ranking-with-actions': trackActions }"
          role="group"
          aria-label="Ranking metric">
          <span>{{ category.singular }}</span>
          <button
            type="button"
            :aria-pressed="metric === RankingMetric.LISTENS"
            @click="changeMetric(RankingMetric.LISTENS)">
            Plays
            <span aria-hidden="true">{{
              metric === RankingMetric.LISTENS ? "↓" : ""
            }}</span>
          </button>
          <button
            type="button"
            :aria-pressed="metric === RankingMetric.DURATION"
            @click="changeMetric(RankingMetric.DURATION)">
            Time
            <span aria-hidden="true">{{
              metric === RankingMetric.DURATION ? "↓" : ""
            }}</span>
          </button>
        </div>
        <QueryState
          :subject="title.toLowerCase()"
          :pending="top.isPending.value"
          :failed="top.isError.value && !lead"
          @retry="top.refetch()">
          <template #loading>
            <StatsSkeleton
              kind="rows"
              :count="10"
              :round="category.detail === 'artist'"
              full />
          </template>
          <RankRows
            :query="tabQuery"
            :items="items"
            :catalog="category"
            :locale="locale"
            :metric="metric"
            :playback="playback"
            full>
            <template v-if="trackActions" #actions="{ item }">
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
        <div
          v-if="top.hasNextPage.value"
          ref="pageEnd"
          aria-hidden="true"></div>
        <p class="sr-only" role="status">
          {{
            top.isFetchingNextPage.value
              ? `Loading ${category.label.toLowerCase()}…`
              : ""
          }}
        </p>
        <StatsSkeleton
          v-if="top.isFetchingNextPage.value"
          class="top-more"
          kind="rows"
          :count="3"
          :round="category.detail === 'artist'"
          full />
        <template v-else-if="top.isFetchNextPageError.value">
          <p class="stats-message" role="alert">
            Could not load more {{ category.label.toLowerCase() }}.
          </p>
          <button
            type="button"
            class="button"
            :disabled="top.isFetching.value"
            @click="top.fetchNextPage({ cancelRefetch: false })">
            Try again
          </button>
        </template>
      </StatsSection>
    </QueryState>
    <PlaybackFeedback :actions="playback" />
  </div>
</template>

<style scoped>
.ranking-with-actions {
  margin-inline-end: 40px;
}
.top-more {
  border-top: 1px solid var(--line);
}
</style>
