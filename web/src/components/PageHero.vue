<script setup lang="ts">
import {
  computed,
  onBeforeUnmount,
  onMounted,
  ref,
  useSlots,
  useTemplateRef,
  watch,
} from "vue";
import type { RouteLocationRaw } from "vue-router";

import { sampleCover, type Rgb } from "../coverColor";
import { useHeroTint } from "../heroTint";
import SkeletonBlock from "./SkeletonBlock.vue";

const props = defineProps<{
  title: string;
  cover?: string;
  name?: string;
  href?: string;
  to?: RouteLocationRaw;
  empty?: string;
  loading?: boolean;
}>();

// undefined until the current cover has loaded or failed
const rgb = ref<Rgb | null | undefined>();
const loadedCover = ref("");
const failedCover = ref(false);
const titleInitial = computed(() => props.name?.slice(0, 1).toUpperCase());

watch(
  () => props.cover,
  (url, _, onCleanup) => {
    rgb.value = undefined;
    failedCover.value = false;
    if (!url) return;
    const image = new Image();
    image.crossOrigin = "anonymous";
    image.onload = () => {
      rgb.value = sampleCover(image);
    };
    image.onerror = () => {
      rgb.value = null;
    };
    image.src = url;
    onCleanup(() => {
      image.onload = image.onerror = null;
    });
  },
  { immediate: true },
);

// Keep the previous page's colour while this page or its cover loads.
useHeroTint(() => {
  if (props.loading) return undefined;
  if (!props.cover) return null;
  return rgb.value;
});

// The title bar with its controls stays at the top while the page scrolls.
const slots = useSlots();
const sticky = computed(() => Boolean(slots.controls));
const bar = useTemplateRef<HTMLElement>("bar");
const stuck = ref(false);
let frame = 0;
function measure() {
  frame = 0;
  const element = bar.value;
  if (!element || !sticky.value) return;
  const top = parseFloat(getComputedStyle(element).top) || 0;
  stuck.value =
    window.scrollY > 0 && element.getBoundingClientRect().top <= top + 0.5;
}
function onScroll() {
  if (!frame) frame = requestAnimationFrame(measure);
}
onMounted(() => {
  window.addEventListener("scroll", onScroll, { passive: true });
  window.addEventListener("resize", onScroll, { passive: true });
  measure();
});
onBeforeUnmount(() => {
  window.removeEventListener("scroll", onScroll);
  window.removeEventListener("resize", onScroll);
  cancelAnimationFrame(frame);
});
</script>

<template>
  <header class="page-hero">
    <div
      ref="bar"
      class="title-row"
      :class="{ 'page-bar': sticky, stuck: sticky && stuck }">
      <h1>{{ title }}</h1>
      <div v-if="$slots.controls" class="controls">
        <slot name="controls" />
      </div>
    </div>
    <div v-if="loading || name || empty" class="hero-body">
      <div v-if="loading" class="lead" aria-hidden="true">
        <SkeletonBlock class="cover" />
        <div class="skeleton-name">
          <SkeletonBlock class="skeleton-title" />
          <SkeletonBlock class="skeleton-meta" />
        </div>
      </div>
      <div v-else-if="name" class="lead">
        <div class="cover cover-frame" aria-hidden="true">
          <span>{{ titleInitial }}</span>
          <img
            v-if="cover && !failedCover"
            :key="cover"
            :class="{ loaded: loadedCover === cover }"
            :src="cover"
            alt=""
            @load="loadedCover = cover"
            @error="failedCover = true" />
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
    </div>
  </header>
</template>

<style scoped>
/* The header box is dropped so the title bar can stay stuck for the whole
   page rather than only while the hero is on screen. */
.page-hero {
  display: contents;
  color: var(--hero-text);
}
.title-row {
  display: flex;
  align-items: center;
  gap: 12px;
  min-height: 60px;
  padding: 14px 28px 14px;
  color: var(--hero-text);
  background: var(--tint-deep);
}
.title-row.page-bar {
  position: sticky;
  top: 0;
  z-index: 5;
}
.title-row.stuck {
  box-shadow:
    0 1px 0 color-mix(in srgb, var(--hero-text) 12%, transparent),
    0 8px 20px -14px rgb(0 0 0 / 45%);
}
@media (prefers-reduced-motion: no-preference) {
  .title-row.page-bar {
    transition: box-shadow var(--motion-standard) ease;
  }
}
.hero-body {
  padding: 4px 28px 26px;
  color: var(--hero-text);
  background: linear-gradient(
    180deg,
    var(--tint-deep) 0%,
    var(--tint-mid) 60%,
    var(--bg) 100%
  );
}
h1 {
  font-size: 20px;
  font-weight: 700;
}
.controls {
  margin-left: auto;
  min-width: 0;
}
.lead {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  align-items: end;
  gap: 20px;
}
.cover {
  width: 112px;
  height: 112px;
  border-radius: var(--radius-s);
  box-shadow: 0 14px 34px rgb(0 0 0 / 45%);
}
.skeleton.cover {
  box-shadow: none;
}
.cover-frame {
  position: relative;
  display: grid;
  place-items: center;
  overflow: hidden;
  background: var(--line);
  box-shadow: none;
  font-size: 44px;
  font-weight: 800;
  color: var(--muted);
}
.cover-frame img {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: cover;
  opacity: 0;
}
.cover-frame img.loaded {
  opacity: 1;
}
@media (prefers-reduced-motion: no-preference) {
  .cover-frame img {
    transition: opacity var(--motion-standard) var(--ease-out);
  }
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
.skeleton-title {
  height: 34px;
  margin-bottom: 8px;
}
.skeleton-meta {
  height: 14px;
  width: 75%;
}
@media (max-width: 900px) {
  .title-row {
    flex-wrap: wrap;
    row-gap: 8px;
    min-height: 0;
    padding: 12px 16px 10px;
  }
  h1 {
    font-size: 18px;
    line-height: 28px;
  }
  .title-row .controls {
    flex: 1 0 100%;
    margin-left: 0;
  }
  /* Only the controls stay on screen: the title row scrolls away first. */
  .title-row.page-bar {
    top: -42px;
  }
  .hero-body {
    padding: 8px 16px 20px;
  }
  .cover {
    width: 72px;
    height: 72px;
  }
  .name {
    font-size: 30px;
  }
  .lead {
    gap: 12px;
  }
  .skeleton-title {
    height: 26px;
  }
}
</style>
