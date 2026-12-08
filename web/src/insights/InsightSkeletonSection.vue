<script setup lang="ts">
import SkeletonBlock from "../components/SkeletonBlock.vue";

// A section frame with the real title, so headings do not move on load.
defineProps<{ title?: string; controls?: number }>();
</script>

<template>
  <div class="stats-section" aria-hidden="true">
    <div class="stats-section-head">
      <span v-if="title" class="sk-title">{{ title }}</span>
      <SkeletonBlock v-else class="sk-title-block" />
      <span v-if="controls" class="sk-controls">
        <SkeletonBlock
          v-for="index in controls"
          :key="index"
          class="sk-control" />
      </span>
    </div>
    <slot />
  </div>
</template>

<style scoped>
.sk-title {
  font-size: 15px;
  font-weight: 600;
  color: var(--muted);
}
.sk-title-block {
  display: block;
  inline-size: 9em;
  block-size: 14px;
}
.sk-controls {
  display: flex;
  gap: 8px;
  margin-inline-start: auto;
}
.sk-control {
  display: block;
  inline-size: 96px;
  block-size: 32px;
  border-radius: var(--radius-s);
}
</style>
