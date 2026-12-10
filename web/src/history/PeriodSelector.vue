<script setup lang="ts">
import {
  mdiCalendarMonthOutline,
  mdiChevronLeft,
  mdiChevronRight,
} from "@mdi/js";
import type { Day } from "date-fns";
import {
  PopoverContent,
  PopoverPortal,
  PopoverRoot,
  PopoverTrigger,
} from "reka-ui";
import { computed, ref } from "vue";

import Icon from "../components/Icon.vue";
import DateRangePicker from "./DateRangePicker.vue";
import {
  isLive,
  periodBounds,
  rangeLabel,
  stepLabel,
  stepPeriod,
  windows,
  type Period,
  type Span,
} from "./period";

const props = defineProps<{
  modelValue: Period;
  now: Date;
  zone: string;
  weekStartsOn: Day;
  locale?: string;
}>();
const emit = defineEmits<{ "update:modelValue": [period: Period] }>();
const open = ref(false);
const picker = ref<InstanceType<typeof DateRangePicker>>();
const label = computed(() =>
  rangeLabel(
    props.modelValue,
    props.now,
    props.zone,
    props.weekStartsOn,
    props.locale,
  ),
);
const bounds = computed(() =>
  periodBounds(props.modelValue, props.now, props.zone, props.weekStartsOn),
);
const steppable = computed(() =>
  props.modelValue.kind === "preset" || props.modelValue.kind === "rolling"
    ? props.modelValue
    : undefined,
);
// A live window already ends now, and a calendar period cannot step into
// the future.
const atEnd = computed(() =>
  props.modelValue.kind === "rolling"
    ? isLive(props.modelValue, props.now, props.zone)
    : !bounds.value || bounds.value.end > props.now,
);

// The buttons always choose the window that ends now, as their names say.
function pick(span: Span) {
  emit("update:modelValue", { kind: "rolling", span });
}

function step(change: -1 | 1) {
  if (!steppable.value) return;
  emit(
    "update:modelValue",
    stepPeriod(
      steppable.value,
      change,
      props.now,
      props.zone,
      props.weekStartsOn,
    ),
  );
}

function apply(period: Period) {
  open.value = false;
  emit("update:modelValue", period);
}

function focusPicker(event: Event) {
  event.preventDefault();
  picker.value?.focus();
}
</script>

<template>
  <div class="period-control" data-tour="period">
    <div class="segments" role="group" aria-label="Period">
      <button
        v-for="option in windows"
        :key="option.id"
        type="button"
        :aria-label="option.name"
        :title="option.name"
        :aria-pressed="
          modelValue.kind === 'rolling' && modelValue.span === option.id
        "
        @click="pick(option.id)">
        {{ option.label }}
      </button>
      <button
        type="button"
        :aria-pressed="modelValue.kind === 'all'"
        @click="emit('update:modelValue', { kind: 'all' })">
        All time
      </button>
    </div>

    <PopoverRoot v-model:open="open">
      <div class="date-bar">
        <button
          v-if="steppable"
          type="button"
          class="arrow"
          :aria-label="stepLabel(steppable, -1)"
          :title="stepLabel(steppable, -1)"
          @click="step(-1)">
          <Icon :path="mdiChevronLeft" />
        </button>
        <PopoverTrigger
          class="range"
          title="Choose dates"
          :aria-label="`Choose dates: ${label}`">
          <Icon :path="mdiCalendarMonthOutline" :size="15" />{{ label }}
        </PopoverTrigger>
        <button
          v-if="steppable"
          type="button"
          class="arrow"
          :disabled="atEnd"
          :aria-label="stepLabel(steppable, 1)"
          :title="stepLabel(steppable, 1)"
          @click="step(1)">
          <Icon :path="mdiChevronRight" />
        </button>
      </div>
      <PopoverPortal>
        <PopoverContent
          class="date-popover"
          align="end"
          :side-offset="6"
          :collision-padding="8"
          @open-auto-focus="focusPicker">
          <DateRangePicker
            ref="picker"
            :period="modelValue"
            :now="now"
            :zone="zone"
            :week-starts-on="weekStartsOn"
            :locale="locale"
            @apply="apply"
            @cancel="open = false" />
        </PopoverContent>
      </PopoverPortal>
    </PopoverRoot>
  </div>
</template>

<style scoped>
.period-control {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 6px 8px;
  max-width: 100%;
}
.segments,
.date-bar {
  display: flex;
  border: 1px solid color-mix(in srgb, currentColor 22%, transparent);
  border-radius: var(--radius);
  font-size: 13px;
}
.segments button,
.date-bar button {
  background: transparent;
  border: 0;
  cursor: pointer;
}
.segments button:focus-visible,
.date-bar button:focus-visible {
  outline-offset: -2px;
}
.segments > button + button,
.date-bar > button + button {
  border-left: 1px solid color-mix(in srgb, currentColor 22%, transparent);
}
.segments button {
  padding: 4px 12px;
  line-height: 1.4;
  /* Shares spare room by content, so "All time" keeps its padding. */
  flex: 1 1 auto;
  white-space: nowrap;
}
.segments button:first-child,
.date-bar button:first-of-type {
  border-radius: 5px 0 0 5px;
}
.segments button:last-child,
.date-bar button:last-child {
  border-radius: 0 5px 5px 0;
}
.date-bar button:only-of-type {
  border-radius: 5px;
}
.segments button:hover,
.date-bar button:hover:not(:disabled) {
  background: color-mix(in srgb, currentColor 9%, transparent);
}
.segments button[aria-pressed="true"] {
  color: var(--bg);
  background: var(--text);
}
.date-bar {
  min-height: 28px;
}
.arrow {
  display: grid;
  place-items: center;
  width: 32px;
  padding: 0;
  flex: none;
}
.arrow:disabled {
  opacity: 0.3;
  cursor: default;
}
.range {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  padding: 0 10px;
}
.range svg {
  opacity: 0.75;
  flex: none;
}
@media (max-width: 900px) {
  /* The buttons stay buttons on phones, with the dates on their own row. */
  .period-control {
    width: 100%;
  }
  .segments,
  .date-bar {
    flex: 1 1 100%;
    min-width: 0;
    min-height: 36px;
  }
  .range {
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .arrow {
    width: 44px;
  }
}
@media (max-width: 360px) {
  .segments button {
    padding-inline: 6px;
  }
}
</style>

<style>
/* Teleported out of this component, so the scoped styles miss it. */
.date-popover {
  z-index: 20;
  max-width: calc(100vw - 16px);
  max-height: var(--reka-popover-content-available-height, 80vh);
  overflow: auto;
  overscroll-behavior: contain;
  background: var(--surface);
  color: var(--text);
  border: 1px solid var(--line);
  border-radius: var(--radius);
  box-shadow: var(--overlay-shadow);
  transform-origin: var(--reka-popover-content-transform-origin);
}
@media (prefers-reduced-motion: no-preference) {
  .date-popover[data-state="open"] {
    animation: date-popover-in var(--motion-standard) var(--ease-out);
  }
}
@keyframes date-popover-in {
  from {
    opacity: 0;
    transform: scale(0.97);
  }
}
</style>
