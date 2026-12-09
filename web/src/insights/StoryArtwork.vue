<script setup lang="ts">
import { computed, ref } from "vue";

import type { RankedItem } from "../gen/yourspotify/v1/statistics_pb";
import type { PlaybackActions } from "../playback/actions";
import { canPlayArtwork } from "../playback/artwork";
import PlayableArtwork from "../playback/PlayableArtwork.vue";

const props = defineProps<{
  item?: RankedItem;
  round?: boolean;
  // Song artwork plays the song for the signed-in owner.
  playback?: PlaybackActions;
}>();
const failed = ref("");
const playable = computed(() => canPlayArtwork(props.playback, props.item?.id));
</script>

<template>
  <PlayableArtwork
    class="story-artwork"
    :class="{ 'story-artwork-round': round }"
    :name="item?.name ?? ''"
    :artists="item?.subtitle"
    :playable="playable"
    :busy="playback?.playing.value"
    @play="item && playback?.run('play', [item.id])">
    <img
      v-if="item?.imageUrl && failed !== item.imageUrl"
      :src="item.imageUrl"
      alt=""
      loading="lazy"
      @error="failed = item.imageUrl" />
    <span v-else>{{ item?.name.charAt(0).toUpperCase() }}</span>
  </PlayableArtwork>
</template>
