<script setup lang="ts">
import { useTemplateRef, watch } from "vue";
import { useRoute } from "vue-router";

const route = useRoute();
const content = useTemplateRef<HTMLElement>("content");
const motion = matchMedia("(prefers-reduced-motion: reduce)");

watch(
  () => route.path,
  (_, __, onCleanup) => {
    if (motion.matches) return;
    const animation = content.value?.animate(
      [{ opacity: 0.84 }, { opacity: 1 }],
      { duration: 180, easing: "ease-out" },
    );
    onCleanup(() => animation?.cancel());
  },
  { flush: "post" },
);
</script>

<template>
  <div ref="content"><slot /></div>
</template>
