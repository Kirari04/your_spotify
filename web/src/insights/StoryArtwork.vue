<script setup lang="ts">
import { ref } from "vue";

import type { RankedItem } from "../gen/yourspotify/v1/statistics_pb";

defineProps<{ item?: RankedItem; round?: boolean }>();
const failed = ref("");
</script>

<template>
  <span
    class="story-artwork"
    :class="{ 'story-artwork-round': round }"
    aria-hidden="true">
    <img
      v-if="item?.imageUrl && failed !== item.imageUrl"
      :src="item.imageUrl"
      alt=""
      loading="lazy"
      @error="failed = item.imageUrl" />
    <span v-else>{{ item?.name.charAt(0).toUpperCase() }}</span>
  </span>
</template>
