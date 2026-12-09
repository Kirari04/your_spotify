<script setup lang="ts">
import { mdiPlay } from "@mdi/js";
import { computed } from "vue";

import Icon from "../components/Icon.vue";
import { artworkPlayLabel } from "./artwork";

// A track number that plays the track when clicked, for lists that show no
// artwork. Rows that contain it add the `playable-number-host` class so
// hovering anywhere on the row swaps the number for a play icon. It follows
// PlayableArtwork's label and touch badge.
const props = defineProps<{
  number: string;
  name: string;
  artists?: string | string[];
  busy?: boolean;
}>();
const emit = defineEmits<{ play: [] }>();
const label = computed(() => artworkPlayLabel(props.name, props.artists));

function play(event: MouseEvent) {
  // The number sits next to a row link.
  event.preventDefault();
  event.stopPropagation();
  if (!props.busy) emit("play");
}
</script>

<template>
  <button
    type="button"
    class="playable-number"
    :aria-label="label"
    :aria-disabled="busy || undefined"
    @click="play">
    <span class="playable-number-value num" aria-hidden="true">{{
      number
    }}</span>
    <span class="playable-number-play" aria-hidden="true">
      <Icon :path="mdiPlay" :size="20" />
    </span>
  </button>
</template>

<style>
.playable-number {
  display: grid;
  place-items: center;
  inline-size: 100%;
  block-size: 34px;
  padding: 0;
  border: 0;
  border-radius: var(--radius-s);
  background: transparent;
  color: var(--muted);
  font: inherit;
  cursor: pointer;
}
.playable-number[aria-disabled="true"] {
  cursor: progress;
}
.playable-number > * {
  grid-area: 1 / 1;
}
.playable-number-value {
  font-size: 12px;
}
.playable-number-play {
  display: grid;
  place-items: center;
  color: var(--text);
  opacity: 0;
}
.playable-number:focus-visible .playable-number-value {
  opacity: 0;
}
.playable-number:focus-visible .playable-number-play {
  opacity: 1;
}
@media (hover: hover) {
  .playable-number-host:hover .playable-number-value,
  .playable-number:hover .playable-number-value {
    opacity: 0;
  }
  .playable-number-host:hover .playable-number-play,
  .playable-number:hover .playable-number-play {
    opacity: 1;
  }
}
/* Touch screens have no hover, so a small badge beside the number marks
   tracks that play. */
@media (hover: none) {
  .playable-number {
    grid-template-columns: auto auto;
    justify-content: center;
    gap: 4px;
  }
  .playable-number > * {
    grid-area: auto;
  }
  .playable-number-play,
  .playable-number:focus-visible .playable-number-play {
    width: 16px;
    height: 16px;
    border-radius: 50%;
    background: var(--text);
    color: var(--bg);
    opacity: 1;
  }
  .playable-number-play svg {
    width: 12px;
    height: 12px;
  }
  .playable-number:focus-visible .playable-number-value {
    opacity: 1;
  }
}
@media (prefers-reduced-motion: no-preference) {
  .playable-number-value,
  .playable-number-play {
    transition: opacity var(--motion-fast) ease;
  }
}
</style>
