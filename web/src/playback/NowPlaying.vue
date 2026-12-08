<script setup lang="ts">
import { timestampDate } from "@bufbuild/protobuf/wkt";
import {
  mdiAlertCircleOutline,
  mdiCellphone,
  mdiChevronDown,
  mdiChevronUp,
  mdiClose,
  mdiLaptop,
  mdiMusicNote,
  mdiSpeaker,
  mdiSpotify,
  mdiTelevision,
  mdiVolumeHigh,
  mdiVolumeLow,
  mdiVolumeOff,
} from "@mdi/js";
import {
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogOverlay,
  DialogPortal,
  DialogRoot,
  DialogTitle,
  SliderRange,
  SliderRoot,
  SliderThumb,
  SliderTrack,
} from "reka-ui";
import { computed, onBeforeUnmount, ref, watch } from "vue";
import { useRoute } from "vue-router";

import Icon from "../components/Icon.vue";
import { sampleCover, tintFor, type Rgb } from "../coverColor";
import type { SessionUser } from "../gen/yourspotify/v1/app_pb";
import { PlayerItemKind } from "../gen/yourspotify/v1/playback_pb";
import { rememberReturn } from "../router";
import { colorMode } from "../theme";
import { usePlayer } from "./player";
import PlayerControls from "./PlayerControls.vue";

const props = defineProps<{ user: SessionUser }>();
const route = useRoute();
const player = usePlayer(() => props.user);
const { snapshot, position, busy, notice, reconnect, control } = player;

const state = computed(() => snapshot.value?.state);
const item = computed(() => state.value?.item);
const device = computed(() => state.value?.device);
const isAd = computed(() => item.value?.kind === PlayerItemKind.AD);
const title = computed(() =>
  isAd.value ? "Advertisement" : item.value?.name || "Playing on Spotify",
);
const artistNames = computed(
  () => item.value?.artists.map((artist) => artist.name).join(", ") ?? "",
);
const songLocation = computed(() =>
  item.value?.kind === PlayerItemKind.TRACK && item.value.id
    ? { name: "stats-item", params: { item: "song", id: item.value.id } }
    : undefined,
);
const progress = computed(() => {
  const duration = item.value?.durationMs ?? 0;
  return duration ? Math.min(position.value / duration, 1) : 0;
});
const deviceIcon = computed(
  () =>
    ({
      computer: mdiLaptop,
      smartphone: mdiCellphone,
      tablet: mdiCellphone,
      tv: mdiTelevision,
      castvideo: mdiTelevision,
    })[device.value?.type.toLowerCase() ?? ""] ?? mdiSpeaker,
);

// Artwork tints the player without changing the page tint.
const rgb = ref<Rgb | null>(null);
const failedCover = ref(false);
watch(
  () => item.value?.coverUrl,
  (url, _, onCleanup) => {
    failedCover.value = false;
    if (!url) {
      rgb.value = null;
      return;
    }
    const image = new Image();
    image.crossOrigin = "anonymous";
    image.onload = () => {
      rgb.value = sampleCover(image);
    };
    image.onerror = () => {
      rgb.value = null;
    };
    image.src = url;
    onCleanup(() => {
      image.onload = null;
      image.onerror = null;
    });
  },
  { immediate: true },
);
const tintStyle = computed(() => {
  const { tint, deep, mid } = tintFor(rgb.value, colorMode.value);
  return {
    "--player-accent": tint,
    "--player-deep": deep,
    "--player-mid": mid,
  };
});

// Volume follows the slider until Spotify confirms the change.
const volumeDraft = ref<number>();
const volume = computed(
  () => volumeDraft.value ?? device.value?.volumePercent ?? 0,
);
const volumeIcon = computed(() =>
  volume.value === 0
    ? mdiVolumeOff
    : volume.value < 50
      ? mdiVolumeLow
      : mdiVolumeHigh,
);
const canChangeVolume = computed(
  () =>
    Boolean(device.value?.supportsVolume) &&
    device.value?.volumePercent !== undefined &&
    !device.value?.restricted,
);
let volumeTimer: number | undefined;
let unmutedVolume = 50;
function cancelVolume() {
  window.clearTimeout(volumeTimer);
  volumeTimer = undefined;
  volumeDraft.value = undefined;
}
function commitVolume(value: number[]) {
  window.clearTimeout(volumeTimer);
  const target = Math.round(value[0] ?? 0);
  volumeDraft.value = target;
  const timer = window.setTimeout(async () => {
    await control({ case: "volumePercent", value: target });
    if (volumeTimer === timer) cancelVolume();
  }, 350);
  volumeTimer = timer;
}
function toggleMute() {
  if (volume.value > 0) unmutedVolume = volume.value;
  commitVolume([volume.value > 0 ? 0 : unmutedVolume || 50]);
}
onBeforeUnmount(cancelVolume);

