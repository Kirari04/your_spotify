<script setup lang="ts">
import { mdiAlertCircleOutline, mdiCheckCircle, mdiClose } from "@mdi/js";
import { useRoute } from "vue-router";

import Icon from "../components/Icon.vue";
import LoadingSpinner from "../components/LoadingSpinner.vue";
import { rememberReturn } from "../router";
import type { PlaybackActions } from "./actions";
import PlaylistDialog from "./PlaylistDialog.vue";

const props = defineProps<{ actions: PlaybackActions }>();
const { notice, playlist, playing, pendingAction } = props.actions;
const route = useRoute();
</script>

<template>
  <PlaylistDialog
    v-if="playlist"
    :selection="playlist"
    @close="actions.closePlaylist()" />
  <Transition name="playback-notice">
    <div
      v-if="notice || playing"
      class="playback-notice"
      :class="{ failed: notice?.failed }">
      <LoadingSpinner v-if="!notice" class="playback-notice-icon pending" />
      <Icon
        v-else
        class="playback-notice-icon"
        :path="notice.failed ? mdiAlertCircleOutline : mdiCheckCircle"
        :size="20" />
      <div
        class="playback-notice-text"
        :role="notice?.failed ? 'alert' : 'status'">
        {{
          notice
            ? notice.message
            : pendingAction === "queue"
              ? "Adding to your Spotify queue…"
              : "Starting playback in Spotify…"
        }}
        <a
          v-if="notice?.reconnect"
          href="/oauth/spotify"
          @click="rememberReturn(route.fullPath)"
          >Reconnect Spotify</a
        >
      </div>
      <button
        v-if="notice"
        type="button"
        class="icon-button"
        aria-label="Dismiss playback message"
        @click="notice = undefined">
        <Icon :path="mdiClose" :size="18" />
      </button>
    </div>
  </Transition>
</template>

<style scoped>
.playback-notice {
  position: fixed;
  inset: auto 16px
    calc(76px + var(--player-offset, 0px) + env(safe-area-inset-bottom)) auto;
  z-index: 15;
  display: flex;
  align-items: center;
  gap: 10px;
  max-width: min(28rem, calc(100vw - 32px));
  min-height: 48px;
  padding: 6px 6px 6px 12px;
  background: var(--surface);
  color: var(--text);
  border: 1px solid var(--line);
  border-radius: var(--radius);
  box-shadow: 0 8px 24px #0004;
}

.playback-notice.failed {
  border-color: color-mix(in srgb, var(--down) 45%, var(--line));
}

.playback-notice-icon {
  flex: none;
  color: var(--up);
}

.playback-notice.failed .playback-notice-icon {
  color: var(--down);
}

.playback-notice-text {
  min-width: 0;
  padding-block: 4px;
  line-height: 1.4;
  overflow-wrap: anywhere;
}

.playback-notice-text a {
  margin-inline-start: 4px;
  font-weight: 600;
  text-underline-offset: 3px;
}

.playback-notice button {
  flex: none;
  min-width: 36px;
  min-height: 36px;
  color: var(--muted);
}

.playback-notice button:hover {
  color: var(--text);
}

.playback-notice-icon.pending {
  margin: 2px;
  color: var(--muted);
  font-size: 16px;
}

.playback-notice-enter-active,
.playback-notice-leave-active {
  transition:
    opacity 180ms ease,
    transform 180ms cubic-bezier(0.2, 0.9, 0.3, 1);
}

.playback-notice-enter-from,
.playback-notice-leave-to {
  opacity: 0;
  transform: translateY(8px);
}

@media (prefers-reduced-motion: reduce) {
  .playback-notice-enter-active,
  .playback-notice-leave-active {
    transition: opacity 120ms ease;
  }

  .playback-notice-enter-from,
  .playback-notice-leave-to {
    transform: none;
  }
}
</style>
