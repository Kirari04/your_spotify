<script setup lang="ts">
import { mdiPlay } from "@mdi/js";
import { computed } from "vue";

import Icon from "../components/Icon.vue";
import { artworkPlayLabel } from "./artwork";

// Song artwork that plays the song when clicked. Rows that contain it add
// the `playable-artwork-host` class so hovering anywhere on the row shows
// the play overlay. Without playback the artwork is decorative, or opens
// `href` when one is given.
const props = defineProps<{
  name: string;
  artists?: string | string[];
  playable: boolean;
  busy?: boolean;
  href?: string;
}>();
const emit = defineEmits<{ play: [] }>();
const label = computed(() => artworkPlayLabel(props.name, props.artists));

function play(event: MouseEvent) {
  // The artwork can sit next to a row link or inside a selectable row.
  event.preventDefault();
  event.stopPropagation();
  if (!props.busy) emit("play");
}
</script>

<template>
  <button
    v-if="playable"
    type="button"
    class="playable-artwork"
    :aria-label="label"
    :aria-disabled="busy || undefined"
    @click="play">
    <slot />
    <span class="playable-artwork-play" aria-hidden="true">
      <Icon :path="mdiPlay" :size="22" />
    </span>
  </button>
  <a
    v-else-if="href"
    class="playable-artwork"
    :href="href"
    target="_blank"
    rel="noopener noreferrer"
    :aria-label="`Open ${name.trim() || 'Unknown track'} in Spotify`"
    @click.stop>
    <slot />
    <span class="playable-artwork-play" aria-hidden="true">
      <Icon :path="mdiPlay" :size="22" />
    </span>
  </a>
  <span v-else class="playable-artwork" aria-hidden="true"><slot /></span>
</template>

<style>
.playable-artwork {
  position: relative;
  display: grid;
  place-items: center;
  padding: 0;
  border: 0;
  overflow: hidden;
}
.playable-artwork > * {
  grid-area: 1 / 1;
}
button.playable-artwork {
  cursor: pointer;
}
button.playable-artwork[aria-disabled="true"] {
  cursor: progress;
}
.playable-artwork-play {
  position: absolute;
  inset: 0;
  display: grid;
  place-items: center;
  background: rgb(0 0 0 / 45%);
  color: #fff;
  opacity: 0;
}
.playable-artwork-play svg {
  width: min(22px, 60%);
  height: min(22px, 60%);
  filter: drop-shadow(0 1px 2px rgb(0 0 0 / 50%));
}
.playable-artwork-host:hover .playable-artwork-play,
.playable-artwork:hover .playable-artwork-play,
.playable-artwork:focus-visible .playable-artwork-play {
  opacity: 1;
}
/* Touch screens have no hover, so a small badge marks artwork that plays. */
@media (hover: none) {
  .playable-artwork-play {
    inset: auto 2px 2px auto;
    width: 16px;
    height: 16px;
    border-radius: 50%;
    background: rgb(0 0 0 / 60%);
    opacity: 1;
  }
  .playable-artwork-play svg {
    width: 12px;
    height: 12px;
    filter: none;
  }
  .playable-artwork:focus-visible .playable-artwork-play {
    inset: 0;
    width: auto;
    height: auto;
    border-radius: 0;
    background: rgb(0 0 0 / 45%);
  }
  .playable-artwork:focus-visible .playable-artwork-play svg {
    width: min(22px, 60%);
    height: min(22px, 60%);
  }
}
@media (prefers-reduced-motion: no-preference) {
  .playable-artwork-play {
    transition: opacity var(--motion-fast) ease;
  }
}
</style>
