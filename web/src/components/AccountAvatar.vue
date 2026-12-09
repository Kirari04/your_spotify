<script setup lang="ts">
import { computed, ref } from "vue";

import { accountInitial, avatarSource } from "./accountIdentity";

const props = defineProps<{ name: string; src?: string; size?: number }>();

// The initial is always drawn underneath. The picture fades in over it once
// loaded and is dropped if it fails, so there is no broken-image icon and
// nothing moves.
const source = computed(() => avatarSource(props.src));
const loaded = ref("");
const failed = ref("");
const initial = computed(() => accountInitial(props.name));
</script>

<template>
  <span
    class="account-avatar"
    :style="size ? { '--avatar-size': `${size}px` } : undefined"
    :data-loaded="source && loaded === source ? '' : undefined"
    aria-hidden="true">
    <span class="account-avatar-initial">{{ initial }}</span>
    <img
      v-if="source && failed !== source"
      :key="source"
      :src="source"
      alt=""
      decoding="async"
      draggable="false"
      referrerpolicy="no-referrer"
      @load="loaded = source"
      @error="failed = source" />
    <slot />
  </span>
</template>

<style scoped>
.account-avatar {
  --avatar-size: 26px;
  position: relative;
  display: inline-grid;
  place-items: center;
  flex: none;
  width: var(--avatar-size);
  height: var(--avatar-size);
  overflow: hidden;
  border-radius: 50%;
  /* Translucent so it stays visible on hover and selected backgrounds */
  background: color-mix(in srgb, var(--text) 10%, transparent);
  color: var(--text);
  font-size: calc(var(--avatar-size) * 0.46);
  font-weight: 600;
  line-height: 1;
  user-select: none;
}
.account-avatar[data-loaded] .account-avatar-initial {
  visibility: hidden;
}
img {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: cover;
  opacity: 0;
}
[data-loaded] img {
  opacity: 1;
}
@media (prefers-reduced-motion: no-preference) {
  img {
    transition: opacity var(--motion-standard) var(--ease-out);
  }
}
</style>
