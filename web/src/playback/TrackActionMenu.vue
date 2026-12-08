<script setup lang="ts">
import {
  mdiDotsVertical,
  mdiPlay,
  mdiPlaylistPlay,
  mdiPlaylistPlus,
} from "@mdi/js";
import {
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuPortal,
  DropdownMenuRoot,
  DropdownMenuTrigger,
} from "reka-ui";
import { ref } from "vue";

import Icon from "../components/Icon.vue";
import type { TrackAction } from "./actions";

defineProps<{ name: string; playing: boolean }>();
const emit = defineEmits<{ action: [TrackAction, HTMLElement | undefined] }>();
const trigger = ref<HTMLButtonElement>();
</script>

<template>
  <DropdownMenuRoot>
    <DropdownMenuTrigger as-child>
      <button
        ref="trigger"
        type="button"
        class="icon-button track-actions-button"
        :aria-label="`Options for ${name}`">
        <Icon :path="mdiDotsVertical" :size="20" />
      </button>
    </DropdownMenuTrigger>
    <DropdownMenuPortal>
      <DropdownMenuContent class="menu" align="end" :collision-padding="8">
        <DropdownMenuLabel class="menu-label">{{ name }}</DropdownMenuLabel>
        <DropdownMenuItem
          class="menu-item"
          :disabled="playing"
          @select="emit('action', 'play', trigger)">
          <Icon :path="mdiPlay" :size="18" /> Play
        </DropdownMenuItem>
        <DropdownMenuItem
          class="menu-item"
          :disabled="playing"
          @select="emit('action', 'queue', trigger)">
          <Icon :path="mdiPlaylistPlay" :size="18" /> Add to queue
        </DropdownMenuItem>
        <DropdownMenuItem
          class="menu-item"
          @select="emit('action', 'playlist', trigger)">
          <Icon :path="mdiPlaylistPlus" :size="18" /> Add to playlist
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenuPortal>
  </DropdownMenuRoot>
</template>

<style scoped>
.track-actions-button {
  inline-size: 40px;
  block-size: 44px;
  color: var(--muted);
}
</style>
