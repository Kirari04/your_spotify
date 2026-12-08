<script setup lang="ts">
import {
  mdiPause,
  mdiPlay,
  mdiRepeat,
  mdiRepeatOnce,
  mdiShuffleVariant,
  mdiSkipNext,
  mdiSkipPrevious,
} from "@mdi/js";
import { SliderRange, SliderRoot, SliderThumb, SliderTrack } from "reka-ui";
import { computed, onBeforeUnmount, ref, watch } from "vue";

import Icon from "../components/Icon.vue";
import { PlayerItemKind, RepeatMode } from "../gen/yourspotify/v1/playback_pb";
import { formatPosition, nextRepeat, type Player } from "./player";

const props = defineProps<{ player: Player; large?: boolean }>();
const { snapshot, position, control } = props.player;

const state = computed(() => snapshot.value?.state);
const disallows = computed(() => state.value?.disallows);
const locked = computed(
  () =>
    !state.value ||
    state.value.device?.restricted ||
    state.value.item?.kind === PlayerItemKind.AD,
);
const duration = computed(() => state.value?.item?.durationMs ?? 0);

// The thumb follows a drag or key press until Spotify confirms the seek.
const draft = ref<number>();
const shown = computed(() =>
  Math.min(draft.value ?? position.value, duration.value || Infinity),
);
let seekTimer: number | undefined;
function cancelSeek() {
  window.clearTimeout(seekTimer);
  seekTimer = undefined;
  draft.value = undefined;
}
onBeforeUnmount(cancelSeek);
watch(() => state.value?.item?.id, cancelSeek);

function preview(value: number[] | undefined) {
  if (value?.length) draft.value = value[0];
}

function commitSeek(value: number[]) {
  window.clearTimeout(seekTimer);
  const target = Math.round(value[0] ?? 0);
  draft.value = target;
  // Arrow keys commit each step, so send only where the user settles.
  const timer = window.setTimeout(async () => {
    await control({ case: "seekPositionMs", value: target });
    if (seekTimer === timer) cancelSeek();
  }, 350);
  seekTimer = timer;
}

const playLabel = computed(() => (state.value?.playing ? "Pause" : "Play"));
const playDisabled = computed(
  () =>
    locked.value ||
    (state.value?.playing
      ? disallows.value?.pausing
      : disallows.value?.resuming),
);
const repeatMode = computed(() => state.value?.repeat ?? RepeatMode.OFF);
const repeatLabel = computed(
  () =>
    ({ [RepeatMode.CONTEXT]: "Repeat all", [RepeatMode.TRACK]: "Repeat one" })[
      repeatMode.value as number
    ] ?? "Repeat off",
);
const repeatDisabled = computed(() => {
  const next = nextRepeat(repeatMode.value);
  return (
    locked.value ||
    (next === RepeatMode.CONTEXT && disallows.value?.togglingRepeatContext) ||
    (next === RepeatMode.TRACK && disallows.value?.togglingRepeatTrack)
  );
});

function togglePlay() {
  void control(
    state.value?.playing
      ? { case: "pause", value: true }
      : { case: "resume", value: true },
  );
}
</script>

<template>
  <div class="player-controls" :class="{ large }">
    <div class="player-transport">
      <button
        type="button"
        class="icon-button player-toggle"
        :class="{ on: state?.shuffle }"
        aria-label="Shuffle"
        :aria-pressed="state?.shuffle ?? false"
        :disabled="locked || disallows?.togglingShuffle"
        @click="control({ case: 'shuffle', value: !state?.shuffle })">
        <Icon :path="mdiShuffleVariant" :size="large ? 24 : 20" />
      </button>
      <button
        type="button"
        class="icon-button player-prev"
        aria-label="Previous track"
        :disabled="locked || disallows?.skippingPrev"
        @click="control({ case: 'previous', value: true })">
        <Icon :path="mdiSkipPrevious" :size="large ? 32 : 24" />
      </button>
      <button
        type="button"
        class="player-play"
        :class="{ playing: state?.playing }"
        :aria-label="playLabel"
        :disabled="playDisabled"
        @click="togglePlay">
        <Icon
          class="player-play-glyph"
          :path="mdiPlay"
          :size="large ? 34 : 24" />
        <Icon
          class="player-pause-glyph"
          :path="mdiPause"
          :size="large ? 34 : 24" />
      </button>
      <button
        type="button"
        class="icon-button"
        aria-label="Next track"
        :disabled="locked || disallows?.skippingNext"
        @click="control({ case: 'next', value: true })">
        <Icon :path="mdiSkipNext" :size="large ? 32 : 24" />
      </button>
      <button
        type="button"
        class="icon-button player-toggle"
        :class="{ on: repeatMode !== RepeatMode.OFF }"
        :aria-label="repeatLabel"
        :title="repeatLabel"
        :disabled="repeatDisabled"
        @click="control({ case: 'repeat', value: nextRepeat(repeatMode) })">
        <Icon
          :path="repeatMode === RepeatMode.TRACK ? mdiRepeatOnce : mdiRepeat"
          :size="large ? 24 : 20" />
      </button>
    </div>
    <div class="player-progress">
      <span class="num player-time">{{ formatPosition(shown) }}</span>
      <SliderRoot
        class="player-slider"
        thumb-alignment="overflow"
        :model-value="[shown]"
        :min="0"
        :max="Math.max(duration, 1)"
        :step="1000"
        :disabled="locked || !duration || disallows?.seeking"
        @update:model-value="preview"
        @pointercancel="cancelSeek"
        @value-commit="commitSeek">
        <SliderTrack class="player-slider-track">
          <SliderRange class="player-slider-range" />
        </SliderTrack>
        <SliderThumb
          class="player-slider-thumb"
          aria-label="Seek"
          :aria-valuetext="`${formatPosition(shown)} of ${formatPosition(duration)}`" />
      </SliderRoot>
      <span class="num player-time">{{ formatPosition(duration) }}</span>
    </div>
  </div>
