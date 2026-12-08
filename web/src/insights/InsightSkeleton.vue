<script setup lang="ts">
import SkeletonBlock from "../components/SkeletonBlock.vue";

import "../statistics/styles.css";
import "./styles.css";

// Placeholder shapes that match the insight layouts, so the page keeps its
// size when the answer arrives.
withDefaults(
  defineProps<{
    kind:
      | "strip"
      | "rows"
      | "chart"
      | "timeline"
      | "calendar"
      | "heatmap"
      | "list"
      | "genres"
      | "years"
      | "parts"
      | "story"
      | "phases"
      | "eras"
      | "anniversaries"
      | "note"
      | "text";
    count?: number;
    round?: boolean;
    full?: boolean;
  }>(),
  { count: 5 },
);

const bars = [46, 62, 38, 74, 55, 82, 66, 48, 71, 42, 58, 51];
// Vary text widths so the placeholder reads as content, not a grid.
const width = (index: number, base = 58, spread = 28) =>
  `${base + ((index * 37) % spread)}%`;
</script>

<template>
  <div v-if="kind === 'strip'" class="stats-strip" aria-hidden="true">
    <div v-for="index in count" :key="index">
      <SkeletonBlock class="sk-label" />
      <SkeletonBlock
        class="sk-value"
        :style="{ inlineSize: width(index, 46) }" />
      <SkeletonBlock
        class="sk-note"
        :style="{ inlineSize: width(index, 52) }" />
    </div>
  </div>

  <ol
    v-else-if="kind === 'rows'"
    class="stats-ranked"
    :class="{ 'stats-ranked-full': full }"
    aria-hidden="true">
    <li v-for="index in count" :key="index">
      <div class="stats-row sk-rank-row">
        <SkeletonBlock class="sk-rank" />
        <SkeletonBlock class="sk-cover" :class="{ 'sk-round': round }" />
        <span class="sk-lines">
          <SkeletonBlock
            class="sk-line"
            :style="{ inlineSize: width(index) }" />
          <SkeletonBlock
            class="sk-line sk-small"
            :style="{ inlineSize: width(index + 2, 32) }" />
        </span>
        <SkeletonBlock class="sk-value-cell" />
      </div>
    </li>
  </ol>

  <div v-else-if="kind === 'chart'" class="sk-chart-wrap" aria-hidden="true">
    <div class="insight-key sk-key">
      <SkeletonBlock v-for="index in Math.min(count, 3)" :key="index" />
    </div>
    <div class="insight-chart">
      <div class="insight-y-axis">
        <SkeletonBlock v-for="tick in 5" :key="tick" class="sk-tick" />
      </div>
      <div class="insight-plot insight-plot-dense">
        <div
          v-for="(height, index) in bars"
          :key="index"
          class="insight-chart-column">
          <div class="insight-bars">
            <SkeletonBlock
              class="sk-bar"
              :style="{ blockSize: `${height}%` }" />
          </div>
        </div>
      </div>
    </div>
    <SkeletonBlock class="sk-line sk-small sk-summary" />
  </div>

  <SkeletonBlock v-else-if="kind === 'timeline'" class="stats-chart sk-plot" />

  <div v-else-if="kind === 'calendar'" class="sk-calendar" aria-hidden="true">
    <div v-for="index in count" :key="index">
      <SkeletonBlock class="sk-line sk-small sk-month" />
      <div class="sk-calendar-month">
        <SkeletonBlock v-for="cell in 35" :key="cell" />
      </div>
    </div>
  </div>

  <div v-else-if="kind === 'heatmap'" class="sk-heatmap" aria-hidden="true">
    <span></span>
    <SkeletonBlock
      v-for="hour in 4"
      :key="`h${hour}`"
      class="sk-line sk-small sk-hour" />
    <template v-for="day in 7" :key="day">
      <SkeletonBlock class="sk-line sk-small sk-day" />
      <SkeletonBlock class="sk-heatmap-row" />
    </template>
  </div>

  <ol
    v-else-if="kind === 'list'"
    class="insight-list sk-list"
    aria-hidden="true">
    <li v-for="index in count" :key="index">
      <SkeletonBlock
        class="sk-line"
        :style="{ inlineSize: width(index, 44) }" />
      <SkeletonBlock
        class="sk-line sk-small"
        :style="{ inlineSize: width(index + 1, 30) }" />
    </li>
  </ol>

  <div v-else-if="kind === 'genres'" aria-hidden="true">
    <SkeletonBlock class="sk-line sk-small sk-intro" />
    <ul class="sk-genres">
      <li v-for="index in count" :key="index">
        <span class="sk-genre-line">
          <SkeletonBlock
            class="sk-line"
            :style="{ inlineSize: width(index) }" />
          <span class="sk-track">
            <SkeletonBlock
              :style="{ inlineSize: `${100 - index * (70 / count)}%` }" />
          </span>
          <SkeletonBlock class="sk-line sk-small" />
        </span>
        <SkeletonBlock
          class="sk-line sk-small sk-genre-artists"
          :style="{ inlineSize: width(index + 3, 34) }" />
      </li>
    </ul>
  </div>

  <ol v-else-if="kind === 'years'" class="sk-years" aria-hidden="true">
    <li v-for="index in count" :key="index">
      <SkeletonBlock class="sk-line" />
      <span class="sk-lines">
        <SkeletonBlock
          class="sk-line"
          :style="{ inlineSize: width(index, 48) }" />
        <SkeletonBlock
          class="sk-line sk-small"
          :style="{ inlineSize: width(index + 2, 30) }" />
      </span>
      <SkeletonBlock class="sk-line sk-small sk-count" />
    </li>
  </ol>

  <div v-else-if="kind === 'parts'" class="sk-parts" aria-hidden="true">
    <div v-for="index in count" :key="index">
      <SkeletonBlock class="sk-line sk-heading" />
      <SkeletonBlock class="sk-line sk-small sk-intro" />
      <ol class="stats-ranked">
        <li v-for="row in full ? 10 : 5" :key="row">
          <div class="stats-row sk-rank-row">
            <SkeletonBlock class="sk-rank" />
            <SkeletonBlock class="sk-cover" :class="{ 'sk-round': round }" />
            <span class="sk-lines">
              <SkeletonBlock
                class="sk-line"
                :style="{ inlineSize: width(row) }" />
            </span>
            <SkeletonBlock class="sk-value-cell" />
          </div>
        </li>
      </ol>
    </div>
  </div>

  <ol
    v-else-if="kind === 'story' || kind === 'phases'"
    class="story-list"
    aria-hidden="true">
    <li
      v-for="index in count"
      :key="index"
      class="story-row"
      :class="kind === 'story' ? 'sk-story' : 'sk-phase'">
      <SkeletonBlock v-if="kind === 'story'" class="sk-rank" />
      <SkeletonBlock class="sk-art" :class="{ 'sk-round': round }" />
      <span class="sk-lines">
        <SkeletonBlock
          class="sk-line"
          :style="{ inlineSize: width(index, 46) }" />
        <SkeletonBlock
          class="sk-line sk-small"
          :style="{ inlineSize: width(index + 2, 56) }" />
      </span>
      <SkeletonBlock
        v-if="kind === 'story'"
        class="sk-line sk-small sk-count" />
      <span v-else class="sk-phase-length">
        <SkeletonBlock :style="{ inlineSize: width(index, 30, 60) }" />
        <SkeletonBlock class="sk-line sk-small" />
      </span>
    </li>
  </ol>

  <div v-else-if="kind === 'eras'" class="sk-eras" aria-hidden="true">
    <template v-for="lane in 2" :key="lane">
      <SkeletonBlock class="sk-line sk-small sk-lane-label" />
      <div class="sk-lane">
        <SkeletonBlock
          v-for="(start, index) in lane === 1 ? [2, 26, 52] : [8, 40, 70]"
          :key="index"
          :style="{ insetInlineStart: `${start}%`, inlineSize: '18%' }" />
      </div>
    </template>
  </div>

  <ol
    v-else-if="kind === 'anniversaries'"
    class="story-list"
    aria-hidden="true">
    <li v-for="index in count" :key="index" class="sk-anniversary">
      <span class="sk-when">
        <SkeletonBlock class="sk-line" />
        <SkeletonBlock class="sk-line sk-small" />
      </span>
      <SkeletonBlock class="sk-art sk-anniversary-cover" />
      <span class="sk-lines">
        <SkeletonBlock
          class="sk-line"
          :style="{ inlineSize: width(index, 40) }" />
        <SkeletonBlock
          class="sk-line sk-small"
          :style="{ inlineSize: width(index + 1, 26) }" />
      </span>
      <SkeletonBlock class="sk-line sk-small sk-counts" />
    </li>
  </ol>

  <SkeletonBlock
    v-else-if="kind === 'note'"
    class="sk-line sk-small sk-intro"
    :style="{ inlineSize: full ? '62%' : '38%' }" />

  <div v-else class="sk-text" aria-hidden="true">
    <SkeletonBlock
      v-for="index in count"
      :key="index"
      class="sk-line"
      :style="{ inlineSize: index === count ? '46%' : '100%' }" />
  </div>
