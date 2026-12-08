<script setup lang="ts">
import { useRoute } from "vue-router";

import AuthenticatedApp from "./AuthenticatedApp.vue";
import StartupState from "./components/StartupState.vue";
import { failedRoute, loadingRoute, retryRoute } from "./router";

const route = useRoute();
</script>

<template>
  <RouterView
    v-if="route.meta.sharedStatistics"
    :key="String(route.params.token)" />
  <AuthenticatedApp v-else-if="route.name" />
  <StartupState
    v-else
    :message="
      failedRoute ? 'Could not open this page.' : 'Opening Your Spotify…'
    "
    :failed="Boolean(failedRoute)"
    @retry="retryRoute" />
  <div v-if="loadingRoute && route.name" class="route-progress" role="status">
    <span class="sr-only">Opening page…</span>
  </div>
  <div v-if="failedRoute && route.name" class="notice route-error" role="alert">
    Could not open this page.
    <button class="button" type="button" @click="retryRoute">Try again</button>
  </div>
</template>

<style scoped>
.route-progress {
  position: fixed;
  z-index: 40;
  inset: 0 0 auto;
  block-size: 3px;
  overflow: hidden;
  pointer-events: none;
  opacity: 0;
  animation: progress-visible 120ms 160ms ease-out forwards;
}
.route-progress::after {
  content: "";
  position: absolute;
  inset: 0;
  background: var(--tint);
}
.route-error {
  position: fixed;
  z-index: 40;
  inset: 12px 12px auto auto;
  display: flex;
  align-items: center;
  gap: 12px;
  border: 1px solid var(--line);
  box-shadow: var(--overlay-shadow);
}
@media (prefers-reduced-motion: no-preference) {
  .route-progress::after {
    animation: route-progress 1s linear infinite;
  }
}
@keyframes progress-visible {
  to {
    opacity: 1;
  }
}
@keyframes route-progress {
  from {
    transform: translateX(-100%);
  }
  to {
    transform: translateX(100%);
  }
}
</style>
