<script setup lang="ts">
import type { ListeningPhase } from "../gen/yourspotify/v1/insights_pb";
import type { PlaybackActions } from "../playback/actions";
import { catalog, itemLocation } from "../statistics/model";
import StoryArtwork from "./StoryArtwork.vue";
import { phaseNote, quantity } from "./storyModel";

defineProps<{
  phases: ListeningPhase[];
  longest: number;
  locale?: string;
  // Song artwork plays the song for the signed-in owner.
  playback?: PlaybackActions;
}>();
</script>

<template>
  <ol class="story-list">
    <li
      v-for="(phase, index) in phases"
      :key="`${phase.item?.id}:${phase.startDate}:${index}`"
      class="story-row phase playable-artwork-host">
      <StoryArtwork :item="phase.item" :playback="playback" />
      <div>
        <RouterLink
          v-if="phase.item?.id"
          class="story-name story-link"
          :to="itemLocation(catalog[0], phase.item.id)">
          {{ phase.item.name || phase.item.id }}
        </RouterLink>
        <span v-else class="story-name">Unknown song</span>
        <span v-if="phase.item?.subtitle" class="story-muted">{{
          phase.item.subtitle
        }}</span>
        <span class="story-muted">{{ phaseNote(phase, locale) }}</span>
      </div>
      <div class="story-muted phase-length">
        <span class="phase-track" aria-hidden="true">
          <span :style="{ width: `${(100 * phase.weeks) / longest}%` }"></span>
        </span>
        <span
          >{{ quantity(phase.weeks, "week", locale)
          }}{{ phase.ongoing ? " so far" : "" }}</span
        >
      </div>
    </li>
  </ol>
</template>

<style scoped>
.phase {
  grid-template-columns: auto minmax(0, 1fr) minmax(128px, 24%);
}
.phase-length {
  display: grid;
  grid-template-columns: minmax(28px, 1fr) auto;
  align-items: center;
  gap: 8px;
  white-space: nowrap;
}
.phase-track {
  background: var(--line);
  border-radius: 4px;
}
.phase-track > span {
  display: block;
  background: var(--tint);
  border-radius: inherit;
  height: 6px;
  transform-origin: left;
  animation: phase-grow 0.42s cubic-bezier(0.2, 0.7, 0.3, 1) backwards;
}
.phase-track > span:dir(rtl) {
  transform-origin: right;
}
@keyframes phase-grow {
  from {
    transform: scaleX(0);
  }
}
@media (prefers-reduced-motion: reduce) {
  .phase-track > span {
    animation: none;
  }
}
@media (max-width: 600px) {
  .phase {
    grid-template-columns: auto minmax(0, 1fr);
    row-gap: 3px;
  }
  .phase-length {
    grid-column: 2;
    width: min(100%, 190px);
  }
}
</style>