</template>

<style scoped>
.sk-line,
.sk-label,
.sk-value,
.sk-note,
.sk-rank,
.sk-value-cell,
.sk-tick {
  display: block;
  block-size: 0.85em;
  border-radius: 4px;
}
.sk-small {
  block-size: 0.7em;
}
.sk-lines {
  display: grid;
  gap: 7px;
  min-inline-size: 0;
}

/* Stat strip: label 12px, value 24px, note 12px. */
.sk-label {
  inline-size: 46%;
  block-size: 10px;
  margin-block: 2px 4px;
}
.sk-value {
  block-size: 22px;
  margin-block: 6px 8px;
}
.sk-note {
  block-size: 10px;
}

.sk-rank {
  justify-self: end;
  inline-size: 1.4ch;
  block-size: 10px;
}
/* SkeletonBlock roots carry aria-hidden and render as spans. */
span[aria-hidden="true"] {
  display: block;
}
.sk-cover {
  inline-size: 34px;
  block-size: 34px;
}
.stats-ranked-full .sk-cover {
  inline-size: 42px;
  block-size: 42px;
}
.sk-art {
  inline-size: 40px;
  block-size: 40px;
}
.sk-round {
  border-radius: 50%;
}
.sk-value-cell {
  inline-size: 4.5ch;
  block-size: 10px;
}
.stats-ranked-full .sk-rank-row {
  grid-template-columns: 3ch 42px minmax(0, 1fr) max-content;
}

