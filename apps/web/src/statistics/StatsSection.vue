<script setup lang="ts">
import { useId } from "vue";

import "./styles.css";
import type { RouteLocationRaw } from "vue-router";

defineProps<{ title: string; link?: RouteLocationRaw; linkLabel?: string }>();
const id = useId();
</script>

<template>
  <section class="stats-section" :aria-labelledby="id">
    <header class="stats-section-head">
      <h2 :id="id">{{ title }}</h2>
      <RouterLink v-if="link" :to="link" class="stats-section-link">
        {{ linkLabel }}
      </RouterLink>
      <slot name="controls" />
    </header>
    <slot />
  </section>
</template>
