<script setup lang="ts">
import { computed, onUnmounted, ref, watch, watchEffect } from "vue";
import type { RouteLocationRaw } from "vue-router";

import { dominantColor, tintFor, type Rgb } from "../coverColor";
import { colorMode } from "../theme";

const props = defineProps<{
  title: string;
  cover?: string;
  name?: string;
  href?: string;
  to?: RouteLocationRaw;
  empty?: string;
  loading?: boolean;
}>();

const rgb = ref<Rgb | null>(null);
const failedCover = ref(false);
const titleInitial = computed(() => props.name?.slice(0, 1).toUpperCase());

watch(
  () => props.cover,
  (url, _, onCleanup) => {
    rgb.value = null;
    failedCover.value = false;
    if (!url) return;
    const image = new Image();
    image.crossOrigin = "anonymous";
    image.onload = () => {
      const canvas = document.createElement("canvas");
      canvas.width = canvas.height = 24;
      const context = canvas.getContext("2d", { willReadFrequently: true });
      if (!context) return;
      try {
        context.drawImage(image, 0, 0, 24, 24);
        rgb.value = dominantColor(context.getImageData(0, 0, 24, 24).data);
      } catch {
        // Artwork that cannot be sampled still renders with the neutral tint.
      }
    };
    image.src = url;
    onCleanup(() => {
      image.onload = null;
    });
  },
  { immediate: true },
);

const tintVars = ["--tint", "--tint-deep", "--tint-mid", "--tint-bar"];
const style = document.documentElement.style;
watchEffect(() => {
  const { tint, deep, mid, bar } = tintFor(rgb.value, colorMode.value);
  [tint, deep, mid, bar].forEach((value, index) =>
    style.setProperty(tintVars[index], value),
  );
});
onUnmounted(() => tintVars.forEach((name) => style.removeProperty(name)));
</script>

<template>
  <header class="page-hero">
    <div class="title-row">
      <h1>{{ title }}</h1>
      <div v-if="$slots.controls" class="controls">
        <slot name="controls" />
      </div>
    </div>
    <div v-if="loading" class="lead" aria-hidden="true">
      <div class="cover skeleton"></div>
      <div class="skeleton-name">
        <div class="skeleton"></div>
        <div class="skeleton"></div>
      </div>
    </div>
    <div v-else-if="name" class="lead">
      <img
        v-if="cover && !failedCover"
        :key="cover"
        class="cover"
        :src="cover"
        alt=""
        @error="failedCover = true" />
      <div v-else class="cover no-cover" aria-hidden="true">
        {{ titleInitial }}
      </div>
      <div class="texts">
        <div class="name" :title="name">
          <RouterLink v-if="to" :to="to">{{ name }}</RouterLink>
          <a
            v-else-if="href"
            :href="href"
            target="_blank"
            rel="noopener noreferrer"
            >{{ name }}</a
          >
          <template v-else>{{ name }}</template>
        </div>
        <div v-if="$slots.meta" class="meta"><slot name="meta" /></div>
      </div>
    </div>
    <p v-else-if="empty" class="empty">{{ empty }}</p>
  </header>
</template>

<style scoped>
.page-hero {
  padding: 18px 28px 26px;
  color: var(--hero-text);
  background: linear-gradient(
    180deg,
    var(--tint-deep) 0%,
    var(--tint-mid) 68%,
    var(--bg) 100%
  );
}
.title-row {
  display: flex;
  align-items: center;
  gap: 12px;
  min-height: 32px;
  margin-bottom: 26px;
}
h1 {
  font-size: 15px;
  font-weight: 600;
}
.controls {
  margin-left: auto;
}
.lead {
  display: flex;
  align-items: flex-end;
  gap: 20px;
}
.cover {
  width: 112px;
  height: 112px;
  flex: none;
  object-fit: cover;
  border-radius: var(--radius-s);
  box-shadow: 0 14px 34px rgb(0 0 0 / 45%);
}
.skeleton.cover {
  box-shadow: none;
}
.no-cover {
  display: grid;
  place-items: center;
  background: var(--line);
  box-shadow: none;
  font-size: 44px;
  font-weight: 800;
  color: var(--muted);
}
.texts {
  min-width: 0;
}
.name {
  font-size: 44px;
  font-weight: 800;
  letter-spacing: -0.025em;
  line-height: 1.05;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  overflow-wrap: anywhere;
  text-wrap: balance;
}
.name a {
  text-decoration: none;
}
.name a:hover {
  text-decoration: underline;
  text-underline-offset: 3px;
}
.name a:focus-visible {
  outline-offset: -2px;
}
.meta {
  margin-top: 8px;
  font-size: 14px;
  color: color-mix(in srgb, currentColor 88%, transparent);
}
.empty {
  margin: 0;
  font-size: 20px;
  font-weight: 600;
}
.skeleton-name {
  width: min(45vw, 260px);
}
.skeleton-name div:first-child {
  height: 34px;
  margin-bottom: 8px;
}
.skeleton-name div:last-child {
  height: 14px;
  width: 75%;
}
@media (max-width: 900px) {
  .page-hero {
    padding: 14px 16px 20px;
  }
  .title-row {
    flex-wrap: wrap;
    margin-bottom: 18px;
  }
  .cover {
    width: 72px;
    height: 72px;
  }
  .name {
    font-size: 30px;
  }
  .lead {
    flex-wrap: wrap;
  }
}
</style>
