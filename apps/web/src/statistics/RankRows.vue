<script setup lang="ts">
import { ref, watch } from "vue";
import { RouterLink, type LocationQueryRaw } from "vue-router";

import {
  RankingMetric,
  type RankedItem,
} from "../gen/yourspotify/v1/statistics_pb";
import {
  formatDuration,
  formatSpokenDuration,
  metricValue,
  type Catalog,
} from "./model";
import { useStatisticsLinks } from "./share";

const props = defineProps<{
  items: RankedItem[];
  catalog: Catalog;
  locale?: string;
  full?: boolean;
  affinity?: boolean;
  metric?: RankingMetric;
  query?: LocationQueryRaw;
}>();
const { itemLocation } = useStatisticsLinks();
const errors = ref(new Set<string>());
// Artwork fades in over the initial once it has loaded.
const loaded = ref(new Set<string>());
watch(
  () => props.items,
  () => {
    errors.value.clear();
  },
);

function share(item: RankedItem) {
  const max = metricValue(
    props.items[0]?.total,
    props.metric ?? RankingMetric.LISTENS,
  );
  const value = metricValue(item.total, props.metric ?? RankingMetric.LISTENS);
  return max > 0n ? Math.min(Number(value) / Number(max), 1) : 0;
}
</script>

<template>
  <ol
    role="list"
    class="stats-ranked"
    :class="{
      'stats-ranked-full': full,
      'stats-ranked-by-time': metric === RankingMetric.DURATION,
    }">
    <li
      v-for="(item, index) in items"
      :key="item.id"
      :class="{ 'rank-with-actions': $slots.actions }">
      <component
        :is="item.id ? RouterLink : 'div'"
        class="stats-row"
        v-bind="item.id ? { to: itemLocation(catalog, item.id, query) } : {}">
        <span class="stats-row-rank num" aria-hidden="true">{{
          index + 1
        }}</span>
        <span
          class="stats-row-cover"
          :class="{ 'stats-round': catalog.detail === 'artist' }"
          aria-hidden="true">
          <span>{{ item.name.slice(0, 1).toUpperCase() }}</span>
          <img
            v-if="item.imageUrl && !errors.has(item.id)"
            :src="item.imageUrl"
            alt=""
            loading="lazy"
            :class="{ 'stats-loaded': loaded.has(item.imageUrl) }"
            @load="loaded.add(item.imageUrl)"
            @error="errors.add(item.id)" />
        </span>
        <span class="stats-row-name">
          <strong>{{
            item.name || item.id || `Unknown ${catalog.singular.toLowerCase()}`
          }}</strong>
          <small v-if="item.subtitle">{{ item.subtitle }}</small>
        </span>
        <span v-if="affinity" class="stats-row-value num">
          {{
            item.score.toLocaleString(locale, {
              style: "percent",
              maximumFractionDigits: 1,
            })
          }}
          <span class="stats-sr-only"> affinity</span>
        </span>
        <template v-else>
          <span v-if="full" class="stats-row-track" aria-hidden="true">
            <span :style="{ inlineSize: `${share(item) * 100}%` }"></span>
          </span>
          <span class="stats-row-value stats-row-plays num">
            {{ (item.total?.listens ?? 0n).toLocaleString(locale) }}
            <span class="stats-sr-only">
              {{ item.total?.listens === 1n ? " play" : " plays" }}
            </span>
          </span>
          <span v-if="full" class="stats-row-value stats-row-time num">
            <span aria-hidden="true">{{
              formatDuration(item.total?.durationMs ?? 0n, locale)
            }}</span>
            <span class="stats-sr-only">
              {{ formatSpokenDuration(item.total?.durationMs ?? 0n, locale) }}
              listened
            </span>
          </span>
        </template>
      </component>
      <slot name="actions" :item="item" />
    </li>
  </ol>
</template>

<style scoped>
.rank-with-actions {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 40px;
  align-items: center;
}
</style>
