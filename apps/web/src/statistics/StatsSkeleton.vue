<script setup lang="ts">
import SkeletonBlock from "../components/SkeletonBlock.vue";

// Placeholders drawn with the same grids as the content they stand in for,
// so the page keeps its shape when the data arrives.
const props = withDefaults(
  defineProps<{
    kind: "rows" | "strip" | "chart" | "heatmap" | "list" | "pattern";
    count?: number;
    full?: boolean;
    round?: boolean;
    affinity?: boolean;
    notes?: boolean;
  }>(),
  { count: 5 },
);
const widths = ["64%", "48%", "72%", "56%", "40%", "68%", "52%"];
const width = (index: number) => widths[index % widths.length];
const rows = () => Array.from({ length: props.count }, (_, index) => index);
</script>

<template>
  <ol
    v-if="kind === 'rows'"
    class="stats-ranked stats-skeleton"
    :class="{ 'stats-ranked-full': full }"
    aria-hidden="true">
    <li v-for="index in rows()" :key="index">
      <div class="stats-row">
        <SkeletonBlock class="stats-skeleton-rank" />
        <SkeletonBlock
          class="stats-row-cover"
          :class="{ 'stats-round': round }" />
        <span class="stats-row-name">
          <SkeletonBlock
            class="stats-skeleton-line"
            :style="{ inlineSize: width(index) }" />
          <SkeletonBlock
            v-if="!round"
            class="stats-skeleton-line stats-skeleton-small"
            :style="{ inlineSize: width(index + 3) }" />
        </span>
        <template v-if="full && !affinity">
          <SkeletonBlock class="stats-row-track" />
          <SkeletonBlock class="stats-skeleton-value stats-row-plays" />
          <SkeletonBlock class="stats-skeleton-value stats-row-time" />
        </template>
        <SkeletonBlock v-else class="stats-skeleton-value" />
      </div>
    </li>
  </ol>
  <div v-else-if="kind === 'strip'" class="stats-strip" aria-hidden="true">
    <div v-for="index in rows()" :key="index">
      <SkeletonBlock class="stats-skeleton-label" />
      <SkeletonBlock class="stats-skeleton-stat" />
      <SkeletonBlock v-if="notes" class="stats-skeleton-note" />
    </div>
  </div>
  <div v-else-if="kind === 'chart'" aria-hidden="true">
    <div class="stats-chart stats-skeleton-chart">
      <SkeletonBlock
        v-for="index in 18"
        :key="index"
        :style="{ blockSize: `${28 + ((index * 37) % 61)}%` }" />
    </div>
    <SkeletonBlock
      v-if="notes"
      class="stats-skeleton-line stats-skeleton-summary" />
  </div>
  <div
    v-else-if="kind === 'heatmap'"
    class="stats-skeleton-heatmap"
    aria-hidden="true">
    <template v-for="index in 7" :key="index">
      <SkeletonBlock class="stats-skeleton-day" />
      <SkeletonBlock class="stats-skeleton-hours" />
    </template>
  </div>
  <div v-else-if="kind === 'pattern'" aria-hidden="true">
    <SkeletonBlock class="stats-skeleton-line stats-skeleton-summary" />
    <SkeletonBlock class="stats-skeleton-pattern" />
  </div>
  <ul v-else class="stats-skeleton-list" aria-hidden="true">
    <li v-for="index in rows()" :key="index">
      <span>
        <SkeletonBlock
          class="stats-skeleton-line"
          :style="{ inlineSize: width(index) }" />
        <SkeletonBlock
          class="stats-skeleton-line stats-skeleton-small"
          :style="{ inlineSize: width(index + 2) }" />
      </span>
      <SkeletonBlock class="stats-skeleton-value" />
    </li>
  </ul>
</template>
