<script setup lang="ts">
import {
  mdiAlertCircleOutline,
  mdiClose,
  mdiMagnify,
  mdiMusicNote,
} from "@mdi/js";
import {
  DialogClose,
  DialogContent,
  DialogOverlay,
  DialogPortal,
  DialogRoot,
  DialogTitle,
} from "reka-ui";
import { computed, onUnmounted, ref, watch } from "vue";

import Icon from "../components/Icon.vue";
import SkeletonBlock from "../components/SkeletonBlock.vue";
import type { SessionUser } from "../gen/yourspotify/v1/app_pb";
import type { CatalogEntry } from "../gen/yourspotify/v1/catalog_pb";
import { usePlaybackActions } from "../playback/actions";
import { canPlayArtwork } from "../playback/artwork";
import PlayableArtwork from "../playback/PlayableArtwork.vue";
import PlaybackFeedback from "../playback/PlaybackFeedback.vue";
import { useCatalogSearch, validSearch } from "./catalog";

const open = defineModel<boolean>("open", { required: true });
const props = defineProps<{
  artistsOnly?: boolean;
  excludedArtistIds?: string[];
  // Track artwork plays the track for the signed-in owner.
  user?: SessionUser | null;
}>();
const emit = defineEmits<{ select: [artist: CatalogEntry] }>();
const playback = usePlaybackActions(() => props.user);
const text = ref("");
const query = ref("");
const input = ref<HTMLInputElement>();
const results = ref<HTMLElement>();
let previousFocus: HTMLElement | null = null;
let debounce: number;

const { data, isFetching, isError, refetch } = useCatalogSearch(
  () => query.value,
  () => open.value && text.value.trim() === query.value,
  () => !!props.artistsOnly,
);

watch([text, open], ([value, isOpen]) => {
  window.clearTimeout(debounce);
  if (!isOpen) {
    text.value = "";
    query.value = "";
    return;
  }
  debounce = window.setTimeout(() => (query.value = value.trim()), 180);
});
onUnmounted(() => window.clearTimeout(debounce));

const queryValid = computed(() => validSearch(text.value.trim()));
const searching = computed(
  () =>
    queryValid.value && (isFetching.value || text.value.trim() !== query.value),
);
const groups = computed(() => {
  const response =
    queryValid.value && !searching.value && !isError.value
      ? data.value
      : undefined;
  const excluded = new Set(props.excludedArtistIds);
  return [
    { label: "Tracks", kind: "song", items: response?.tracks ?? [] },
    {
      label: "Artists",
      kind: "artist",
      items: response?.artists.filter(({ id }) => !excluded.has(id)) ?? [],
    },
    { label: "Albums", kind: "album", items: response?.albums ?? [] },
  ];
});
const count = computed(() =>
  groups.value.reduce((sum, group) => sum + group.items.length, 0),
);
const state = computed(() => {
  if (!queryValid.value) return "idle";
  if (searching.value) return "searching";
  if (isError.value) return "error";
  return count.value ? "results" : "empty";
});
const status = computed(() => {
  if (!queryValid.value) return "Enter 3 to 64 characters to search.";
  if (searching.value) return "Searching…";
  if (isError.value) return "Could not load search results.";
  if (!count.value) return "No results found.";
  return `${count.value} ${count.value === 1 ? "result" : "results"}`;
});

function searchFocus(event: Event) {
  event.preventDefault();
  previousFocus =
    document.activeElement instanceof HTMLElement
      ? document.activeElement
      : null;
  input.value?.focus();
}

function restoreFocus(event: Event) {
  event.preventDefault();
  previousFocus?.focus();
  previousFocus = null;
}

function navigate(event: KeyboardEvent) {
  if (
    event.isComposing ||
    event.altKey ||
    event.ctrlKey ||
    event.metaKey ||
    event.shiftKey
  )
    return;
  const buttons = Array.from(
    results.value?.querySelectorAll<HTMLElement>("[data-search-result]") ?? [],
  );
  const index = buttons.findIndex((element) => element === event.target);
  if (!buttons.length || (index < 0 && event.target !== input.value)) return;

  if (event.key === "ArrowDown") {
    event.preventDefault();
    buttons[Math.min(index + 1, buttons.length - 1)]?.focus();
  } else if (event.key === "ArrowUp") {
    event.preventDefault();
    if (index === 0) input.value?.focus();
    else buttons[index === -1 ? buttons.length - 1 : index - 1]?.focus();
  } else if (event.key === "Enter" && index === -1) {
    event.preventDefault();
    buttons[0]?.click();
  }
}

