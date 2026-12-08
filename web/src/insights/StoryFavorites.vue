<script setup lang="ts">
import { computed } from "vue";

import type {
  ForgottenFavorite,
  LoyalFavorite,
} from "../gen/yourspotify/v1/insights_pb";
import { formatPlays, itemLocation, type Catalog } from "../statistics/model";
import StoryArtwork from "./StoryArtwork.vue";
import { forgottenNote, loyalNote } from "./storyModel";

const props = defineProps<{
  items: (ForgottenFavorite | LoyalFavorite)[];
  catalog: Catalog;
  zone: string;
  locale?: string;
  firstMonth?: string;
  lastMonth?: string;
}>();

const rows = computed(() =>
  props.items.flatMap((row) => {
    if (!row.item) return [];
    const byYear =
      "years" in row
        ? new Map(
            row.years.map((year) => [
              Number(year.date.slice(0, 4)),
              year.total?.listens ?? 0n,
            ]),
          )
        : undefined;
    const years: { year: number; count: bigint }[] = [];
    if (byYear && props.firstMonth && props.lastMonth) {
      const end = Number(props.lastMonth.slice(0, 4));
      for (
        let year = Number(props.firstMonth.slice(0, 4));
        year <= end;
        year++
      ) {
        years.push({ year, count: byYear.get(year) ?? 0n });
      }
    }
    return [
      {
        item: row.item,
        note:
          "years" in row
            ? loyalNote(row, props.locale)
            : forgottenNote(row, props.zone, props.locale),
        years,
        max: Math.max(1, ...years.map(({ count }) => Number(count))),
      },
    ];
  }),
);
</script>

<template>
  <ol class="story-list">
    <li v-for="({ item, note, years, max }, index) in rows" :key="item.id">
      <RouterLink
        class="story-row favorite-row story-link"
        :to="itemLocation(catalog, item.id)">
        <span class="story-muted num rank" aria-hidden="true">{{
          index + 1
        }}</span>
        <StoryArtwork :item="item" :round="catalog.detail === 'artist'" />
        <span>
          <span class="story-name">{{ item.name || item.id }}</span>
          <span v-if="item.subtitle" class="story-muted">{{
            item.subtitle
          }}</span>
          <span v-if="note" class="story-muted">{{ note }}</span>
        </span>
        <span class="favorite-count">
          <span class="story-muted num">{{
            formatPlays(item.total?.listens ?? 0n, locale)
          }}</span>
          <span
            v-if="years.length"
            class="year-strip"
            role="img"
            :aria-label="
              years
                .map(
                  ({ year, count }) => `${year}: ${formatPlays(count, locale)}`,
                )
                .join(', ')
            ">
            <span
              v-for="{ year, count } in years"
              :key="year"
              :title="`${year}: ${formatPlays(count, locale)}`"
              :style="{ '--strength': `${(75 * Number(count)) / max}%` }"
              aria-hidden="true" />
          </span>
        </span>
      </RouterLink>
    </li>
  </ol>
</template>

<style scoped>
.favorite-row {
  grid-template-columns: 2ch auto minmax(0, 1fr) max-content;
}
.rank,
.favorite-count {
  text-align: end;
}
.year-strip {
  display: flex;
  justify-content: flex-end;
  flex-wrap: wrap;
  gap: 2px;
  max-width: 116px;
  margin-block-start: 3px;
}
.year-strip > span {
  width: 7px;
  height: 13px;
  border-radius: 2px;
  background: color-mix(in srgb, var(--tint-bar) var(--strength), var(--line));
}
@media (max-width: 600px) {
  .favorite-row {
    gap: 8px;
  }
  .year-strip {
    max-width: 55px;
    margin-inline-start: auto;
  }
}
</style>