.sk-key {
  gap: 4px 14px;
}
.sk-key > * {
  display: block;
  inline-size: 72px;
  block-size: 10px;
}
.sk-chart-wrap .insight-y-axis {
  transform: none;
  justify-content: space-between;
  block-size: var(--plot-height);
}
.sk-tick {
  inline-size: 3ch;
  block-size: 8px;
}
.sk-bar {
  display: block;
  flex: 1;
  max-inline-size: 48px;
  border-radius: 3px 3px 0 0;
}
.sk-summary {
  inline-size: 84px;
}
.sk-plot {
  display: block;
}

.sk-calendar {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(100px, 1fr));
  gap: 12px;
}
.sk-month {
  inline-size: 3.5em;
  margin-block: 2px 7px;
}
.sk-calendar-month {
  display: grid;
  grid-template-rows: repeat(7, 1fr);
  grid-auto-flow: column;
  grid-auto-columns: minmax(12px, 1fr);
  gap: 3px;
}
.sk-calendar-month > * {
  display: block;
  min-block-size: 15px;
  border-radius: 2px;
}

.sk-heatmap {
  display: grid;
  grid-template-columns: 36px repeat(4, minmax(0, 1fr));
  gap: 4px 2px;
  align-items: center;
}
.sk-hour {
  inline-size: 2ch;
}
.sk-day {
  inline-size: 3ch;
}
.sk-heatmap-row {
  display: block;
  grid-column: 2 / -1;
  block-size: 16px;
  border-radius: 2px;
}

