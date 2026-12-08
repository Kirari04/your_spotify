<script setup lang="ts">
import { mdiClose, mdiMagnify, mdiMusicNote } from "@mdi/js";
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
import type { CatalogEntry } from "../gen/yourspotify/v1/catalog_pb";
import { useCatalogSearch, validSearch } from "./catalog";

const open = defineModel<boolean>("open", { required: true });
const props = defineProps<{
  artistsOnly?: boolean;
  excludedArtistIds?: string[];
}>();
const emit = defineEmits<{ select: [artist: CatalogEntry] }>();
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
        <div class="catalog-field">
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
          <span v-if="count" class="catalog-count" aria-hidden="true">{{
            status
          }}</span>
          <DialogClose as-child>
            <button
              type="button"
              class="catalog-close"
              aria-label="Close search">
              <Icon :path="mdiClose" :size="20" />
            </button>
          </DialogClose>
        </div>
        <div ref="results" class="catalog-results">
          <p
            :class="count ? 'catalog-sr-only' : 'catalog-status'"
            role="status">
            {{ status }}
          </p>
          <button
            v-if="isError && queryValid && !searching"
            type="button"
            class="button catalog-retry"
            @click="refetch()">
            Try again
          </button>
          <template v-for="group in groups" :key="group.kind">
            <section v-if="group.items.length" class="catalog-group">
              <h3>{{ group.label }}</h3>
              <component
                :is="artistsOnly ? 'button' : 'RouterLink'"
                v-for="item in group.items"
                :key="item.id"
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
                  :class="{ 'catalog-artist-image': group.kind === 'artist' }">
                  <img v-if="item.imageUrl" :src="item.imageUrl" alt="" />
                  <Icon v-else :path="mdiMusicNote" :size="18" />
                </span>
                <span class="catalog-label">
                  <strong>{{ item.name || item.id }}</strong>
                  <small v-if="item.subtitle">{{ item.subtitle }}</small>
                </span>
              </component>
            </section>
          </template>
        </div>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>

<style scoped>
.catalog-backdrop {
  position: fixed;
  inset: 0;
  z-index: 40;
  background: rgb(0 0 0 / 45%);
}
.catalog-dialog {
  position: fixed;
  top: clamp(16px, 20dvh, 200px);
  left: 50%;
  z-index: 41;
  transform: translateX(-50%);
  display: flex;
  flex-direction: column;
  width: min(600px, calc(100% - 24px));
  max-height: min(460px, calc(100dvh - clamp(16px, 20dvh, 200px) - 16px));
  overflow: hidden;
  border: 1px solid var(--line);
  border-radius: var(--radius);
  background: var(--surface);
  color: var(--text);
  box-shadow: 0 14px 40px rgb(0 0 0 / 40%);
}
.catalog-field {
  display: flex;
  align-items: center;
  flex: none;
  gap: 8px;
  padding: 4px 10px 4px 16px;
  border-bottom: 1px solid var(--line);
  color: var(--muted);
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
  white-space: nowrap;
}
.catalog-close {
  display: grid;
  place-items: center;
  width: 36px;
  height: 36px;
  padding: 0;
  border: 0;
  border-radius: var(--radius-s);
  background: transparent;
  color: var(--muted);
  cursor: pointer;
}
.catalog-close:hover {
  color: var(--text);
  background: var(--line);
}
.catalog-results {
  padding: 0 8px;
  overflow: auto;
  overscroll-behavior: contain;
}
.catalog-group {
  padding-bottom: 8px;
}
.catalog-group h3 {
  margin: 11px 8px 4px;
  color: var(--muted);
  font-size: 13px;
}
.catalog-row {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  padding: 6px 8px;
  border: 0;
  border-radius: var(--radius-s);
  background: transparent;
  color: var(--text);
  font: inherit;
  text-align: left;
  text-decoration: none;
  cursor: pointer;
}
.catalog-row:hover,
.catalog-row:focus-visible {
  background: color-mix(in srgb, var(--text) 9%, transparent);
}
.catalog-row:focus-visible {
  outline-offset: -2px;
}
.catalog-image {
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
.catalog-label small,
.catalog-status {
  color: var(--muted);
}
.catalog-status {
  margin: 12px 8px;
}
.catalog-retry {
  margin: 0 8px 12px;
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
    top: max(12px, env(safe-area-inset-top));
    max-height: calc(
      100dvh - max(12px, env(safe-area-inset-top)) -
        max(12px, env(safe-area-inset-bottom))
    );
  }
  .catalog-count {
    display: none;
  }
}
</style>