function choose(item: CatalogEntry) {
  open.value = false;
  emit("select", item);
}

function playable(kind: string, item: CatalogEntry) {
  return (
    !props.artistsOnly && kind === "song" && canPlayArtwork(playback, item.id)
  );
}

// The playback notice shows on the page, so the search closes like it does
// after choosing a result.
function play(item: CatalogEntry) {
  void playback.run("play", [item.id]);
  open.value = false;
}
</script>

<template>
  <DialogRoot v-model:open="open">
    <DialogPortal>
      <DialogOverlay class="catalog-backdrop" />
      <DialogContent
        class="catalog-dialog"
        :aria-describedby="undefined"
        @open-auto-focus="searchFocus"
        @close-auto-focus="restoreFocus"
        @keydown="navigate">
        <DialogTitle class="catalog-sr-only">{{
          artistsOnly ? "Search artists" : "Search catalog"
        }}</DialogTitle>
        <div class="catalog-field" :class="{ busy: state === 'searching' }">
          <Icon :path="mdiMagnify" :size="21" />
          <input
            ref="input"
            v-model="text"
            type="text"
            inputmode="search"
            enterkeyhint="search"
            autocomplete="off"
            :aria-label="
              artistsOnly
                ? 'Search artists'
                : 'Search tracks, artists, and albums'
            "
            :placeholder="
              artistsOnly
                ? 'Search for an artist…'
                : 'Search tracks, artists, and albums…'
            " />
          <span
            class="catalog-count num"
            :class="{ visible: state === 'results' }"
            aria-hidden="true"
            >{{ state === "results" ? status : "" }}</span
          >
          <DialogClose as-child>
            <button
              type="button"
              class="catalog-close"
              aria-label="Close search">
              <Icon :path="mdiClose" :size="20" />
            </button>
          </DialogClose>
        </div>
        <div
          ref="results"
          class="catalog-results"
          :aria-busy="state === 'searching'">
          <p class="catalog-sr-only" role="status">{{ status }}</p>
          <div
            v-if="state === 'searching'"
            class="catalog-skeleton"
            aria-hidden="true">
            <span v-for="row in 5" :key="row" class="catalog-skeleton-row">
              <SkeletonBlock
                class="catalog-skeleton-image"
                :class="{ 'catalog-artist-image': artistsOnly }" />
              <span class="catalog-skeleton-text">
                <SkeletonBlock
                  class="catalog-skeleton-line"
                  :style="{ width: `${72 - ((row * 17) % 36)}%` }" />
                <SkeletonBlock class="catalog-skeleton-line small" />
              </span>
            </span>
          </div>
          <div
            v-else-if="state !== 'results'"
            class="catalog-empty"
            :class="{ error: state === 'error' }"
            aria-hidden="true">
            <Icon
              :path="state === 'error' ? mdiAlertCircleOutline : mdiMagnify"
              :size="28" />
            <p>
              <strong>{{
                state === "error"
                  ? "Search is unavailable"
                  : state === "empty"
                    ? "No matches"
                    : artistsOnly
                      ? "Find an artist"
                      : "Search your catalog"
              }}</strong>
              <span>{{
                state === "error"
                  ? "Could not load search results."
                  : state === "empty"
                    ? `Nothing matched “${query}”. Check the spelling or try another name.`
                    : "Enter 3 to 64 characters to search."
              }}</span>
            </p>
          </div>
          <button
            v-if="state === 'error'"
            type="button"
            class="button catalog-retry"
            @click="refetch()">
            Try again
          </button>
          <template v-for="group in groups" :key="group.kind">
            <section v-if="group.items.length" class="catalog-group">
              <h3 class="label">{{ group.label }}</h3>
              <div
                v-for="item in group.items"
                :key="item.id"
                class="catalog-result"
                :class="{
                  'playable-artwork-host': playable(group.kind, item),
                }">
                <PlayableArtwork
                  v-if="playable(group.kind, item)"
                  class="catalog-image catalog-play"
                  :name="item.name || item.id"
                  :artists="item.subtitle"
                  playable
                  :busy="playback.playing.value"
                  @play="play(item)" />
                <component
                  :is="artistsOnly ? 'button' : 'RouterLink'"
                  v-bind="
                    artistsOnly
                      ? { type: 'button' }
                      : {
                          to: {
                            name: 'stats-item',
                            params: { item: group.kind, id: item.id },
                          },
                        }
                  "
                  class="catalog-row"
                  data-search-result
                  @click="artistsOnly ? choose(item) : (open = false)">
                  <span
                    class="catalog-image"
                    :class="{
                      'catalog-artist-image': group.kind === 'artist',
                    }">
                    <img v-if="item.imageUrl" :src="item.imageUrl" alt="" />
                    <Icon v-else :path="mdiMusicNote" :size="18" />
                  </span>
                  <span class="catalog-label">
                    <strong>{{ item.name || item.id }}</strong>
                    <small v-if="item.subtitle">{{ item.subtitle }}</small>
                  </span>
                </component>
              </div>
            </section>
          </template>
        </div>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
  <PlaybackFeedback :actions="playback" />