const sheetOpen = ref(false);
const expandButton = ref<HTMLButtonElement>();
const sheetOffset = ref(0);
const draggingSheet = ref(false);
const compactLayout = matchMedia("(max-width: 900px)");
let swipe:
  | { id: number; x: number; y: number; direction: "up" | "down" }
  | undefined;

function openSheet() {
  swipe = undefined;
  sheetOffset.value = 0;
  draggingSheet.value = false;
  sheetOpen.value = true;
}

function startSwipe(event: PointerEvent, direction: "up" | "down") {
  if (
    !compactLayout.matches ||
    event.pointerType !== "touch" ||
    !event.isPrimary
  )
    return;
  const target = event.target as Element;
  if (target.closest("a, button:not([data-player-swipe-trigger])")) return;
  swipe = {
    id: event.pointerId,
    x: event.clientX,
    y: event.clientY,
    direction,
  };
}

function dragSheet(event: PointerEvent) {
  if (swipe?.id !== event.pointerId) return;
  const down = event.clientY - swipe.y;
  if (
    !draggingSheet.value &&
    down <= Math.max(8, Math.abs(event.clientX - swipe.x))
  )
    return;
  draggingSheet.value = true;
  sheetOffset.value = Math.max(0, down);
}

function finishSwipe(event: PointerEvent) {
  if (swipe?.id !== event.pointerId) return;
  const { direction, x, y } = swipe;
  const distance = direction === "up" ? y - event.clientY : event.clientY - y;
  const moved = distance >= 56 && distance > Math.abs(event.clientX - x) * 1.25;
  swipe = undefined;
  draggingSheet.value = false;
  if (!moved) {
    sheetOffset.value = 0;
  } else if (direction === "up") {
    expandButton.value?.focus({ preventScroll: true });
    openSheet();
  } else {
    sheetOpen.value = false;
  }
}

function cancelSwipe(event: PointerEvent) {
  if (swipe?.id !== event.pointerId) return;
  swipe = undefined;
  draggingSheet.value = false;
  sheetOffset.value = 0;
}

watch(state, (current) => {
  if (!current) sheetOpen.value = false;
});

// A grant from before the player scopes needs one reconnect. Offer it once per grant.
const reconnectKey = computed(() => {
  const authorized = props.user.spotifyAuthorizedAt;
  const at = authorized ? timestampDate(authorized).getTime() : "unknown";
  return `player-reconnect:${props.user.id}:${at}`;
});
const dismissed = ref<string>();
watch(
  reconnectKey,
  (key) => {
    try {
      if (localStorage.getItem(key)) dismissed.value = key;
    } catch {
      // The in-memory dismissal still works when browser storage is disabled.
    }
  },
  { immediate: true },
);
const showReconnect = computed(
  () =>
    reconnect.value &&
    !state.value &&
    props.user.spotifyOauthAvailable &&
    dismissed.value !== reconnectKey.value,
);
function dismissReconnect() {
  dismissed.value = reconnectKey.value;
  try {
    localStorage.setItem(reconnectKey.value, "1");
  } catch {
    // Keep the dismissal for the current page lifecycle.
  }
}
</script>

