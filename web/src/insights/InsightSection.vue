<script setup lang="ts">
import type { RouteLocationRaw } from "vue-router";

import StatsSection from "../statistics/StatsSection.vue";

defineProps<{ title: string; link?: RouteLocationRaw; linkLabel?: string }>();
</script>

<template>
  <StatsSection :title="title">
    <template v-if="link || $slots.controls" #controls>
      <div class="insight-section-controls">
        <RouterLink v-if="link" :to="link" class="stats-section-link">
          {{ linkLabel }}
        </RouterLink>
        <slot name="controls" />
      </div>
    </template>
    <slot />
  </StatsSection>
</template>

<style scoped>
.insight-section-controls {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  align-items: center;
  gap: 6px 12px;
  margin-inline-start: auto;
  max-inline-size: 100%;
}

.insight-section-controls:empty {
  display: none;
}

.insight-section-controls :deep(.insight-controls) {
  justify-content: flex-end;
}
</style>
