<script setup lang="ts">
import {
  mdiAlertCircleOutline,
  mdiCheckCircle,
  mdiOpenInNew,
  mdiPlaylistMusic,
} from "@mdi/js";
import {
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogOverlay,
  DialogPortal,
  DialogRoot,
  DialogTitle,
} from "reka-ui";
import { computed, nextTick, onUnmounted, ref, shallowRef, watch } from "vue";
import { useRoute } from "vue-router";

import Icon from "../components/Icon.vue";
import LoadingSpinner from "../components/LoadingSpinner.vue";
import SkeletonBlock from "../components/SkeletonBlock.vue";
import type { Playlist } from "../gen/yourspotify/v1/playback_pb";
import { rememberReturn } from "../router";
import {
  actionError,
  appendProgress,
  appendRequestSize,
  playbackClient,
  trackCount,
  createOutcomeUncertain,
  type ActionError,
  type PlaylistSelection,
} from "./actions";

const { selection } = defineProps<{ selection: PlaylistSelection }>();
const emit = defineEmits<{ close: [] }>();
const route = useRoute();
const mode = ref(selection.ranked ? "create" : "existing");
const name = ref("");
const isPublic = ref(true);
const selectedId = ref("");
const count = ref(selection.ids.length);
const heading = ref<HTMLElement>();
const pending = ref(false);
const failure = shallowRef<ActionError>();
const uncertain = ref(false);
const success = ref(false);
const confirmed = ref(0);
const destination = shallowRef<Playlist>();
const remaining = computed(() => ids.value.length - confirmed.value);
const ids = computed(() => selection.ids.slice(0, count.value));
const countValid = computed(
  () =>
    Number.isInteger(count.value) &&
    count.value > 0 &&
    count.value <= selection.ids.length,
);
const nameValid = computed(() => {
  const size = Array.from(name.value.trim()).length;
  return size > 0 && size <= 100;
});

const playlists = shallowRef<Playlist[]>([]);
const nextOffset = ref<number | undefined>(0);
const listLoading = ref(false);
const listError = shallowRef<ActionError>();
const listRequest = new AbortController();
const chosen = computed(() =>
  playlists.value.find((playlist) => playlist.id === selectedId.value),
);

async function loadPlaylists() {
  if (
    listLoading.value ||
    nextOffset.value === undefined ||
    !selection.isCurrent()
  )
    return;
  listLoading.value = true;
  listError.value = undefined;
  try {
    // Following-only pages can be empty, even when more owned playlists exist.
    do {
      const offset: number = nextOffset.value;
      const response = await playbackClient.listPlaylists(
        { offset },
        { signal: listRequest.signal },
      );
      if (!selection.isCurrent() || listRequest.signal.aborted) return;
      if (response.nextOffset !== undefined && response.nextOffset <= offset) {
        throw new Error("Invalid next playlist offset");
      }
      const known = new Set(playlists.value.map((playlist) => playlist.id));
      const newPlaylists = response.playlists.filter(
        (playlist) => !known.has(playlist.id),
      );
      playlists.value = [...playlists.value, ...newPlaylists];
      nextOffset.value = response.nextOffset;
      if (newPlaylists.length) break;
    } while (nextOffset.value !== undefined);
  } catch (error) {
    if (selection.isCurrent() && !listRequest.signal.aborted) {
      listError.value = actionError(error, "Could not load playlists.");
    }
  } finally {
    listLoading.value = false;
  }
}

watch(
  mode,
  (value) => {
    failure.value = undefined;
    if (value === "existing" && !playlists.value.length) void loadPlaylists();
  },
  { immediate: true },
);
onUnmounted(() => listRequest.abort());

const canSubmit = computed(
  () =>
    !pending.value &&
    !uncertain.value &&
    !success.value &&
    countValid.value &&
    (destination.value ||
      (mode.value === "existing" ? chosen.value : nameValid.value)),
);
const submitLabel = computed(() => {
  if (pending.value) return "Saving…";
  if (destination.value)
    return confirmed.value
      ? `Add remaining ${trackCount(remaining.value)}`
      : "Add tracks";
  if (mode.value === "create") return "Create playlist and add tracks";
  return `Add ${trackCount(ids.value.length)}`;
});

