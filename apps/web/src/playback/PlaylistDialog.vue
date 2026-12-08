<script setup lang="ts">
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
            <p v-if="listLoading" role="status">Loading your playlists…</p>
            <p v-else-if="!playlists.length && !listError">
              No owned playlists found.
            </p>
            <p v-if="listError" role="alert">
              {{ listError.message }}
              <a
                v-if="listError.reconnect"
                href="/oauth/spotify"
                @click="rememberReturn(route.fullPath)">
                Reconnect Spotify
              </a>
            </p>
            <button
              v-if="nextOffset !== undefined && !listLoading"
              type="button"
              class="button"
              @click="loadPlaylists">
              {{
                listError ? "Retry loading playlists" : "Load more playlists"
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

        <p v-if="pending" role="status">
          Saving to Spotify… {{ trackCount(confirmed) }} confirmed.
        </p>
        <p v-if="success" role="status">
          Added {{ trackCount(confirmed) }} to {{ destination?.name }}.
        </p>
        <div v-if="failure" role="alert" class="playlist-error">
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
        <a
          v-if="destination && !pending"
          :href="`https://open.spotify.com/playlist/${encodeURIComponent(destination.id)}`"
          target="_blank"
          rel="noopener noreferrer">
          Open playlist in Spotify
        </a>
        <a
          v-else-if="uncertain"
          href="https://open.spotify.com/collection/playlists"
          target="_blank"
          rel="noopener noreferrer">
          Open Spotify library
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
            @click="submit">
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
  position: fixed;
  inset: 50% auto auto 50%;
  z-index: 31;
  display: grid;
  gap: 12px;
  width: min(29rem, calc(100% - 24px));
  max-height: calc(100dvh - 24px);
  overflow: auto;
  transform: translate(-50%, -50%);
  padding: clamp(16px, 4vw, 24px);
  border: 1px solid var(--line);
  border-radius: var(--radius);
  background: var(--surface);
  color: var(--text);
  box-shadow: 0 14px 40px rgb(0 0 0 / 40%);
  overflow-wrap: anywhere;
}

.playlist-panel h2 {
  font-size: 20px;
}

.playlist-panel p {
  margin: 0;
  line-height: 1.45;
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
  gap: 6px;
  cursor: pointer;
}

.playlist-field {
  display: grid;
  gap: 4px;
}

.playlist-field :is(input, select) {
  width: 100%;
  min-width: 0;
  min-height: 44px;
  padding: 6px 8px;
  border: 1px solid var(--line);
  border-radius: var(--radius-s);
  background: var(--bg);
  color: var(--text);
  font: inherit;
}

.playlist-hint {
  color: var(--muted);
}

.playlist-error {
  display: grid;
  gap: 6px;
}

.playlist-buttons {
  justify-content: flex-end;
  margin-block-start: 4px;
}

.playlist-panel button {
  min-height: 44px;
}

.playlist-panel button:disabled {
  opacity: 0.55;
}
</style>
