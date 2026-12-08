<script setup lang="ts">
import { useTemplateRef, watchPostEffect } from "vue";

import BrandMark from "../components/BrandMark.vue";
import SkeletonBlock from "../components/SkeletonBlock.vue";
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
      <BrandMark />Shared listening stats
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
    <div v-else class="share-loading" role="status">
      <span class="sr-only">Loading shared listening stats…</span>
      <SkeletonBlock class="share-loading-title" />
      <div class="share-loading-lead">
        <SkeletonBlock class="share-loading-cover" />
        <div>
          <SkeletonBlock class="share-loading-name" />
          <SkeletonBlock class="share-loading-meta" />
        </div>
      </div>
    </div>
  </main>
</template>

<style scoped>
.share-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px clamp(16px, 3vw, 28px);
  background: var(--rail);
  border-bottom: 1px solid var(--line);
}

.share-header a {
  display: flex;
  align-items: center;
  gap: 7px;
  font-weight: 700;
  text-underline-offset: 3px;
}

.share-header span {
  color: var(--muted);
}

.share-loading {
  padding: 18px 28px 26px;
}

.share-loading-title {
  inline-size: 72px;
  block-size: 15px;
  margin-block: 8px 35px;
}

.share-loading-lead {
  display: flex;
  align-items: flex-end;
  gap: 20px;
}

.share-loading-lead > div {
  inline-size: min(45vw, 260px);
}

.share-loading-cover {
  inline-size: 128px;
  block-size: 128px;
  flex: none;
  border-radius: 50%;
}

.share-loading-name {
  block-size: 34px;
  margin-block-end: 8px;
}

.share-loading-meta {
  inline-size: 75%;
  block-size: 14px;
}

@media (max-width: 900px) {
  .share-loading {
    padding: 14px 16px 20px;
  }
  .share-loading-title {
    margin-block-end: 26px;
  }
  .share-loading-cover {
    inline-size: 72px;
    block-size: 72px;
  }
}

.share-error {
  max-width: 520px;
  margin: clamp(32px, 10vh, 120px) auto;
  padding-inline: 16px;
}
</style>