async function submit() {
  if (!canSubmit.value || !selection.isCurrent()) return;
  failure.value = undefined;
  pending.value = true;
  try {
    let playlist = destination.value ?? chosen.value;
    if (!destination.value && mode.value === "create") {
      try {
        const response = await playbackClient.createPlaylist({
          name: name.value.trim(),
          public: isPublic.value,
        });
        if (!response.playlist?.id) throw new Error("Missing playlist");
        playlist = response.playlist;
        destination.value = playlist;
      } catch (error) {
        if (selection.isCurrent()) {
          uncertain.value = createOutcomeUncertain(error);
          failure.value = actionError(
            error,
            "Spotify could not confirm the playlist was created.",
          );
        }
        return;
      }
    }
    if (!playlist) return;
    const tracks = ids.value;
    while (confirmed.value < tracks.length && selection.isCurrent()) {
      const batch = tracks.slice(
        confirmed.value,
        confirmed.value + appendRequestSize,
      );
      try {
        const response = await playbackClient.addTracksToPlaylist({
          playlistId: playlist.id,
          trackIds: batch,
        });
        if (response.addedCount !== batch.length)
          throw new Error("Unexpected playlist append count");
        confirmed.value += response.addedCount;
      } catch (error) {
        if (selection.isCurrent()) {
          const progress = appendProgress(error, batch.length);
          confirmed.value += progress.confirmed;
          uncertain.value = progress.uncertain;
          if (confirmed.value || uncertain.value) destination.value = playlist;
          failure.value = actionError(
            error,
            "Spotify could not finish adding the tracks.",
          );
        }
        return;
      }
    }
    if (selection.isCurrent()) {
      destination.value = playlist;
      success.value = true;
    }
  } finally {
    pending.value = false;
    if (selection.isCurrent() && (success.value || failure.value)) {
      await nextTick();
      heading.value?.focus({ preventScroll: true });
    }
  }
}

function focusHeading(event: Event) {
  event.preventDefault();
  heading.value?.focus({ preventScroll: true });
}

function restoreFocus(event: Event) {
  event.preventDefault();
  if (selection.isCurrent() && selection.opener?.isConnected)
    selection.opener.focus({ preventScroll: true });
}
</script>

<template>
  <DialogRoot :open="true" @update:open="!$event && !pending && emit('close')">
    <DialogPortal>
      <DialogOverlay class="playlist-backdrop" />
      <DialogContent
        class="playlist-panel"
        @open-auto-focus="focusHeading"
        @close-auto-focus="restoreFocus"
        @escape-key-down="pending && $event.preventDefault()"
        @interact-outside="$event.preventDefault()">
        <DialogTitle as-child>
          <h2 ref="heading" tabindex="-1">
            {{ selection.ranked ? "Create playlist" : "Add to playlist" }}
          </h2>
        </DialogTitle>
        <DialogDescription>
          {{
            selection.ranked
              ? "Save songs from this ranking in order."
              : `Add ${trackCount(selection.ids.length)} in selection order.`
          }}
        </DialogDescription>

        <fieldset v-if="!destination && !uncertain" :disabled="pending">
          <legend>Playlist destination</legend>
          <div class="playlist-modes">
            <label>
              <input v-model="mode" type="radio" value="create" /> Create new
            </label>
            <label>
              <input v-model="mode" type="radio" value="existing" /> Add to
              existing
            </label>
          </div>
          <template v-if="mode === 'create'">
            <label class="playlist-field">
              Playlist name
              <input v-model="name" type="text" autocomplete="off" />
            </label>
            <p v-if="name.trim() && !nameValid" role="status">
              Enter a name of 100 characters or fewer.
            </p>
            <label class="playlist-check">
              <input v-model="isPublic" type="checkbox" /> Public playlist
            </label>
          </template>
          <template v-else>
            <div
              v-if="!playlists.length && listLoading"
              class="playlist-field"
              aria-hidden="true">
              <SkeletonBlock class="playlist-skeleton-label" />
              <SkeletonBlock class="playlist-skeleton-control" />
            </div>
            <label v-if="playlists.length" class="playlist-field">
              Your playlists
              <select v-model="selectedId">
                <option disabled value="">Choose a playlist</option>
                <option
                  v-for="playlist in playlists"
                  :key="playlist.id"
                  :value="playlist.id">
                  {{ playlist.name
                  }}{{ playlist.public === false ? " (private)" : "" }}
                </option>
              </select>
            </label>
            <p v-if="listLoading" class="playlist-muted" role="status">
              Loading your playlists…
            </p>
            <div
              v-if="!listLoading && !playlists.length && !listError"
              class="playlist-empty">
              <Icon :path="mdiPlaylistMusic" :size="22" />
              <p>
                No owned playlists found.
                <span>Create a new playlist instead.</span>
              </p>
            </div>
            <div v-if="listError" role="alert" class="playlist-note error">
              <Icon :path="mdiAlertCircleOutline" :size="20" />
              <p>
                {{ listError.message }}
                <a
                  v-if="listError.reconnect"
                  href="/oauth/spotify"
                  @click="rememberReturn(route.fullPath)">
                  Reconnect Spotify
                </a>
              </p>
            </div>
            <button
              v-if="
                nextOffset !== undefined && (!listLoading || playlists.length)
              "
              type="button"
              class="button playlist-more"
              :aria-disabled="listLoading"
              @click="loadPlaylists">
              <LoadingSpinner v-if="listLoading" />
              {{
                listLoading
                  ? "Loading playlists…"
                  : listError
                    ? "Retry loading playlists"
                    : "Load more playlists"
              }}
            </button>
            <p class="playlist-hint">
              Missing a private playlist? Try signing out and back in to refresh
              Spotify playlist access.
            </p>
          </template>
          <label v-if="selection.ranked" class="playlist-field">
            Number of top songs
            <input
              v-model.number="count"
              type="number"
              min="1"
              :max="selection.ids.length" />
          </label>
        </fieldset>

        <div v-if="pending" class="playlist-progress">
          <p role="status">
            Saving to Spotify… {{ trackCount(confirmed) }} confirmed.
          </p>
          <progress
            :value="confirmed || undefined"
            :max="ids.length"
            aria-label="Tracks confirmed by Spotify" />
        </div>
        <div v-if="success" class="playlist-note success">
          <Icon :path="mdiCheckCircle" :size="20" />
          <p role="status">
            Added {{ trackCount(confirmed) }} to {{ destination?.name }}.
          </p>
        </div>
        <div v-if="failure" role="alert" class="playlist-note error">
          <Icon :path="mdiAlertCircleOutline" :size="20" />
          <div class="playlist-error">
            <p>{{ failure.message }}</p>
            <p v-if="destination">
              Spotify confirmed {{ trackCount(confirmed) }} of
              {{ ids.length }} added.
            </p>
            <p v-if="uncertain">
              {{
                destination
                  ? "Spotify may have added more tracks. Inspect the playlist in Spotify before adding anything else."
                  : "Check your Spotify library for the playlist before creating it again."
              }}
            </p>
            <a
              v-if="failure.reconnect"
              href="/oauth/spotify"
              @click="rememberReturn(route.fullPath)"
              >Reconnect Spotify</a
            >
          </div>
        </div>
        <a
          v-if="destination && !pending"
          class="playlist-link"
          :href="`https://open.spotify.com/playlist/${encodeURIComponent(destination.id)}`"
          target="_blank"
          rel="noopener noreferrer">
          Open playlist in Spotify
          <Icon :path="mdiOpenInNew" :size="15" />
        </a>
        <a
          v-else-if="uncertain"
          class="playlist-link"
          href="https://open.spotify.com/collection/playlists"
          target="_blank"
          rel="noopener noreferrer">
          Open Spotify library
          <Icon :path="mdiOpenInNew" :size="15" />
        </a>

        <div class="playlist-buttons">
          <DialogClose as-child>
            <button type="button" class="button" :disabled="pending">
              {{ success || uncertain || destination ? "Close" : "Cancel" }}
            </button>
          </DialogClose>
          <button
            v-if="!success && !uncertain"
            type="button"
            class="button primary"
            :disabled="!canSubmit"
            :aria-busy="pending"
            @click="submit">
            <LoadingSpinner v-if="pending" />
            {{ submitLabel }}
          </button>
        </div>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>

