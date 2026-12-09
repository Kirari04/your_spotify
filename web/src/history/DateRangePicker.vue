<script setup lang="ts">
import {
  toCalendarDate,
  type CalendarDate,
  type DateValue,
} from "@internationalized/date";
import { mdiChevronLeft, mdiChevronRight } from "@mdi/js";
import type { Day } from "date-fns";
import {
  DateRangeFieldInput,
  DateRangeFieldRoot,
  RangeCalendarCell,
  RangeCalendarCellTrigger,
  RangeCalendarGrid,
  RangeCalendarGridBody,
  RangeCalendarGridHead,
  RangeCalendarGridRow,
  RangeCalendarHeadCell,
  RangeCalendarNext,
  RangeCalendarPrev,
  RangeCalendarRoot,
  type DateRange,
} from "reka-ui";
import { computed, nextTick, onBeforeUnmount, ref, shallowRef } from "vue";

import Icon from "../components/Icon.vue";
import {
  customPeriod,
  dayCount,
  firstDay,
  firstVisibleMonth,
  initialRange,
  isCompleteRange,
  pickerLocale,
  rangePresets,
  samePeriod,
  todayIn,
  type DayRange,
} from "./dateRange";
import { rangeLabel, type Period } from "./period";

const props = defineProps<{
  period: Period;
  now: Date;
  zone: string;
  weekStartsOn: Day;
  locale?: string;
}>();
const emit = defineEmits<{ apply: [period: Period]; cancel: [] }>();

// Two months side by side once both fit next to the shortcuts.
const wide = matchMedia("(min-width: 760px)");
const months = ref(wide.matches ? 2 : 1);
const resize = () => {
  months.value = wide.matches ? 2 : 1;
  view.value = firstVisibleMonth(draftDays(), today, months.value);
  placeholder.value = view.value;
};
wide.addEventListener("change", resize);
onBeforeUnmount(() => wide.removeEventListener("change", resize));

// The picker only lives while it is open, so it starts from the period
// on screen each time.
const today = todayIn(props.now, props.zone);
const locale = pickerLocale(props.locale);
const initial = initialRange(
  props.period,
  props.now,
  props.zone,
  props.weekStartsOn,
);
const draft = shallowRef<DateRange>({
  start: initial?.start,
  end: initial?.end,
});
const typed = shallowRef<DateRange>(draft.value);
// The calendar opens on `view` and moves on its own after that; a new
// key re-opens it when typed dates land outside the months on screen.
const view = shallowRef(firstVisibleMonth(initial, today, months.value));
const placeholder = shallowRef<DateValue>(view.value);
const calendarKey = computed(() => `${months.value}:${view.value}`);
const calendar = ref<{ $el: HTMLElement }>();

const presets = rangePresets(today);

function draftDays(): Partial<DayRange> {
  const { start, end } = draft.value;
  return {
    start: start && toCalendarDate(start),
    end: end && toCalendarDate(end),
  };
}

const typedInvalid = computed(() => {
  const { start, end } = typed.value;
  return Boolean(
    start &&
    end &&
    !isCompleteRange(
      { start: toCalendarDate(start), end: toCalendarDate(end) },
      today,
    ),
  );
});

// What Apply would use: nothing while the typed dates do not make a range.
const complete = computed(() => {
  const days = draftDays();
  return !typedInvalid.value && isCompleteRange(days, today) ? days : undefined;
});

const summary = computed(() => {
  if (typedInvalid.value) return "Pick an end date on or after the start";
  const days = complete.value;
  if (!days)
    return draft.value.start ? "Pick an end date" : "Pick a start date";
  const count = dayCount(days);
  const label = rangeLabel(
    customPeriod(days),
    props.now,
    props.zone,
    props.weekStartsOn,
    props.locale,
  );
  return `${label} · ${count.toLocaleString(props.locale)} ${count === 1 ? "day" : "days"}`;
});

const monthTitle = new Intl.DateTimeFormat(locale, {
  month: "long",
  year: "numeric",
  timeZone: "UTC",
});

function isToday(date: DateValue) {
  return date.compare(today) === 0;
}

function presetActive(period: Period) {
  return samePeriod(
    period,
    props.period,
    props.now,
    props.zone,
    props.weekStartsOn,
  );
}

function picked(value: DateRange) {
  draft.value = value;
  typed.value = value;
}

function sameDay(a?: DateValue, b?: DateValue) {
  return a && b ? a.compare(b) === 0 : a === b;
}

