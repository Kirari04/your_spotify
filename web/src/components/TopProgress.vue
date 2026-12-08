<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from "vue";

import { queryClient } from "../api";
import { isForegroundFetch, useProgressPhase } from "../progress";

const props = defineProps<{ routeLoading: boolean }>();

const cache = queryClient.getQueryCache();
const fetching = ref(false);
const check = () => {
  fetching.value = cache.getAll().some(isForegroundFetch);
};
check();
const unsubscribe = cache.subscribe(check);

const { phase, progress } = useProgressPhase();
const busy = computed(() => props.routeLoading || fetching.value);
watch(busy, (value) => progress.update(value), { immediate: true });

onBeforeUnmount(() => {
  unsubscribe();
  progress.dispose();
});
</script>

<template>
  <div
    v-if="phase === 'active' || phase === 'finishing'"
    class="top-progress"
    :class="phase"
    aria-hidden="true" />
</template>

<style scoped>
.top-progress {
  position: fixed;
  z-index: 40;
  inset: 0 0 auto;
  block-size: 2px;
  overflow: hidden;
  pointer-events: none;
  animation: progress-in var(--motion-standard) ease-out both;
}
.top-progress::after {
  content: "";
  position: absolute;
  inset: 0;
  background: var(--tint);
  opacity: 0.6;
}
.top-progress.finishing {
  animation: progress-out 220ms ease-in both;
}
.top-progress.finishing::after {
  opacity: 1;
}
@media (prefers-reduced-motion: no-preference) {
  .top-progress.active::after {
    inset: 0 auto 0 0;
    inline-size: 40%;
    opacity: 1;
    animation: progress-sweep 1.1s var(--ease-out) infinite;
  }
  .top-progress.finishing::after {
    transform-origin: left;
    animation: progress-fill 220ms var(--ease-out) both;
  }
}
@keyframes progress-in {
  from {
    opacity: 0;
  }
}
@keyframes progress-out {
  to {
    opacity: 0;
  }
}
@keyframes progress-sweep {
  from {
    transform: translateX(-100%);
  }
  to {
    transform: translateX(250%);
  }
}
@keyframes progress-fill {
  from {
    scale: 0.4 1;
  }
}
</style>
