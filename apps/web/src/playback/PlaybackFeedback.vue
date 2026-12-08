<script setup lang="ts">
import { useRoute } from "vue-router";

import { rememberHistory } from "../router";
import type { PlaybackActions } from "./actions";
import PlaylistDialog from "./PlaylistDialog.vue";

const props = defineProps<{ actions: PlaybackActions }>();
const { notice, playlist } = props.actions;
const route = useRoute();
</script>

<template>
  <PlaylistDialog
    v-if="playlist"
    :selection="playlist"
    @close="actions.closePlaylist()" />
  <div v-if="notice" class="playback-notice">
    <div :role="notice.failed ? 'alert' : 'status'">
      {{ notice.message }}
      <a
        v-if="notice.reconnect"
        href="/oauth/spotify"
        @click="rememberHistory(route.fullPath)"
        >Reconnect Spotify</a
      >
    </div>
    <button
      type="button"
      class="icon-button"
      aria-label="Dismiss playback message"
      @click="notice = undefined">
      ×
    </button>
  </div>
</template>

<style scoped>
.playback-notice {
  position: fixed;
  inset: auto 16px 76px auto;
  z-index: 15;
  display: flex;
  align-items: center;
  gap: 12px;
  max-width: min(28rem, calc(100vw - 32px));
  padding: 8px 12px;
  background: var(--surface);
  color: var(--text);
  border: 1px solid var(--line);
  border-radius: var(--radius);
  box-shadow: 0 8px 24px #0004;
}

.playback-notice button {
  min-width: 32px;
  min-height: 32px;
}
</style>