<template>
  <template v-if="state">
    <div class="player-spacer" aria-hidden="true"></div>
    <section
      class="now-playing"
      aria-label="Spotify player"
      :aria-busy="busy || undefined"
      :style="tintStyle"
      @pointerdown="startSwipe($event, 'up')"
      @pointerup="finishSwipe"
      @pointercancel="cancelSwipe">
      <div class="player-line" aria-hidden="true">
        <span :style="{ inlineSize: `${progress * 100}%` }"></span>
      </div>
      <div class="player-now">
        <button
          type="button"
          class="player-cover"
          aria-label="Open player"
          aria-haspopup="dialog"
          data-player-swipe-trigger
          @click="openSheet">
          <img
            v-if="item?.coverUrl && !failedCover"
            :key="item.coverUrl"
            :src="item.coverUrl"
            alt=""
            @error="failedCover = true" />
          <Icon v-else :path="mdiMusicNote" :size="20" />
        </button>
        <div class="player-meta">
          <div class="player-title" :title="title">
            <RouterLink v-if="songLocation" :to="songLocation">{{
              title
            }}</RouterLink>
            <template v-else>{{ title }}</template>
          </div>
          <div v-if="item?.artists.length" class="player-artists">
            <template v-for="(artist, index) in item.artists" :key="index">
              <template v-if="index">, </template>
              <RouterLink
                v-if="artist.id"
                :to="{
                  name: 'stats-item',
                  params: { item: 'artist', id: artist.id },
                }"
                >{{ artist.name }}</RouterLink
              >
              <template v-else>{{ artist.name }}</template>
            </template>
          </div>
        </div>
      </div>
      <PlayerControls class="player-center" :player="player" />
      <div class="player-side">
        <div class="player-side-row">
          <div v-if="canChangeVolume" class="player-volume">
            <button
              type="button"
              class="icon-button"
              :aria-label="volume ? 'Mute' : 'Unmute'"
              @click="toggleMute">
              <Icon :path="volumeIcon" :size="20" />
            </button>
            <SliderRoot
              class="player-volume-slider"
              thumb-alignment="overflow"
              :model-value="[volume]"
              :min="0"
              :max="100"
              :step="5"
              @update:model-value="volumeDraft = $event?.[0]"
              @pointercancel="cancelVolume"
              @value-commit="commitVolume">
              <SliderTrack class="player-volume-track">
                <SliderRange class="player-volume-range" />
              </SliderTrack>
              <SliderThumb
                class="player-volume-thumb"
                aria-label="Volume"
                :aria-valuetext="`${volume}%`" />
            </SliderRoot>
          </div>
          <a
            v-if="item?.spotifyUrl"
            class="icon-button player-spotify"
            :href="item.spotifyUrl"
            target="_blank"
            rel="noopener noreferrer"
            aria-label="Open in Spotify"
            title="Open in Spotify">
            <Icon :path="mdiSpotify" :size="20" />
          </a>
        </div>
        <span
          class="player-device"
          :title="`Playing on ${device?.name || 'Spotify'}`">
          <Icon :path="deviceIcon" :size="18" />
          <span
            ><span class="sr-only">Playing on </span
            >{{ device?.name || "Spotify" }}</span
          >
        </span>
      </div>
      <button
        ref="expandButton"
        type="button"
        class="icon-button player-expand"
        aria-label="Expand player"
        aria-haspopup="dialog"
        data-player-swipe-trigger
        @click="openSheet">
        <Icon :path="mdiChevronUp" :size="22" />
      </button>
      <p v-if="device?.restricted" class="player-status">
        Spotify does not allow remote control of
        {{ device.name || "this device" }}.
      </p>
      <div v-if="notice" class="player-notice" role="alert">
        <Icon :path="mdiAlertCircleOutline" :size="18" />
        <span>
          {{ notice.message }}
          <a
            v-if="notice.reconnect"
            href="/oauth/spotify"
            @click="rememberReturn(route.fullPath)"
            >Reconnect Spotify</a
          >
        </span>
        <button
          type="button"
          class="icon-button"
          aria-label="Dismiss player message"
          @click="player.dismissNotice()">
          <Icon :path="mdiClose" :size="16" />
        </button>
      </div>
    </section>

    <DialogRoot v-model:open="sheetOpen">
      <DialogPortal>
        <DialogOverlay class="player-sheet-overlay" />
        <DialogContent
          class="player-sheet"
          :data-dragging="draggingSheet || undefined"
          :style="{
            ...tintStyle,
            '--player-sheet-offset': `${sheetOffset}px`,
          }">
          <div
            class="player-sheet-head"
            @pointerdown="startSwipe($event, 'down')"
            @pointermove="dragSheet"
            @pointerup="finishSwipe"
            @pointercancel="cancelSwipe">
            <DialogClose as-child>
              <button
                type="button"
                class="icon-button"
                aria-label="Close player"
                data-player-swipe-trigger>
                <Icon :path="mdiChevronDown" :size="28" />
              </button>
            </DialogClose>
            <DialogTitle class="player-sheet-label">Now playing</DialogTitle>
            <a
              v-if="item?.spotifyUrl"
              class="icon-button"
              :href="item.spotifyUrl"
              target="_blank"
              rel="noopener noreferrer"
              aria-label="Open in Spotify">
              <Icon :path="mdiSpotify" :size="24" />
            </a>
            <span v-else></span>
          </div>
          <div class="player-sheet-cover">
            <img
              v-if="item?.coverUrl && !failedCover"
              :key="item.coverUrl"
              :src="item.coverUrl"
              alt="" />
            <Icon v-else :path="mdiMusicNote" :size="64" />
          </div>
          <div class="player-sheet-meta">
            <h2 class="player-sheet-title">
              <RouterLink
                v-if="songLocation"
                :to="songLocation"
                @click="sheetOpen = false"
                >{{ title }}</RouterLink
              >
              <template v-else>{{ title }}</template>
            </h2>
            <DialogDescription class="player-sheet-artists">
              {{ artistNames || item?.albumName }}
            </DialogDescription>
          </div>
          <PlayerControls :player="player" large />
          <div class="player-sheet-foot">
            <span class="player-device">
              <Icon :path="deviceIcon" :size="18" />
              <span
                ><span class="sr-only">Playing on </span
                >{{ device?.name || "Spotify" }}</span
              >
            </span>
            <div v-if="canChangeVolume" class="player-volume">
              <button
                type="button"
                class="icon-button"
                :aria-label="volume ? 'Mute' : 'Unmute'"
                @click="toggleMute">
                <Icon :path="volumeIcon" :size="22" />
              </button>
              <SliderRoot
                class="player-volume-slider"
                thumb-alignment="overflow"
                :model-value="[volume]"
                :min="0"
                :max="100"
                :step="5"
                @update:model-value="volumeDraft = $event?.[0]"
                @pointercancel="cancelVolume"
                @value-commit="commitVolume">
                <SliderTrack class="player-volume-track">
                  <SliderRange class="player-volume-range" />
                </SliderTrack>
                <SliderThumb
                  class="player-volume-thumb"
                  aria-label="Volume"
                  :aria-valuetext="`${volume}%`" />
              </SliderRoot>
            </div>
          </div>
          <p v-if="device?.restricted" class="player-sheet-status">
            Spotify does not allow remote control of
            {{ device.name || "this device" }}.
          </p>
          <p v-if="notice" class="player-sheet-status" role="alert">
            {{ notice.message }}
            <a
              v-if="notice.reconnect"
              href="/oauth/spotify"
              @click="rememberReturn(route.fullPath)"
              >Reconnect Spotify</a
            >
          </p>
        </DialogContent>
      </DialogPortal>
    </DialogRoot>
  </template>

  <aside
    v-else-if="showReconnect"
    class="player-reconnect"
    aria-label="Spotify player">
    <Icon :path="mdiSpotify" :size="20" />
    <p>Reconnect Spotify to show and control what's playing here.</p>
    <a
      class="button"
      href="/oauth/spotify"
      @click="rememberReturn(route.fullPath)"
      >Reconnect</a
    >
    <button
      type="button"
      class="icon-button"
      aria-label="Dismiss player reconnect message"
      @click="dismissReconnect">
      <Icon :path="mdiClose" :size="18" />
    </button>
  </aside>