</template>

<style scoped>
.catalog-backdrop {
  position: fixed;
  inset: 0;
  z-index: 40;
  background: rgb(0 0 0 / 45%);
}
.catalog-dialog {
  --catalog-top: clamp(16px, 18dvh, 180px);
  position: fixed;
  top: var(--catalog-top);
  left: 50%;
  z-index: 41;
  transform: translateX(-50%);
  display: flex;
  flex-direction: column;
  width: min(600px, calc(100% - 24px));
  /* A fixed height keeps the field in place while results arrive. */
  height: min(460px, calc(100dvh - var(--catalog-top) - 16px));
  overflow: hidden;
  border: 1px solid var(--line);
  border-radius: var(--radius);
  background: var(--surface);
  color: var(--text);
  box-shadow: 0 14px 40px rgb(0 0 0 / 40%);
}
.catalog-backdrop[data-state="open"] {
  animation: catalog-fade 160ms ease-out;
}
.catalog-backdrop[data-state="closed"] {
  animation: catalog-fade 120ms ease-in reverse;
}
.catalog-dialog[data-state="open"] {
  animation: catalog-enter 180ms cubic-bezier(0.2, 0.9, 0.3, 1);
}
.catalog-dialog[data-state="closed"] {
  animation: catalog-enter 120ms ease-in reverse;
}
@keyframes catalog-fade {
  from {
    opacity: 0;
  }
}
@keyframes catalog-enter {
  from {
    opacity: 0;
    transform: translateX(-50%) translateY(-6px) scale(0.98);
  }
}
.catalog-field {
  position: relative;
  display: flex;
  align-items: center;
  flex: none;
  gap: 8px;
  min-height: 52px;
  padding: 4px 8px 4px 16px;
  border-bottom: 1px solid var(--line);
  color: var(--muted);
}
.catalog-field::after {
  content: "";
  position: absolute;
  inset: auto 0 -1px;
  height: 2px;
  background: linear-gradient(
    90deg,
    transparent,
    var(--tint, var(--text)) 50%,
    transparent
  );
  background-size: 40% 100%;
  background-repeat: no-repeat;
  opacity: 0;
  transition: opacity 150ms ease;
}
.catalog-field.busy::after {
  opacity: 1;
  animation: catalog-progress 1.1s ease-in-out infinite;
}
@keyframes catalog-progress {
  from {
    background-position: -60% 0;
  }
  to {
    background-position: 160% 0;
  }
}
.catalog-field input {
  flex: 1;
  min-width: 0;
  padding: 12px 0;
  border: 0;
  outline: 0;
  background: transparent;
  color: var(--text);
  font: inherit;
  font-size: 16px;
}
.catalog-field input::placeholder {
  color: var(--muted);
}
.catalog-count {
  font-size: 12px;
  white-space: nowrap;
  opacity: 0;
  transition: opacity 150ms ease;
}
.catalog-count.visible {
  opacity: 1;
}
.catalog-close {
  display: grid;
  flex: none;
  place-items: center;
  width: 40px;
  height: 40px;
  padding: 0;
  border: 0;
  border-radius: var(--radius-s);
  background: transparent;
  color: var(--muted);
  cursor: pointer;
  transition:
    color 120ms ease,
    background-color 120ms ease;
}
.catalog-close:hover {
  color: var(--text);
  background: var(--line);
}
.catalog-results {
  position: relative;
  display: flex;
  flex: 1;
  flex-direction: column;
  min-height: 0;
  padding: 0 8px 4px;
  overflow: auto;
  overscroll-behavior: contain;
}
.catalog-group {
  padding-bottom: 8px;
}
.catalog-group h3 {
  margin: 12px 8px 4px;
  font-size: 11px;
  font-weight: 600;
}
.catalog-result {
  position: relative;
}
/* The play control sits over the row artwork, outside the result link. */
.catalog-image.catalog-play {
  position: absolute;
  inset-block-start: 50%;
  inset-inline-start: 8px;
  z-index: 1;
  translate: 0 -50%;
  background: transparent;
}
.catalog-result.playable-artwork-host:hover .catalog-row {
  background: color-mix(in srgb, var(--text) 9%, transparent);
}
.catalog-row {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  min-height: 50px;
  padding: 6px 8px;
  border: 0;
  border-radius: var(--radius-s);
  background: transparent;
  color: var(--text);
  font: inherit;
  text-align: left;
  text-decoration: none;
  cursor: pointer;
  transition: background-color 100ms ease;
}
.catalog-row:hover,
.catalog-row:focus-visible {
  background: color-mix(in srgb, var(--text) 9%, transparent);
}
.catalog-row:active {
  background: color-mix(in srgb, var(--text) 14%, transparent);
}
.catalog-row:focus-visible {
  outline-offset: -2px;
}
.catalog-image,
.catalog-skeleton-image {
  display: grid;
  flex: none;
  place-items: center;
  width: 38px;
  height: 38px;
  overflow: hidden;
  border-radius: var(--radius-s);
  background: var(--line);
  color: var(--muted);
}
.catalog-skeleton-image {
  background: color-mix(in srgb, var(--text) 10%, transparent);
}
.catalog-artist-image {
  border-radius: 50%;
}
.catalog-image img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.catalog-label {
  display: grid;
  min-width: 0;
}
.catalog-label :is(strong, small) {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.catalog-label strong {
  font-weight: 600;
}
.catalog-label small {
  color: var(--muted);
  font-size: 12.5px;
}
.catalog-skeleton {
  display: grid;
  padding-top: 36px;
}
.catalog-skeleton-row {
  display: flex;
  align-items: center;
  gap: 10px;
  min-height: 50px;
  padding: 6px 8px;
}
.catalog-skeleton-text {
  display: grid;
  flex: 1;
  gap: 7px;
}
.catalog-skeleton-line {
  height: 11px;
}
.catalog-skeleton-line.small {
  width: 32%;
  height: 9px;
}
.catalog-empty {
  display: grid;
  flex: 1;
  align-content: center;
  justify-items: center;
  gap: 10px;
  padding: 24px 16px 8px;
  color: var(--muted);
  text-align: center;
}
.catalog-empty p {
  display: grid;
  gap: 4px;
  max-width: 34ch;
  margin: 0;
  line-height: 1.45;
  overflow-wrap: anywhere;
}
.catalog-empty strong {
  color: var(--text);
  font-size: 15px;
  font-weight: 600;
}
.catalog-empty.error :deep(svg) {
  color: var(--down);
}
.catalog-retry {
  align-self: center;
  min-height: 40px;
  margin: 4px 8px 28px;
}
.catalog-sr-only {
  position: absolute;
  width: 1px;
  height: 1px;
  clip-path: inset(50%);
  overflow: hidden;
  white-space: nowrap;
}
@media (max-width: 560px) {
  .catalog-dialog {
    --catalog-top: max(12px, env(safe-area-inset-top));
    height: calc(
      100dvh - var(--catalog-top) - max(12px, env(safe-area-inset-bottom))
    );
  }
  .catalog-count {
    display: none;
  }
}
@media (prefers-reduced-motion: reduce) {
  .catalog-backdrop[data-state],
  .catalog-dialog[data-state] {
    animation: none;
  }
  .catalog-field.busy::after {
    animation: none;
    background: var(--tint, var(--text));
    opacity: 0.5;
  }
  .catalog-count,
  .catalog-close,
  .catalog-row {
    transition: none;
  }
}
</style>
