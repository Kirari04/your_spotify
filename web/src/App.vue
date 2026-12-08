<script setup lang="ts">
import { useRoute } from "vue-router";

import AuthenticatedApp from "./AuthenticatedApp.vue";
import StartupState from "./components/StartupState.vue";
import TopProgress from "./components/TopProgress.vue";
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
  <TopProgress v-if="route.name" :route-loading="Boolean(loadingRoute)" />
  <span v-if="loadingRoute && route.name" class="sr-only" role="status"
    >Opening page…</span
  >
  <div v-if="failedRoute && route.name" class="notice route-error" role="alert">
    Could not open this page.
    <button class="button" type="button" @click="retryRoute">Try again</button>
  </div>
</template>

<style scoped>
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
</style>