function typedChanged(value: DateRange) {
  // The field echoes values it was given; only react to real typing.
  if (
    sameDay(value.start, typed.value.start) &&
    sameDay(value.end, typed.value.end)
  )
    return;
  typed.value = value;
  const start = value.start && toCalendarDate(value.start);
  const end = value.end && toCalendarDate(value.end);
  if (!start) return;
  const days = { start, end };
  if (end && !isCompleteRange(days, today)) return;
  draft.value = { start, end };
  view.value = firstVisibleMonth(days, today, months.value);
  placeholder.value = view.value;
}

function apply() {
  if (complete.value) emit("apply", customPeriod(complete.value));
}

// Opening moves focus to the selected start, or to its end when the start
// is off screen, so the arrow keys work straight away.
function focus() {
  const { start, end } = draftDays();
  const shown = (day?: CalendarDate) =>
    day &&
    day.compare(view.value) >= 0 &&
    day.compare(view.value.add({ months: months.value })) < 0;
  const target = shown(start) ? start : shown(end) ? end : today;
  if (target) placeholder.value = target;
  void nextTick(() => {
    calendar.value?.$el
      .querySelector<HTMLElement>(
        "[data-reka-calendar-cell-trigger][tabindex='0']",
      )
      ?.focus();
  });
}

defineExpose({ focus });
</script>

<template>
  <div class="picker" :data-months="months">
    <div class="presets" role="group" aria-label="Shortcuts">
      <button
        v-for="preset in presets"
        :key="preset.id"
        type="button"
        class="preset"
        :aria-pressed="presetActive(preset.period)"
        @click="emit('apply', preset.period)">
        {{ preset.label }}
      </button>
    </div>

    <div class="main">
      <DateRangeFieldRoot
        v-slot="{ segments }"
        :model-value="typed"
        :locale="locale"
        :min-value="firstDay"
        :max-value="today"
        granularity="day"
        class="field"
        :data-invalid="typedInvalid ? '' : undefined"
        @update:model-value="typedChanged">
        <template v-for="type in ['start', 'end'] as const" :key="type">
          <span v-if="type === 'end'" class="field-dash" aria-hidden="true"
            >–</span
          >
          <div
            class="field-box"
            role="group"
            :aria-label="type === 'start' ? 'From' : 'To'"
            @keydown.enter.prevent="apply">
            <span class="field-label" aria-hidden="true">{{
              type === "start" ? "From" : "To"
            }}</span>
            <span class="field-segments">
              <DateRangeFieldInput
                v-for="item in segments[type]"
                :key="item.part"
                :part="item.part"
                :type="type"
                :class="item.part === 'literal' ? 'literal' : 'segment'">
                {{ item.value }}
              </DateRangeFieldInput>
            </span>
          </div>
        </template>
      </DateRangeFieldRoot>

      <RangeCalendarRoot
        :key="calendarKey"
        ref="calendar"
        v-slot="{ grid, weekDays }"
        :model-value="draft"
        :placeholder="placeholder"
        :locale="locale"
        :week-starts-on="weekStartsOn"
        :min-value="firstDay"
        :max-value="today"
        :number-of-months="months"
        weekday-format="short"
        calendar-label="Listening dates"
        :fixed-weeks="months > 1"
        class="calendar"
        @update:model-value="picked"
        @update:placeholder="placeholder = $event">
        <div
          v-for="(month, index) in grid"
          :key="month.value.toString()"
          class="month">
          <div class="month-head">
            <RangeCalendarPrev
              v-if="index === 0"
              class="nav"
              aria-label="Previous month">
              <Icon :path="mdiChevronLeft" :size="20" />
            </RangeCalendarPrev>
            <span class="month-title" aria-hidden="true">{{
              monthTitle.format(month.value.toDate("UTC"))
            }}</span>
            <RangeCalendarNext
              v-if="index === grid.length - 1"
              class="nav next"
              aria-label="Next month">
              <Icon :path="mdiChevronRight" :size="20" />
            </RangeCalendarNext>
          </div>
          <RangeCalendarGrid class="grid">
            <RangeCalendarGridHead>
              <RangeCalendarGridRow>
                <RangeCalendarHeadCell
                  v-for="(day, column) in weekDays"
                  :key="column"
                  class="weekday">
                  {{ day }}
                </RangeCalendarHeadCell>
              </RangeCalendarGridRow>
            </RangeCalendarGridHead>
            <RangeCalendarGridBody>
              <RangeCalendarGridRow
                v-for="(week, row) in month.rows"
                :key="row"
                class="week">
                <RangeCalendarCell
                  v-for="date in week"
                  :key="date.toString()"
                  :date="date"
                  class="cell">
                  <RangeCalendarCellTrigger
                    :day="date"
                    :month="month.value"
                    class="day"
                    :data-current="isToday(date) ? '' : undefined"
                    :aria-current="isToday(date) ? 'date' : undefined" />
                </RangeCalendarCell>
              </RangeCalendarGridRow>
            </RangeCalendarGridBody>
          </RangeCalendarGrid>
        </div>
      </RangeCalendarRoot>
    </div>

    <div class="footer">
      <p class="summary" aria-live="polite">{{ summary }}</p>
      <div class="actions">
        <button type="button" class="button" @click="emit('cancel')">
          Cancel
        </button>
        <button
          type="button"
          class="button primary"
          :disabled="!complete"
          @click="apply">
          Apply
        </button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.picker {
  --cell: 36px;
  --band: color-mix(in srgb, var(--tint) 24%, transparent);
  --band-hover: color-mix(in srgb, var(--tint) 14%, transparent);
  display: grid;
  grid-template-columns: auto 1fr;
  grid-template-areas:
    "presets main"
    "footer footer";
  font-size: 13px;
}

