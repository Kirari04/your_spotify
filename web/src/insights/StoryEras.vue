<script setup lang="ts">
import { computed } from "vue";

import type {
  GetStoryResponse,
  ListeningEra,
} from "../gen/yourspotify/v1/insights_pb";
import { catalog, formatPlays, itemLocation } from "../statistics/model";
import StatsSection from "../statistics/StatsSection.vue";
import StoryArtwork from "./StoryArtwork.vue";
import { eraLabel, eraLocation, eraShare, monthIndex } from "./storyModel";

const props = defineProps<{ story: GetStoryResponse; locale?: string }>();
const [songs, artists] = catalog;

const artistEras = computed(() =>
  props.story.artistEras.flatMap((row) =>
    row.era && row.artist ? [{ ...row, era: row.era, artist: row.artist }] : [],
  ),
);
const genreEras = computed(() =>
  props.story.genreEras.flatMap((row) =>
    row.era ? [{ ...row, era: row.era }] : [],
  ),
);
const genreColors = computed(() => {
  const colors = new Map<string, string>();
  for (const { genre } of genreEras.value) {
    if (!colors.has(genre)) {
      colors.set(genre, `var(--series-${(colors.size % 8) + 1})`);
    }
  }
  return colors;
});
const first = computed(() => monthIndex(props.story.firstMonth));
const last = computed(() => monthIndex(props.story.lastMonth));
const months = computed(() => last.value - first.value + 1);
const years = computed(() => {
  if (!props.story.firstMonth || !props.story.lastMonth || months.value < 1)
    return [];
  const start = Math.floor(first.value / 12);
  return Array.from(
    { length: Math.floor(last.value / 12) - start + 1 },
    (_, index) => {
      const year = start + index;
      return {
        year,
        start: Math.max(first.value, year * 12),
        end: Math.min(last.value, year * 12 + 11),
      };
    },
  );
});

function span(start: number, end: number) {
  return {
    gridColumn: `${start - first.value + 1} / ${end - first.value + 2}`,
  };
}
function eraSpan(era: ListeningEra) {
  return span(monthIndex(era.firstMonth), monthIndex(era.lastMonth));
}
</script>

