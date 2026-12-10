<script setup lang="ts">
import { ConfigProvider } from "reka-ui";
import { onBeforeUnmount, ref } from "vue";
import { useRoute } from "vue-router";

import AuthenticatedApp from "./AuthenticatedApp.vue";
import StartupState from "./components/StartupState.vue";
import TopProgress from "./components/TopProgress.vue";
import { failedRoute, loadingRoute, retryRoute } from "./router";

const route = useRoute();

// Dialogs and menus lock page scrolling, which hides the scrollbar. Where
// styles.css keeps its gutter, padding the body as well would shift the page.
const keepsGutter = matchMedia("(min-width: 901px)");
const padBody = ref(!keepsGutter.matches);
const gutterChanged = () => (padBody.value = !keepsGutter.matches);
keepsGutter.addEventListener("change", gutterChanged);
onBeforeUnmount(() => keepsGutter.removeEventListener("change", gutterChanged));
</script>

<template>
  <ConfigProvider :scroll-body="padBody">
    <RouterView
      v-if="route.meta.sharedStatistics"
      :key="String(route.params.token)" />
    <RouterView v-else-if="route.meta.standalone" />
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
    <div
      v-if="failedRoute && route.name"
      class="notice route-error"
      role="alert">
      Could not open this page.
      <button class="button" type="button" @click="retryRoute">
        Try again
      </button>
    </div>
  </ConfigProvider>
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
