<script setup lang="ts">
import { useTemplateRef, watchPostEffect } from "vue";

import { provideSharedStatistics } from "./share";

const props = defineProps<{ token: string }>();
const { invalid, info } = provideSharedStatistics(props.token);
const { data, isError, refetch } = info;
const unavailable = useTemplateRef<HTMLElement>("unavailable");

watchPostEffect(() => unavailable.value?.focus());
</script>

<template>
  <header class="share-header">
    <RouterLink
      :to="{ name: 'share-overview', params: { token }, query: $route.query }">
      Shared listening stats
    </RouterLink>
    <span>Read-only</span>
  </header>
  <main>
    <section v-if="invalid" class="share-error" role="alert">
      <h1 ref="unavailable" tabindex="-1">Share link unavailable</h1>
      <p>
        This link is invalid or has been revoked. Ask the owner for a new link.
      </p>
    </section>
    <RouterView v-else-if="data" />
    <section v-else-if="isError" class="share-error" role="alert">
      <h1>Could not load the shared link</h1>
      <button type="button" class="button" @click="refetch()">Try again</button>
    </section>
    <p v-else class="share-error" role="status">
      Loading shared listening stats…
    </p>
  </main>
</template>

<style scoped>
.share-header {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 12px;
  padding: 12px clamp(16px, 3vw, 28px);
  background: var(--rail);
  border-bottom: 1px solid var(--line);
}

.share-header a {
  font-weight: 700;
  text-underline-offset: 3px;
}

.share-header span {
  color: var(--muted);
}

.share-error {
  max-width: 520px;
  margin: clamp(32px, 10vh, 120px) auto;
  padding-inline: 16px;
}
</style>