<template>
  <StatsSection title="Eras" class="story-rule">
    <p class="stats-message">
      Stretches of at least 3 months when one artist or genre clearly led your
      listening.
    </p>
    <div
      v-if="years.length && (artistEras.length || genreEras.length)"
      class="era-scroll">
      <div
        class="era-timeline"
        :style="{
          '--months': months,
          '--timeline-width': `${years.length * 52}px`,
        }">
        <span class="story-muted">Artists</span>
        <div class="era-lane">
          <RouterLink
            v-for="row in artistEras"
            :key="row.era.firstMonth"
            class="era-mark era-artist"
            :style="eraSpan(row.era)"
            :to="eraLocation(row.era)"
            :title="`${row.artist.name} · ${eraLabel(row.era, locale)}`">
            <StoryArtwork :item="row.artist" round />
            <span
              >{{ row.artist.name
              }}<span class="stats-sr-only">
                · {{ eraLabel(row.era, locale) }}</span
              ></span
            >
          </RouterLink>
        </div>
        <span></span>
        <div class="era-lane era-years" aria-hidden="true">
          <span
            v-for="year in years"
            :key="year.year"
            class="num"
            :style="span(year.start, year.end)"
            >{{ year.year }}</span
          >
        </div>
        <span class="story-muted">Genres</span>
        <div class="era-lane">
          <RouterLink
            v-for="row in genreEras"
            :key="row.era.firstMonth"
            class="era-mark era-genre"
            :style="{
              ...eraSpan(row.era),
              '--era-color': genreColors.get(row.genre),
            }"
            :to="eraLocation(row.era)"
            :title="`${row.genre} · ${eraLabel(row.era, locale)}`">
            <span
              >{{ row.genre
              }}<span class="stats-sr-only">
                · {{ eraLabel(row.era, locale) }}</span
              ></span
            >
          </RouterLink>
        </div>
      </div>
    </div>
    <p v-else class="stats-message">
      No artist or genre clearly led your listening for 3 months or more yet.
    </p>
  </StatsSection>
  <div
    v-if="artistEras.length || genreEras.length"
    class="stats-columns story-columns">
    <StatsSection title="Artist eras">
      <p v-if="!artistEras.length" class="stats-message">No artist eras yet.</p>
      <ul v-else class="story-list">
        <li
          v-for="row in [...artistEras].reverse()"
          :key="row.era.firstMonth"
          class="story-row">
          <StoryArtwork :item="row.artist" round />
          <div>
            <RouterLink
              class="story-link story-name"
              :to="itemLocation(artists, row.artist.id)"
              >{{ row.artist.name }}</RouterLink
            >
            <RouterLink
              class="story-link story-muted"
              :to="eraLocation(row.era)"
              >{{ eraLabel(row.era, locale) }}</RouterLink
            >
            <span class="story-muted">
              <template v-if="row.era.totalListens"
                >{{ eraShare(row.era, locale) }} of your listening</template
              >
              <template v-if="row.topTrack?.id">
                {{ row.era.totalListens ? " · mostly " : "Mostly " }}
                <RouterLink
                  class="story-link"
                  :to="itemLocation(songs, row.topTrack.id)"
                  >{{ row.topTrack.name }}</RouterLink
                >
              </template>
            </span>
          </div>
          <span class="num story-muted">{{
            formatPlays(row.era.listens, locale)
          }}</span>
        </li>
      </ul>
    </StatsSection>
    <StatsSection title="Genre eras">
      <p v-if="!genreEras.length" class="stats-message">No genre eras yet.</p>
      <ul v-else class="story-list">
        <li
          v-for="row in [...genreEras].reverse()"
          :key="row.era.firstMonth"
          class="story-row">
          <span class="era-faces">
            <StoryArtwork
              v-for="artist in row.artists.slice(0, 3)"
              :key="artist.id"
              :item="artist"
              round />
          </span>
          <div>
            <span class="story-name">{{ row.genre }}</span>
            <RouterLink
              class="story-link story-muted"
              :to="eraLocation(row.era)"
              >{{ eraLabel(row.era, locale) }}</RouterLink
            >
            <span class="story-muted">
              <template v-if="row.era.totalListens"
                >{{ eraShare(row.era, locale) }} of your listening{{
                  row.artists.length ? " · " : ""
                }}</template
              >
              <template v-for="(artist, index) in row.artists" :key="artist.id">
                {{ index ? ", " : ""
                }}<RouterLink
                  class="story-link"
                  :to="itemLocation(artists, artist.id)"
                  >{{ artist.name }}</RouterLink
                >
              </template>
            </span>
          </div>
          <span class="num story-muted">{{
            formatPlays(row.era.listens, locale)
          }}</span>
        </li>
      </ul>
    </StatsSection>
  </div>
</template>

<style scoped>
.era-scroll {
  overflow-x: auto;
  padding: 6px 4px 12px;
}
.era-timeline {
  display: grid;
  grid-template-columns: max-content minmax(var(--timeline-width), 1fr);
  gap: 5px 12px;
  align-items: center;
  margin-top: 6px;
}
.era-lane {
  display: grid;
  grid-template-columns: repeat(var(--months), minmax(0, 1fr));
  border-block-end: 1px solid var(--line);
  min-height: 34px;
  align-items: end;
}
.era-mark {
  position: relative;
  display: flex;
  align-items: center;
  gap: 5px;
  white-space: nowrap;
  min-width: 0;
  margin-inline: 1px;
  font-size: 12px;
  font-weight: 600;
  text-decoration: none;
  border-block-end: 5px solid var(--era-color, var(--tint));
  padding-block-end: 4px;
}
.era-mark > span:last-child {
  overflow: hidden;
  text-overflow: ellipsis;
}
.era-artist :deep(.story-artwork) {
  width: 23px;
  height: 23px;
  flex: none;
}
.era-artist {
  overflow: hidden;
}
.era-genre {
  padding: 4px 0;
  border-block-end: 0;
  border-block-start: 5px solid var(--era-color);
}
.era-years {
  min-height: 0;
  border: 0;
  text-align: center;
  color: var(--muted);
  font-size: 11px;
}
.era-years span:first-child {
  justify-self: start;
}
.era-years span:last-child:not(:first-child) {
  justify-self: end;
}
.era-faces {
  display: flex;
  width: 56px;
}
.era-faces :deep(.story-artwork) {
  width: 28px;
  height: 28px;
  border: 2px solid var(--bg);
}
.era-faces :deep(.story-artwork + .story-artwork) {
  margin-inline-start: -14px;
}
</style>