<style scoped>
.playlist-backdrop {
  position: fixed;
  inset: 0;
  z-index: 30;
  background: rgb(0 0 0 / 55%);
}

.playlist-panel {
  --playlist-top: clamp(12px, 12dvh, 120px);
  position: fixed;
  /* Anchored to the top so the heading stays put as sections appear. */
  inset: var(--playlist-top) auto auto 50%;
  z-index: 31;
  display: grid;
  gap: 14px;
  width: min(30rem, calc(100% - 24px));
  max-height: calc(100dvh - var(--playlist-top) - 12px);
  overflow: auto;
  overscroll-behavior: contain;
  transform: translateX(-50%);
  padding: clamp(16px, 4vw, 24px);
  border: 1px solid var(--line);
  border-radius: var(--radius);
  background: var(--surface);
  color: var(--text);
  box-shadow: 0 14px 40px rgb(0 0 0 / 40%);
  overflow-wrap: anywhere;
}

.playlist-backdrop[data-state="open"] {
  animation: playlist-fade 160ms ease-out;
}
.playlist-backdrop[data-state="closed"] {
  animation: playlist-fade 120ms ease-in reverse;
}
.playlist-panel[data-state="open"] {
  animation: playlist-enter 200ms cubic-bezier(0.2, 0.9, 0.3, 1);
}
.playlist-panel[data-state="closed"] {
  animation: playlist-enter 120ms ease-in reverse;
}
@keyframes playlist-fade {
  from {
    opacity: 0;
  }
}
@keyframes playlist-enter {
  from {
    opacity: 0;
    transform: translateX(-50%) translateY(8px) scale(0.98);
  }
}

.playlist-panel h2 {
  font-size: 20px;
  outline: none;
}

