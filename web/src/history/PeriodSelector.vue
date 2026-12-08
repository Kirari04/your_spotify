<script setup lang="ts">
import { TZDate } from "@date-fns/tz";
import {
  mdiCalendarMonthOutline,
  mdiChevronLeft,
  mdiChevronRight,
} from "@mdi/js";
import type { Day } from "date-fns";
import {
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogOverlay,
  DialogPortal,
  DialogRoot,
  DialogTitle,
  DialogTrigger,
} from "reka-ui";
import { computed, ref } from "vue";

import Icon from "../components/Icon.vue";
import {
  dayOf,
  periodBounds,
  presets,
  rangeLabel,
  stepPeriod,
  type Period,
  type Unit,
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
const from = ref("");
const to = ref("");
const today = computed(() =>
  dayOf(new TZDate(props.now.getTime(), props.zone)),
);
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
const custom = computed<Period>(() => ({
  kind: "custom",
  from: from.value,
  to: to.value,
}));
const canApply = computed(() =>
  Boolean(periodBounds(custom.value, props.now, props.zone)),
);

function pick(unit: Unit) {
  const period = props.modelValue;
  const end = bounds.value?.end;
  const anchor =
    end &&
    end <= props.now &&
    (period.kind !== "preset" || period.unit !== unit)
      ? dayOf(new TZDate(end.getTime() - 1, props.zone))
      : undefined;
  emit("update:modelValue", { kind: "preset", unit, anchor });
}

// The phone layout picks the unit from one menu instead of five buttons.
const unitChoice = computed(() =>
  props.modelValue.kind === "preset"
    ? props.modelValue.unit
    : props.modelValue.kind,
);

function choose(value: string) {
  if (value === "all") emit("update:modelValue", { kind: "all" });
  const preset = presets.find((item) => item.id === value);
  if (preset) pick(preset.id);
}

function step(change: number) {
  if (props.modelValue.kind === "preset") {
    emit(
      "update:modelValue",
      stepPeriod(
        props.modelValue,
        change,
        props.now,
        props.zone,
        props.weekStartsOn,
      ),
    );
  }
}

function openChanged(value: boolean) {
  if (value) {
    from.value = bounds.value ? dayOf(bounds.value.start) : today.value;
    to.value =
      bounds.value && bounds.value.end <= props.now
        ? dayOf(new TZDate(bounds.value.end.getTime() - 1, props.zone))
        : today.value;
  }
  open.value = value;
}

function apply() {
  if (!canApply.value) return;
  emit("update:modelValue", custom.value);
  open.value = false;
}
</script>

<template>
  <div class="period-control">
    <div class="segments" role="group" aria-label="Period">
      <button
        v-for="preset in presets"
        :key="preset.id"
        type="button"
        :aria-pressed="
          modelValue.kind === 'preset' && modelValue.unit === preset.id
        "
        @click="pick(preset.id)">
        {{ preset.label }}
      </button>
      <button
        type="button"
        :aria-pressed="modelValue.kind === 'all'"
        @click="emit('update:modelValue', { kind: 'all' })">
        All time
      </button>
    </div>

    <DialogRoot :open="open" @update:open="openChanged">
      <div class="date-bar">
        <label class="unit">
          <span class="sr-only">Period</span>
          <select
            :value="unitChoice"
            @change="choose(($event.target as HTMLSelectElement).value)">
            <option
              v-for="preset in presets"
              :key="preset.id"
              :value="preset.id">
              {{ preset.label }}
            </option>
            <option value="all">All time</option>
            <option v-if="modelValue.kind === 'custom'" value="custom" disabled>
              Custom
            </option>
          </select>
        </label>
        <button
          v-if="modelValue.kind === 'preset'"
          type="button"
          class="arrow"
          :aria-label="`Previous ${modelValue.unit}`"
          @click="step(-1)">
          <Icon :path="mdiChevronLeft" />
        </button>
        <DialogTrigger
          class="range"
          title="Choose dates"
          :aria-label="`Choose dates: ${label}`">
          <Icon :path="mdiCalendarMonthOutline" :size="15" />{{ label }}
        </DialogTrigger>
        <button
          v-if="modelValue.kind === 'preset'"
          type="button"
          class="arrow"
          :disabled="!bounds || bounds.end > now"
          :aria-label="`Next ${modelValue.unit}`"
          @click="step(1)">
          <Icon :path="mdiChevronRight" />
        </button>
      </div>
      <DialogPortal>
        <DialogOverlay class="dialog-overlay" />
        <DialogContent class="date-dialog">
          <DialogTitle>Choose dates</DialogTitle>
          <DialogDescription class="sr-only"
            >Filter listens by a custom date range.</DialogDescription
          >
          <form @submit.prevent="apply">
            <label
              >From
              <input v-model="from" type="date" :max="to || today" required
            /></label>
            <label
              >To
              <input v-model="to" type="date" :min="from" :max="today" required
            /></label>
            <div class="dialog-actions">
              <DialogClose class="button">Cancel</DialogClose>
              <button
                type="submit"
                class="button primary"
                :disabled="!canApply">
                Apply
              </button>
            </div>
          </form>
        </DialogContent>
      </DialogPortal>
    </DialogRoot>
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
.unit {
  display: none;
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
  flex: 1;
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
.dialog-overlay {
  position: fixed;
  inset: 0;
  z-index: 20;
  background: #0008;
}
.date-dialog {
  position: fixed;
  z-index: 21;
  top: 50%;
  left: 50%;
  transform: translate(-50%, -50%);
  width: min(390px, calc(100vw - 32px));
  padding: 20px;
  background: var(--surface);
  color: var(--text);
  border: 1px solid var(--line);
  border-radius: var(--radius);
}
.date-dialog h2 {
  font-size: 17px;
}
.date-dialog form {
  display: grid;
  gap: 12px;
  margin-top: 16px;
}
.date-dialog label {
  display: grid;
  gap: 4px;
}
.date-dialog input {
  color: var(--text);
  background: var(--bg);
  padding: 6px;
  border: 1px solid var(--line);
  border-radius: var(--radius-s);
}
.dialog-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
@media (max-width: 900px) {
  .period-control {
    flex-wrap: nowrap;
    width: 100%;
  }
  .segments {
    display: none;
  }
  .date-bar {
    flex: 1;
    min-width: 0;
    min-height: 34px;
  }
  .unit {
    position: relative;
    display: flex;
    flex: none;
    border-right: 1px solid color-mix(in srgb, currentColor 22%, transparent);
  }
  .unit select {
    appearance: none;
    height: 100%;
    padding: 0 26px 0 12px;
    border: 0;
    border-radius: 5px 0 0 5px;
    color: inherit;
    background: transparent;
    font: inherit;
    cursor: pointer;
  }
  .unit::after {
    content: "";
    position: absolute;
    top: 50%;
    right: 11px;
    width: 6px;
    height: 6px;
    border: solid currentColor;
    border-width: 0 1.5px 1.5px 0;
    translate: 0 -70%;
    rotate: 45deg;
    pointer-events: none;
    opacity: 0.75;
  }
  .unit select:focus-visible {
    outline-offset: -2px;
  }
  .unit option {
    color: var(--text);
    background: var(--surface);
  }
  .date-bar > .unit + button {
    border-left: 0;
  }
  .date-bar button:first-of-type {
    border-start-start-radius: 0;
    border-end-start-radius: 0;
  }
  .range {
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .arrow {
    width: 40px;
  }
}
@media (max-width: 340px) {
  .segments button {
    padding-inline: 8px;
  }
}
</style>