.sk-list > li {
  display: grid;
  gap: 8px;
}

.sk-intro {
  inline-size: 62%;
  margin-block: 8px 14px;
}

.sk-genres,
.sk-years {
  list-style: none;
  padding: 0;
  margin: 0;
}
.sk-genres li {
  padding: 7px 0;
  border-block-end: 1px solid var(--line);
}
.sk-genre-line {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(32px, 1.5fr) 4.6em;
  gap: 8px;
  align-items: center;
}
.sk-track {
  display: block;
  block-size: 4px;
  border-radius: 2px;
  background: var(--line);
}
.sk-track > * {
  display: block;
  block-size: 100%;
  border-radius: inherit;
}
.sk-genre-artists {
  margin-block-start: 8px;
}
.sk-years li {
  display: grid;
  grid-template-columns: 3.2em minmax(0, 1fr) max-content;
  gap: 8px;
  align-items: center;
  padding: 8px 0;
}
.sk-years li + li {
  border-block-start: 1px solid var(--line);
}
.sk-count {
  inline-size: 4ch;
}

.sk-parts {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 220px), 1fr));
  gap: 16px;
}
.sk-heading {
  inline-size: 40%;
  block-size: 15px;
  margin-block-start: 2px;
}

.sk-story {
  grid-template-columns: 2ch auto minmax(0, 1fr) max-content;
}
.sk-phase {
  grid-template-columns: auto minmax(0, 1fr) minmax(128px, 24%);
}
.sk-phase-length {
  display: grid;
  grid-template-columns: minmax(28px, 1fr) 6ch;
  align-items: center;
  gap: 8px;
}
.sk-phase-length > :first-child {
  display: block;
  block-size: 6px;
  border-radius: 4px;
}

.sk-eras {
  display: grid;
  grid-template-columns: max-content minmax(0, 1fr);
  gap: 5px 12px;
  align-items: center;
  margin: 12px 4px 18px;
}
.sk-lane-label {
  inline-size: 7ch;
}
.sk-lane {
  position: relative;
  block-size: 34px;
  border-block-end: 1px solid var(--line);
}
.sk-lane > * {
  position: absolute;
  inset-block-end: 4px;
  display: block;
  block-size: 18px;
}

.sk-anniversary {
  display: grid;
  grid-template-columns: 180px auto minmax(0, 1fr) max-content;
  gap: 18px;
  align-items: center;
  padding-block: 12px;
}
.sk-when {
  display: grid;
  gap: 8px;
}
.sk-when > :first-child {
  inline-size: 9ch;
}
.sk-anniversary-cover {
  inline-size: 64px;
  block-size: 64px;
}
.sk-counts {
  inline-size: 18ch;
}

.sk-text {
  display: grid;
  gap: 12px;
  max-inline-size: 65ch;
  margin-block: 14px;
}

@media (max-width: 900px) {
  .sk-anniversary {
    grid-template-columns: auto minmax(0, 1fr);
    gap: 8px 14px;
  }
  .sk-when {
    grid-column: 1 / -1;
    display: flex;
    gap: 10px;
    align-items: center;
  }
  .sk-anniversary-cover {
    inline-size: 56px;
    block-size: 56px;
  }
  .sk-counts {
    grid-column: 2;
  }
}

@media (max-width: 600px) {
  .sk-phase {
    grid-template-columns: auto minmax(0, 1fr);
    row-gap: 3px;
  }
  .sk-phase-length {
    grid-column: 2;
    inline-size: min(100%, 190px);
  }
  .sk-story {
    gap: 8px;
  }
}
</style>
