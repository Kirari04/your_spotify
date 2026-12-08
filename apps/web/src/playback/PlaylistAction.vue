<script setup lang="ts">
import { mdiPlaylistPlus } from "@mdi/js";

import Icon from "../components/Icon.vue";
import type { SessionUser } from "../gen/yourspotify/v1/app_pb";
import { isSpotifyTrack, usePlaybackActions } from "./actions";
import PlaybackFeedback from "./PlaybackFeedback.vue";

const props = defineProps<{
  user?: SessionUser | null;
  trackIds: string[];
  label: string;
  pending?: boolean;
}>();
const actions = usePlaybackActions(() => props.user);

function open(event: MouseEvent) {
  const button = event.currentTarget as HTMLButtonElement;
  void actions.run("playlist", props.trackIds, button, true);
}
</script>

<template>
  <button
    v-if="actions.enabled.value && trackIds.some(isSpotifyTrack)"
    class="button playlist-action"
    type="button"
    :disabled="pending"
    :aria-label="label"
    @click="open">
    <Icon :path="mdiPlaylistPlus" :size="18" /> Create playlist
  </button>
  <PlaybackFeedback :actions="actions" />
</template>

<style scoped>
.playlist-action {
  gap: 7px;
  white-space: nowrap;
}
</style>