.playlist-panel p {
  margin: 0;
  line-height: 1.45;
}

.playlist-panel > p:first-of-type {
  margin-top: -6px;
  color: var(--muted);
}

.playlist-panel fieldset {
  display: grid;
  gap: 10px;
  min-inline-size: 0;
  margin: 0;
  padding: 0;
  border: 0;
}

.playlist-panel legend {
  margin-block-end: 4px;
  font-weight: 600;
}

.playlist-modes,
.playlist-buttons {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 12px;
}

.playlist-modes label,
.playlist-check {
  display: flex;
  min-height: 44px;
  align-items: center;
  gap: 8px;
  cursor: pointer;
}

.playlist-modes input,
.playlist-check input {
  width: 18px;
  height: 18px;
  margin: 0;
  accent-color: var(--tint, var(--text));
}

.playlist-field {
  display: grid;
  gap: 6px;
}

.playlist-field :is(input, select) {
  width: 100%;
  min-width: 0;
  min-height: 44px;
  padding: 6px 10px;
  border: 1px solid var(--line);
  border-radius: var(--radius-s);
  background: var(--bg);
  color: var(--text);
  font: inherit;
  transition: border-color 120ms ease;
}

.playlist-field :is(input, select):hover:not(:disabled) {
  border-color: color-mix(in srgb, var(--text) 30%, var(--line));
}

.playlist-skeleton-label {
  width: 7.5em;
  height: 1em;
  margin-block: 2px;
}

.playlist-skeleton-control {
  width: 100%;
  height: 44px;
}

.playlist-hint,
.playlist-muted {
  color: var(--muted);
}

.playlist-hint {
  font-size: 13px;
}

.playlist-empty {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 12px;
  border: 1px dashed var(--line);
  border-radius: var(--radius);
  color: var(--muted);
}

.playlist-empty p {
  display: grid;
  color: var(--text);
}

.playlist-empty span {
  color: var(--muted);
}

.playlist-note {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 10px 12px;
  border: 1px solid var(--line);
  border-radius: var(--radius);
  animation: playlist-reveal 180ms ease-out;
}

.playlist-note > :first-child {
  flex: none;
  margin-top: 1px;
}

.playlist-note.success > :first-child {
  color: var(--up);
}

.playlist-note.error {
  border-color: color-mix(in srgb, var(--down) 45%, var(--line));
  background: color-mix(in srgb, var(--down) 8%, transparent);
}

.playlist-note.error > :first-child {
  color: var(--down);
}

.playlist-error {
  display: grid;
  gap: 6px;
}

.playlist-progress {
  display: grid;
  gap: 8px;
}

.playlist-progress progress {
  width: 100%;
  height: 6px;
  overflow: hidden;
  border: 0;
  border-radius: 999px;
  background: var(--line);
  accent-color: var(--tint, var(--text));
  appearance: none;
}

.playlist-progress progress::-webkit-progress-bar {
  background: var(--line);
}

.playlist-progress progress::-webkit-progress-value {
  background: var(--tint, var(--text));
  transition: width 200ms ease;
}

.playlist-progress progress::-moz-progress-bar {
  background: var(--tint, var(--text));
}

.playlist-link {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  justify-self: start;
  min-height: 32px;
  font-weight: 600;
  text-underline-offset: 3px;
}

.playlist-buttons {
  justify-content: flex-end;
  margin-block-start: 4px;
}

.playlist-panel button {
  min-height: 44px;
  gap: 8px;
  transition:
    opacity 120ms ease,
    background-color 120ms ease;
}

.playlist-panel
  .button:not(.primary):hover:not(:disabled, [aria-disabled="true"]) {
  background: color-mix(in srgb, var(--text) 7%, var(--surface));
}

.playlist-panel .button.primary:hover:not(:disabled) {
  opacity: 0.9;
}

.playlist-more {
  justify-self: start;
}

.playlist-panel button:disabled,
.playlist-panel button[aria-disabled="true"] {
  opacity: 0.55;
}

.playlist-panel .button.primary[aria-busy="true"] {
  opacity: 0.8;
}

@keyframes playlist-reveal {
  from {
    opacity: 0;
    transform: translateY(-3px);
  }
}

@media (max-width: 560px) {
  .playlist-panel {
    --playlist-top: max(12px, env(safe-area-inset-top));
  }

  .playlist-buttons > * {
    flex: 1 1 10rem;
  }
}

@media (prefers-reduced-motion: reduce) {
  .playlist-backdrop[data-state],
  .playlist-panel[data-state],
  .playlist-note {
    animation: none;
  }

  .playlist-panel button,
  .playlist-field :is(input, select),
  .playlist-progress progress::-webkit-progress-value {
    transition: none;
  }
}
</style>
