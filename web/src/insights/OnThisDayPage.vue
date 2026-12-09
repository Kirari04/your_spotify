<script setup lang="ts">
import { computed } from "vue";

import PageHero from "../components/PageHero.vue";
import type { ListeningAnniversary } from "../gen/yourspotify/v1/insights_pb";
import { usePlaybackActions } from "../playback/actions";
import { canPlayArtwork } from "../playback/artwork";
import PlaybackFeedback from "../playback/PlaybackFeedback.vue";
import { catalog, formatPlays, itemLocation } from "../statistics/model";
import QueryState from "../statistics/QueryState.vue";
import StatsSection from "../statistics/StatsSection.vue";
import InsightSkeleton from "./InsightSkeleton.vue";
import StoryArtwork from "./StoryArtwork.vue";
import { calendarLabel, quantity, topLocation } from "./storyModel";
import { useOnThisDay, useStorySession } from "./storyQueries";

import "./story.css";

const context = useStorySession();
const { locale } = context;
const playback = usePlaybackActions(() => context.user.value);
const { data, isPending, isError, refetch } = useOnThisDay(context);
const today = computed(() => data.value?.date || context.day.value);
const label = computed(() =>
  calendarLabel(today.value, { month: "long", day: "numeric" }, locale.value),
);
const anniversaries = computed(() =>
  [...(data.value?.anniversaries ?? [])].sort((a, b) =>
    b.date.localeCompare(a.date),
  ),
);
const first = computed(() => anniversaries.value[0]);
const lead = computed(() => first.value?.favoriteTrack);
const song = catalog[0];

function counts(year: ListeningAnniversary) {
  const repeats = year.favoriteTrack?.total?.listens ?? 0n;
  if (repeats > 1n)
    return `played ${repeats.toLocaleString(locale.value)} times · ${formatPlays(year.listens, locale.value)} that day`;
  if (year.listens === 1n) return "the only play that day";
  return `${repeats === 1n ? "first of " : ""}${formatPlays(year.listens, locale.value)} that day`;
}
</script>

<template>
  <div class="stats-page story-page">
    <PageHero
      class="story-lead"
      title="On this day"
      :name="lead?.name"
      :cover="lead?.imageUrl"
      :to="lead?.id ? itemLocation(song, lead.id) : undefined"
      :loading="isPending"
      :empty="
        data && !anniversaries.length
          ? `Nothing played on ${label} in earlier years`
          : undefined
      ">
      <template v-if="first && lead" #meta>
        {{ label }} in {{ first.date.slice(0, 4)
        }}{{ lead.subtitle ? ` · ${lead.subtitle}` : "" }}
      </template>
    </PageHero>
    <StatsSection :title="data ? `${label} in earlier years` : 'Earlier years'">
      <QueryState
        :pending="isPending"
        :failed="isError"
        subject="listening anniversaries"
        @retry="refetch()">
        <template #loading>
          <InsightSkeleton kind="anniversaries" :count="4" />
        </template>
        <ol v-if="anniversaries.length" class="story-list anniversaries">
          <li
            v-for="year in anniversaries"
            :key="year.date"
            class="anniversary playable-artwork-host">
            <div class="anniversary-when">
              <strong
                >{{
                  quantity(
                    Number(today.slice(0, 4)) - Number(year.date.slice(0, 4)),
                    "year",
                    locale,
                  )
                }}
                ago</strong
              >
              <RouterLink
                class="story-muted story-link"
                :to="topLocation('songs', year.date)">
                <time :datetime="year.date">{{
                  calendarLabel(year.date, { dateStyle: "full" }, locale)
                }}</time>
              </RouterLink>
            </div>
            <StoryArtwork
              v-if="canPlayArtwork(playback, year.favoriteTrack?.id)"
              class="anniversary-cover"
              :item="year.favoriteTrack"
              :playback="playback" />
            <RouterLink
              v-else
              class="anniversary-cover"
              :to="topLocation('songs', year.date)"
              :aria-label="`Top songs of ${calendarLabel(year.date, { dateStyle: 'full' }, locale)}`">
              <StoryArtwork :item="year.favoriteTrack" />
            </RouterLink>
            <div>
              <RouterLink
                v-if="year.favoriteTrack?.id"
                class="story-link story-name"
                :to="itemLocation(song, year.favoriteTrack.id)">
                {{ year.favoriteTrack.name || year.favoriteTrack.id }}
              </RouterLink>
              <span v-else class="story-name">Unknown song</span>
              <span v-if="year.favoriteTrack?.subtitle" class="story-muted">{{
                year.favoriteTrack.subtitle
              }}</span>
            </div>
            <span class="story-muted anniversary-counts">{{
              counts(year)
            }}</span>
          </li>
        </ol>
      </QueryState>
    </StatsSection>
    <PlaybackFeedback :actions="playback" />
  </div>
</template>

<style scoped>
.anniversaries {
  max-width: 980px;
}
.anniversary {
  display: grid;
  grid-template-columns: 180px auto minmax(0, 1fr) max-content;
  gap: 18px;
  align-items: center;
  padding-block: 12px;
}
.anniversary-cover {
  border-radius: var(--radius-s);
}
.anniversary :deep(.story-artwork) {
  width: 64px;
  height: 64px;
}
@media (max-width: 900px) {
  .anniversary {
    grid-template-columns: auto minmax(0, 1fr);
    gap: 5px 14px;
  }
  .anniversary-when {
    grid-column: 1 / -1;
    display: flex;
    flex-wrap: wrap;
    gap: 4px 10px;
    align-items: baseline;
  }
  .anniversary :deep(.story-artwork) {
    width: 56px;
    height: 56px;
  }
  .anniversary-counts {
    grid-column: 2;
  }
}
</style>
