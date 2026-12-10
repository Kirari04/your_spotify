<script setup lang="ts">
import { mdiClose } from "@mdi/js";
import {
  computed,
  nextTick,
  onBeforeUnmount,
  onMounted,
  ref,
  watch,
} from "vue";
import { useRoute } from "vue-router";

import Icon from "../components/Icon.vue";
import { endTour, tourStep } from "./onboarding";

import "./onboarding.css";

const steps = [
  {
    target: "period",
    title: "Choose a period",
    text: "All time includes everything you imported. Pick 30d or 12m, or open the date picker, to zoom in on part of your listening.",
  },
  {
    target: "charts",
    title: "See your charts",
    text: "Charts rank your top songs, artists and albums for any period you choose.",
  },
] as const;

const route = useRoute();
const step = computed(() => steps[tourStep.value ?? 0]);
// Charts open in the period the tour is showing.
const charts = computed(() => ({
  path: "/top/songs",
  query: Object.fromEntries(
    ["period", "at", "from", "to"].flatMap((name) =>
      route.query[name] === undefined ? [] : [[name, route.query[name]]],
    ),
  ),
}));
const last = computed(() => (tourStep.value ?? 0) === steps.length - 1);
const panel = ref<HTMLElement>();
const heading = ref<HTMLElement>();
const style = ref<Record<string, string>>({});
const phone = matchMedia("(max-width: 900px)");
let target: HTMLElement | undefined;
let frame = 0;
let searchUntil = 0;

function visibleTarget(name: string) {
  return Array.from(
    document.querySelectorAll<HTMLElement>(`[data-tour="${name}"]`),
  ).find((element) => element.getClientRects().length > 0);
}

function place() {
  if (!panel.value) return;
  if (phone.matches || !target) {
    style.value = {};
    return;
  }
  const rect = target.getBoundingClientRect();
  const width = panel.value.offsetWidth;
  const height = panel.value.offsetHeight;
  const gap = 12;
  const left = Math.min(
    Math.max(16, rect.left),
    window.innerWidth - width - 16,
  );
  const below = rect.bottom + gap;
  const top =
    below + height <= window.innerHeight - 16 || rect.top - gap - height < 16
      ? below
      : rect.top - gap - height;
  style.value = { top: `${Math.max(16, top)}px`, left: `${left}px` };
}

function highlight() {
  target?.classList.remove("tour-target");
  target = visibleTarget(step.value.target);
  if (!target && performance.now() < searchUntil) {
    // The page may still be loading its controls.
    frame = requestAnimationFrame(highlight);
    return;
  }
  target?.classList.add("tour-target");
  if (target && !phone.matches)
    target.scrollIntoView({ block: "nearest", inline: "nearest" });
  place();
}

async function show() {
  cancelAnimationFrame(frame);
  searchUntil = performance.now() + 5000;
  await nextTick();
  highlight();
  heading.value?.focus({ preventScroll: true });
}

function next() {
  if (last.value) endTour();
  else tourStep.value = (tourStep.value ?? 0) + 1;
}

watch(tourStep, (value) => {
  if (value !== undefined) void show();
});
onMounted(() => {
  void show();
  window.addEventListener("resize", place);
  window.addEventListener("scroll", place, { passive: true, capture: true });
});
onBeforeUnmount(() => {
  cancelAnimationFrame(frame);
  target?.classList.remove("tour-target");
  window.removeEventListener("resize", place);
  window.removeEventListener("scroll", place, { capture: true });
});
</script>

<template>
  <Teleport to="body">
    <section
      ref="panel"
      class="tour-callout"
      role="dialog"
      aria-modal="false"
      aria-labelledby="tour-title"
      aria-describedby="tour-text"
      :style="style"
      @keydown.esc.stop="endTour">
      <p class="onboarding-step">
        Quick tour · {{ (tourStep ?? 0) + 1 }} of {{ steps.length }}
      </p>
      <h2 id="tour-title" ref="heading" tabindex="-1">{{ step.title }}</h2>
      <p id="tour-text">{{ step.text }}</p>
      <div class="onboarding-actions">
        <RouterLink v-if="last" :to="charts" class="button" @click="endTour">
          Open Charts
        </RouterLink>
        <button type="button" class="button primary" @click="next">
          {{ last ? "Done" : "Next" }}
        </button>
      </div>
      <button
        type="button"
        class="icon-button onboarding-close"
        aria-label="End tour"
        @click="endTour">
        <Icon :path="mdiClose" />
      </button>
    </section>
  </Teleport>
</template>