</template>

<style scoped>
.player-controls {
  display: grid;
  gap: 2px;
  justify-items: center;
  min-width: 0;
}
.player-transport {
  display: flex;
  align-items: center;
  gap: 6px;
}
.player-transport .icon-button {
  min-width: 36px;
  min-height: 36px;
  color: var(--text);
}
.player-transport .player-toggle {
  color: var(--muted);
}
.player-transport .player-toggle.on {
  color: var(--player-accent);
}
.player-toggle::after {
  content: "";
  position: absolute;
  inset: auto auto 3px 50%;
  width: 4px;
  height: 4px;
  margin-left: -2px;
  border-radius: 50%;
  background: currentColor;
  opacity: 0;
  scale: 0.6;
}
.player-toggle.on::after {
  opacity: 1;
  scale: 1;
}
.player-toggle {
  position: relative;
}
.player-play {
  display: grid;
  place-items: center;
  width: 40px;
  height: 40px;
  margin-inline: 4px;
  padding: 0;
  border: 0;
  border-radius: 50%;
  background: var(--text);
  color: var(--bg);
  cursor: pointer;
}
.player-play:disabled {
  opacity: 0.55;
}
.player-play svg {
  grid-area: 1 / 1;
}
.player-play.playing .player-play-glyph,
.player-play:not(.playing) .player-pause-glyph {
  opacity: 0;
  scale: 0.75;
}
.player-progress {
  display: grid;
  grid-template-columns: 3.2em minmax(0, 1fr) 3.2em;
  align-items: center;
  gap: 8px;
  width: 100%;
}
.player-time {
  color: var(--muted);
  font-size: 12px;
  text-align: end;
}
.player-time:last-child {
  text-align: start;
}
.player-slider {
  position: relative;
  display: flex;
  align-items: center;
  height: 24px;
  touch-action: none;
  user-select: none;
  cursor: pointer;
}
.player-slider[data-disabled] {
  cursor: default;
  opacity: 0.6;
}
.player-slider-track {
  position: relative;
  flex: 1;
  height: 4px;
  overflow: hidden;
  border-radius: 2px;
  background: color-mix(in srgb, var(--text) 18%, transparent);
}
.player-slider-range {
  position: absolute;
  height: 100%;
  background: var(--text);
}
.player-slider:is(:hover, :focus-within, :active) .player-slider-range {
  background: var(--player-accent);
}
.player-slider-thumb {
  display: block;
  width: 12px;
  height: 12px;
  border-radius: 50%;
  background: var(--text);
  box-shadow: 0 1px 4px rgb(0 0 0 / 35%);
  opacity: 0;
}
.player-slider:hover .player-slider-thumb,
.player-slider-thumb:focus-visible {
  opacity: 1;
}
.player-slider-thumb:focus-visible {
  outline: 2px solid var(--player-accent);
  outline-offset: 2px;
}

.large {
  gap: 10px;
  width: 100%;
}
.large .player-progress {
  order: -1;
}
.large .player-transport {
  gap: 14px;
}
.large .player-transport .icon-button {
  min-width: 48px;
  min-height: 48px;
}
.large .player-play {
  width: 64px;
  height: 64px;
}
.large .player-slider-thumb {
  opacity: 1;
  width: 16px;
  height: 16px;
}
.large .player-slider {
  height: 44px;
}

@media (hover: none) {
  .player-slider-thumb {
    opacity: 1;
  }
}

@media (prefers-reduced-motion: no-preference) {
  .player-play {
    transition: transform var(--motion-fast) ease;
  }
  .player-play:active:not(:disabled) {
    transform: scale(0.94);
  }
  .player-play svg,
  .player-toggle::after {
    transition:
      opacity var(--motion-fast) ease,
      scale var(--motion-fast) var(--ease-out);
  }
  .player-slider-range {
    transition: background-color var(--motion-fast) ease;
  }
  .player-slider-thumb {
    transition: opacity var(--motion-fast) ease;
  }
}
</style>