.presets {
  grid-area: presets;
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 140px;
  padding: 12px 8px;
  border-right: 1px solid var(--line);
}
.preset {
  padding: 7px 10px;
  border: 0;
  border-radius: var(--radius-s);
  background: transparent;
  text-align: start;
  white-space: nowrap;
  cursor: pointer;
}
.preset:focus-visible {
  outline-offset: -2px;
}
.preset[aria-pressed="true"] {
  background: color-mix(in srgb, var(--text) 9%, transparent);
  box-shadow: inset 2px 0 var(--tint);
}
@media (hover: hover) {
  .preset:hover {
    background: color-mix(in srgb, var(--text) 7%, transparent);
  }
}
.preset:active {
  background: color-mix(in srgb, var(--text) 11%, transparent);
}

.main {
  grid-area: main;
  display: grid;
  gap: 12px;
  padding: 14px 16px 6px;
  justify-items: center;
}

/* Typed dates */
.field {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
}
.field-box {
  flex: 1;
  min-width: 0;
  display: grid;
  gap: 1px;
  padding: 5px 10px 6px;
  border: 1px solid var(--line);
  border-radius: var(--radius);
  background: var(--bg);
}
.field-box:focus-within {
  border-color: color-mix(in srgb, var(--text) 45%, var(--tint));
}
.field[data-invalid] .field-box {
  border-color: var(--down);
}
.field-label {
  color: var(--muted);
  font-size: 11px;
}
.field-segments {
  display: flex;
  align-items: center;
  font-family: var(--font-num);
  font-variant-numeric: tabular-nums;
  font-size: 13px;
  white-space: nowrap;
}
.field-dash {
  color: var(--muted);
}
.segment {
  padding: 1px 2px;
  border-radius: var(--radius-s);
  outline: none;
  caret-color: transparent;
}
.segment[data-placeholder] {
  color: var(--muted);
}
.segment:focus {
  background: color-mix(in srgb, var(--tint) 40%, transparent);
  color: var(--text);
}
.literal {
  color: var(--muted);
  padding: 0 1px;
}