</template>

<style scoped>
.player-spacer {
  height: var(--player-height);
}
.now-playing,
.player-spacer,
.player-reconnect {
  --player-height: 76px;
}
.now-playing {
  position: fixed;
  inset: auto 0 0 212px;
  z-index: 9;
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(260px, 30rem) minmax(
      max-content,
      1fr
    );
  align-items: center;
  gap: 16px;
  height: var(--player-height);
  padding: 8px 16px;
  background: linear-gradient(
    100deg,
    color-mix(in srgb, var(--player-deep) 70%, var(--surface)) 0%,
    color-mix(in srgb, var(--player-mid) 55%, var(--surface)) 45%,
    var(--surface) 100%
  );
  border-top: 1px solid
    color-mix(in srgb, var(--player-accent) 30%, var(--line));
  color: var(--text);
}
.player-line {
  display: none;
}
.player-now {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
}
.player-cover {
  position: relative;
  display: grid;
  flex: none;
  place-items: center;
  width: 52px;
  height: 52px;
  padding: 0;
  overflow: hidden;
  border: 0;
  border-radius: var(--radius-s);
  background: var(--line);
  color: var(--muted);
  box-shadow: 0 4px 14px rgb(0 0 0 / 28%);
  cursor: pointer;
}
.player-cover img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.player-meta {
  min-width: 0;
}
.player-title,
.player-artists {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.player-title {
  font-weight: 600;
}
.player-artists {
  color: var(--muted);
  font-size: 14px;
}
.player-meta a {
  text-decoration: none;
}
.player-meta a:hover {
  text-decoration: underline;
  text-underline-offset: 3px;
}
.player-side {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  min-width: 0;
}
.player-side-row {
  display: flex;
  align-items: center;
  gap: 4px;
}
.player-side .player-device {
  max-width: 100%;
  padding-inline-end: 8px;
}
.player-device {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  color: var(--player-accent);
  font-size: 13px;
}
.player-device span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.player-device svg {
  flex: none;
}
.player-volume {
  display: flex;
  flex: none;
  align-items: center;
  gap: 2px;
}
.player-volume .icon-button,
.player-spotify {
  min-width: 36px;
  min-height: 36px;
  color: var(--muted);
}
.player-volume .icon-button:hover,
.player-spotify:hover {
  color: var(--text);
}
.player-volume-slider {
  position: relative;
  display: flex;
  align-items: center;
  width: 96px;
  height: 24px;
  touch-action: none;
  user-select: none;
  cursor: pointer;
}
.player-volume-track {
  position: relative;
  flex: 1;
  height: 4px;
  overflow: hidden;
  border-radius: 2px;
  background: color-mix(in srgb, var(--text) 18%, transparent);
}
.player-volume-range {
  position: absolute;
  height: 100%;
  background: var(--text);
}
.player-volume-thumb {
  display: block;
  width: 12px;
  height: 12px;
  border-radius: 50%;
  background: var(--text);
  box-shadow: 0 1px 4px rgb(0 0 0 / 35%);
}
.player-volume-thumb:focus-visible {
  outline: 2px solid var(--player-accent);
  outline-offset: 2px;
}
.player-volume-slider:is(:hover, :focus-within, :active) .player-volume-range {
  background: var(--player-accent);
}
.player-expand {
  display: none;
}
.player-status {
  position: absolute;
  inset: auto 16px calc(100% + 6px) auto;
  margin: 0;
  padding: 4px 10px;
  border-radius: var(--radius);
  background: var(--notice-bg);
  color: var(--notice-text);
  font-size: 13px;
}
.player-notice {
  position: absolute;
  inset: auto 16px calc(100% + 8px) auto;
  display: flex;
  align-items: center;
  gap: 8px;
  max-width: min(30rem, calc(100% - 32px));
  padding: 6px 6px 6px 12px;
  border: 1px solid color-mix(in srgb, var(--down) 45%, var(--line));
  border-radius: var(--radius);
  background: var(--surface);
  box-shadow: var(--overlay-shadow);
  font-size: 14px;
  line-height: 1.4;
}
.player-notice > svg {
  flex: none;
  color: var(--down);
}
.player-notice a {
  margin-inline-start: 4px;
  font-weight: 600;
  text-underline-offset: 3px;
}
.player-notice button {
  flex: none;
  min-width: 32px;
  min-height: 32px;
  color: var(--muted);
}

.player-reconnect {
  position: fixed;
  inset: auto 16px 16px auto;
  z-index: 9;
  display: flex;
  align-items: center;
  gap: 10px;
  max-width: min(30rem, calc(100vw - 32px));
  padding: 8px 8px 8px 14px;
  border: 1px solid var(--line);
  border-radius: var(--radius);
  background: var(--surface);
  box-shadow: var(--overlay-shadow);
}
.player-reconnect > svg {
  flex: none;
  color: var(--up);
}
.player-reconnect p {
  margin: 0;
  font-size: 14px;
  line-height: 1.4;
}
.player-reconnect .button {
  flex: none;
  min-height: 36px;
}
.player-reconnect .icon-button {
  flex: none;
  min-width: 36px;
  min-height: 36px;
  color: var(--muted);
}

:global(.player-sheet-overlay) {
  position: fixed;
  inset: 0;
  z-index: 30;
  background: rgb(0 0 0 / 55%);
}
:global(.player-sheet) {
  position: fixed;
  inset: 0;
  z-index: 31;
  display: flex;
  flex-direction: column;
  gap: 20px;
  padding: max(12px, env(safe-area-inset-top)) 20px
    max(24px, env(safe-area-inset-bottom));
  overflow-y: auto;
  overscroll-behavior-y: contain;
  background: linear-gradient(
    180deg,
    color-mix(in srgb, var(--player-deep) 85%, var(--bg)) 0%,
    var(--bg) 85%
  );
  color: var(--text);
}
:global(.player-sheet:focus) {
  outline: none;
}
:global(.player-sheet-head) {
  display: grid;
  grid-template-columns: 48px 1fr 48px;
  align-items: center;
}
:global(.player-sheet-head .icon-button) {
  min-width: 48px;
  min-height: 48px;
  color: var(--text);
}
:global(.player-sheet-label) {
  font-size: 13px;
  font-weight: 600;
  letter-spacing: 0.06em;
  text-align: center;
  text-transform: uppercase;
  color: var(--muted);
}
:global(.player-sheet-cover) {
  display: grid;
  flex: none;
  place-items: center;
  align-self: center;
  width: min(100%, 42vh, 420px);
  aspect-ratio: 1;
  overflow: hidden;
  border-radius: var(--radius);
  background: var(--line);
  color: var(--muted);
  box-shadow: 0 18px 48px rgb(0 0 0 / 35%);
}
:global(.player-sheet-cover img) {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
:global(.player-sheet-meta) {
  min-width: 0;
}
:global(.player-sheet-title) {
  font-size: 22px;
  line-height: 1.25;
  overflow-wrap: anywhere;
}
:global(.player-sheet-title a) {
  text-decoration: none;
}
:global(.player-sheet-artists) {
  margin: 4px 0 0;
  color: var(--muted);
}
:global(.player-sheet-foot) {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-top: auto;
}
:global(.player-sheet-foot .player-volume-slider) {
  width: 120px;
}
:global(.player-sheet-status) {
  margin: 0;
  color: var(--muted);
  font-size: 14px;
}

@media (max-width: 1100px) {
  .now-playing {
    inset: auto 0 0 64px;
  }
  .player-volume-slider {
    width: 72px;
  }
}

@media (max-width: 900px) {
  .now-playing,
  .player-spacer,
  .player-reconnect {
    --player-height: 64px;
  }
  .now-playing {
    /* Sits on the phone navigation bar. */
    inset: auto 8px calc(60px + env(safe-area-inset-bottom)) 8px;
    grid-template-columns: minmax(0, 1fr) auto auto;
    gap: 4px;
    padding: 6px 4px 6px 6px;
    border: 0;
    border-radius: var(--radius);
    background: linear-gradient(
      100deg,
      color-mix(in srgb, var(--player-deep) 85%, var(--surface)),
      color-mix(in srgb, var(--player-mid) 70%, var(--surface))
    );
    box-shadow: var(--overlay-shadow);
    touch-action: pan-x pinch-zoom;
  }
  .player-spacer {
    height: calc(var(--player-height) + 8px);
  }
  .player-line {
    position: absolute;
    inset: auto 6px 0;
    display: block;
    height: 2px;
    background: color-mix(in srgb, var(--text) 16%, transparent);
  }
  .player-line span {
    display: block;
    height: 100%;
    background: var(--text);
  }
  .player-cover {
    width: 44px;
    height: 44px;
  }
  .player-artists {
    font-size: 13px;
  }
  .player-center :deep(.player-progress),
  .player-center :deep(.player-toggle),
  .player-center :deep(.player-prev),
  .player-side {
    display: none;
  }
  .player-center :deep(.player-play) {
    width: 44px;
    height: 44px;
    margin: 0;
    background: transparent;
    color: var(--text);
  }
  .player-center :deep(.player-transport) {
    gap: 0;
  }
  .player-center :deep(.player-transport .icon-button) {
    min-width: 44px;
    min-height: 44px;
  }
  .player-expand {
    display: inline-grid;
    min-width: 44px;
    min-height: 44px;
    color: var(--muted);
  }
  .player-reconnect {
    inset: auto 8px calc(68px + env(safe-area-inset-bottom)) 8px;
  }
  .player-status,
  .player-notice {
    inset: auto 0 calc(100% + 8px) 0;
    max-width: none;
  }
  :global(:root:has(.now-playing)) {
    --player-offset: 72px;
  }
  :global(.player-sheet-head) {
    touch-action: pan-x pinch-zoom;
  }
  :global(.player-sheet-foot .player-volume-slider) {
    height: 44px;
  }
}

@media (min-width: 901px) {
  :global(.player-sheet) {
    inset: 50% auto auto 50%;
    width: min(26rem, calc(100vw - 32px));
    max-height: calc(100dvh - 48px);
    transform: translate(-50%, -50%);
    border-radius: var(--radius);
    box-shadow: var(--overlay-shadow);
  }
  :global(.player-sheet-cover) {
    width: min(100%, 36vh);
  }
}

@media (prefers-reduced-motion: no-preference) {
  .now-playing,
  :global(.player-sheet) {
    transition:
      translate var(--motion-standard) var(--ease-out),
      --player-accent 320ms ease,
      --player-deep 320ms ease,
      --player-mid 320ms ease;
  }
  .player-line span {
    transition: inline-size 500ms linear;
  }
  .player-cover {
    transition: scale var(--motion-fast) var(--ease-out);
  }
  .player-cover:active {
    scale: 0.96;
  }
  .player-cover img,
  .player-sheet-cover img {
    animation: player-art-in var(--motion-standard) ease-out both;
  }
  .player-volume-range {
    transition: background-color var(--motion-fast) ease;
  }
  :global(.player-sheet-overlay[data-state="open"]) {
    animation: player-fade-in var(--motion-standard) ease-out both;
  }
  :global(.player-sheet-overlay[data-state="closed"]) {
    animation: player-fade-out var(--motion-fast) ease-in both;
  }
  :global(.player-sheet[data-state="open"]) {
    animation: player-dialog-in var(--motion-standard) var(--ease-out) both;
  }
  :global(.player-sheet[data-state="closed"]) {
    animation: player-dialog-out var(--motion-fast) ease-in both;
  }
}

@media (max-width: 900px) and (prefers-reduced-motion: no-preference) {
  :global(.player-sheet) {
    translate: 0 var(--player-sheet-offset);
  }
  :global(.player-sheet[data-dragging]) {
    transition: none;
  }
  :global(.player-sheet[data-state="open"]) {
    animation: player-sheet-in 240ms var(--ease-out);
  }
  :global(.player-sheet[data-state="closed"]) {
    animation: player-sheet-out var(--motion-standard) ease-in both;
    pointer-events: none;
  }
}

@property --player-accent {
  syntax: "<color>";
  inherits: true;
  initial-value: #888;
}
@property --player-deep {
  syntax: "<color>";
  inherits: true;
  initial-value: #333;
}
@property --player-mid {
  syntax: "<color>";
  inherits: true;
  initial-value: #222;
}

@keyframes player-art-in {
  from {
    opacity: 0.45;
  }
}
@keyframes player-fade-in {
  from {
    opacity: 0;
  }
}
@keyframes player-fade-out {
  to {
    opacity: 0;
  }
}
@keyframes player-dialog-in {
  from {
    opacity: 0;
    translate: 0 8px;
  }
}
@keyframes player-dialog-out {
  to {
    opacity: 0;
    translate: 0 4px;
  }
}
@keyframes player-sheet-in {
  from {
    translate: 0 100%;
  }
}
@keyframes player-sheet-out {
  from {
    translate: 0 var(--player-sheet-offset);
  }
  to {
    translate: 0 100%;
  }
}
</style>
