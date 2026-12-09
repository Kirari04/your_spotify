<script setup lang="ts">
import { nextTick, useTemplateRef, watch } from "vue";
import { useRoute } from "vue-router";

defineProps<{
  label: string;
  items: readonly { to: string; label: string }[];
}>();

// On a phone the links scroll sideways, so keep the current one in view.
const route = useRoute();
const strip = useTemplateRef<HTMLElement>("strip");
watch(
  () => route.path,
  async () => {
    await nextTick();
    const current = strip.value?.querySelector<HTMLElement>(
      "[aria-current='page']",
    );
    const box = strip.value;
    if (!current || !box || box.scrollWidth <= box.clientWidth) return;
    const left =
      current.offsetLeft - (box.clientWidth - current.offsetWidth) / 2;
    box.scrollTo({ left: Math.max(0, left) });
  },
  { immediate: true },
);
</script>

<template>
  <nav ref="strip" class="section-tabs" :aria-label="label">
    <RouterLink v-for="item in items" :key="item.to" :to="item.to">
      {{ item.label }}
    </RouterLink>
  </nav>
</template>

<style scoped>
.section-tabs {
  display: flex;
  gap: 20px;
  overflow-x: auto;
  scrollbar-width: none;
  padding-inline: 28px;
  border-bottom: 1px solid var(--line);
}
.section-tabs::-webkit-scrollbar {
  display: none;
}
.section-tabs a {
  flex: none;
  padding: 11px 1px;
  border-bottom: 2px solid transparent;
  color: var(--muted);
  font-weight: 600;
  text-decoration: none;
  white-space: nowrap;
}
.section-tabs a:hover,
.section-tabs a.router-link-active {
  color: var(--text);
}
.section-tabs a.router-link-active {
  border-color: var(--text);
}
.section-tabs a:focus-visible {
  outline-offset: -2px;
}
@media (max-width: 900px) {
  .section-tabs {
    gap: 16px;
    padding-inline: 16px;
    /* Fades the edge so a cut-off link reads as more to scroll to */
    mask-image: linear-gradient(90deg, #000 calc(100% - 28px), transparent);
  }
  .section-tabs a {
    padding-block: 12px;
  }
  .section-tabs a:last-child {
    margin-inline-end: 16px;
  }
}
</style>