/* Calendar */
.calendar {
  display: flex;
  gap: 24px;
}
.month-head {
  display: grid;
  grid-template-columns: var(--cell) 1fr var(--cell);
  align-items: center;
  height: 32px;
  margin-bottom: 4px;
}
.month-title {
  grid-column: 2;
  text-align: center;
  font-weight: 600;
  font-size: 14px;
}
.nav {
  grid-column: 1;
  display: grid;
  place-items: center;
  width: 32px;
  height: 32px;
  padding: 0;
  border: 0;
  border-radius: 50%;
  background: transparent;
  cursor: pointer;
}
.nav.next {
  grid-column: 3;
  justify-self: end;
}
.nav[data-disabled] {
  opacity: 0.3;
  cursor: default;
}
@media (hover: hover) {
  .nav:hover:not([data-disabled]) {
    background: color-mix(in srgb, var(--text) 9%, transparent);
  }
}
.grid {
  border-collapse: collapse;
}
.weekday {
  width: var(--cell);
  height: 24px;
  padding: 0;
  color: var(--muted);
  font-size: 11px;
  font-weight: 500;
}
.cell {
  position: relative;
  width: var(--cell);
  height: var(--cell);
  padding: 0;
}
/* The range is one tinted band with round caps at its ends. */
.cell:has([data-selected]:not([data-outside-view])),
.cell:has([data-highlighted]:not([data-outside-view])) {
  background: var(--band);
}
.cell:has([data-highlighted]:not([data-selected], [data-outside-view])) {
  background: var(--band-hover);
}
.cell:has([data-selection-start]:not([data-outside-view])),
.cell:has([data-highlighted-start]:not([data-outside-view])) {
  background: linear-gradient(to right, transparent 50%, var(--band) 50%);
}
.cell:has([data-selection-end]:not([data-outside-view])),
.cell:has([data-highlighted-end]:not([data-outside-view])) {
  background: linear-gradient(to left, transparent 50%, var(--band) 50%);
}
.cell:has([data-selection-start][data-selection-end]),
.cell:has([data-highlighted-start][data-highlighted-end]) {
  background: none;
}
/* Round the band where a month starts or ends mid-week as well. */
.cell:has([data-outside-view]) + .cell,
.week .cell:first-child {
  border-start-start-radius: 50%;
  border-end-start-radius: 50%;
}
.cell:has(+ .cell [data-outside-view]),
.week .cell:last-child {
  border-start-end-radius: 50%;
  border-end-end-radius: 50%;
}

.day {
  position: relative;
  display: grid;
  place-items: center;
  width: var(--cell);
  height: var(--cell);
  border-radius: 50%;
  font-family: var(--font-num);
  font-variant-numeric: tabular-nums;
  font-size: 13px;
  cursor: pointer;
  user-select: none;
  -webkit-tap-highlight-color: transparent;
}
.day:focus-visible {
  outline-offset: -1px;
}
.day[data-outside-view] {
  visibility: hidden;
}
@media (hover: hover) {
  .day:hover:not(
      [data-disabled],
      [data-selection-start],
      [data-selection-end],
      [data-highlighted-start],
      [data-highlighted-end]
    ) {
    background: color-mix(in srgb, var(--text) 9%, transparent);
  }
}
.day[data-current]::after {
  content: "";
  position: absolute;
  bottom: 5px;
  left: 50%;
  width: 4px;
  height: 4px;
  margin-left: -2px;
  border-radius: 50%;
  background: currentColor;
}
.day[data-current] {
  font-weight: 700;
}
.day[data-disabled] {
  color: var(--muted);
  opacity: 0.45;
  cursor: default;
}
.day[data-selection-start],
.day[data-selection-end],
.day[data-highlighted-start],
.day[data-highlighted-end] {
  background: var(--text);
  color: var(--bg);
  font-weight: 600;
}

.footer {
  grid-area: footer;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px 12px;
  padding: 10px 16px 12px;
  border-top: 1px solid var(--line);
}
.summary {
  margin: 0;
  min-width: 0;
  color: var(--muted);
  font-size: 12px;
}
.actions {
  display: flex;
  gap: 8px;
  flex: none;
  margin-inline-start: auto;
}

/* One month with the shortcuts above it. */
.picker[data-months="1"] {
  grid-template-columns: 1fr;
  grid-template-areas:
    "presets"
    "main"
    "footer";
}
.picker[data-months="1"] .presets {
  flex-direction: row;
  flex-wrap: wrap;
  gap: 6px;
  min-width: 0;
  padding: 12px 12px 0;
  border-right: 0;
}
.picker[data-months="1"] .preset {
  padding: 4px 10px;
  border: 1px solid var(--line);
  border-radius: 999px;
  font-size: 12px;
}
.picker[data-months="1"] .preset[aria-pressed="true"] {
  box-shadow: none;
  border-color: color-mix(in srgb, var(--text) 45%, var(--tint));
}
.picker[data-months="1"] .main {
  padding: 12px 12px 4px;
}
.picker[data-months="1"] .footer {
  flex-wrap: wrap;
  padding-inline: 12px;
}
@media (max-width: 759px) {
  .picker {
    --cell: 40px;
  }
}
@media (max-width: 340px) {
  .picker {
    --cell: 38px;
  }
  .field-box {
    padding-inline: 7px;
  }
  .field-segments {
    font-size: 12px;
  }
}
</style>
