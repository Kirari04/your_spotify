// Decisions behind the date range picker: what it shows when it opens,
// which shortcuts it offers and which period it hands back. Days are
// CalendarDates in the viewer's effective time zone, so "today" is the
// listener's today rather than the browser's.

import { TZDate } from "@date-fns/tz";
import { CalendarDate, parseDate } from "@internationalized/date";
import type { Day } from "date-fns";

import { dayOf, periodBounds, type Period } from "./period";

export type DayRange = { start: CalendarDate; end: CalendarDate };

// parseDay only accepts four-digit years.
export const firstDay = new CalendarDate(1000, 1, 1);

export function calendarDay(day: string) {
  try {
    const parsed = parseDate(day);
    return parsed.toString() === day ? parsed : undefined;
  } catch {
    return undefined;
  }
}

export function todayIn(now: Date, zone: string) {
  return parseDate(dayOf(new TZDate(now.getTime(), zone)));
}

function clampDay(day: CalendarDate, last: CalendarDate) {
  if (day.compare(firstDay) < 0) return firstDay;
  return day.compare(last) > 0 ? last : day;
}

// Puts the days in order and keeps them between the first allowed day and
// today, since periods cannot reach into the future.
export function clampRange(range: DayRange, today: CalendarDate): DayRange {
  const [start, end] =
    range.start.compare(range.end) <= 0
      ? [range.start, range.end]
      : [range.end, range.start];
  return { start: clampDay(start, today), end: clampDay(end, today) };
}

// The selection shown when the picker opens: the days the current period
// has covered so far. All time starts with nothing selected.
export function initialRange(
  period: Period,
  now: Date,
  zone: string,
  weekStartsOn: Day,
): DayRange | undefined {
  const bounds = periodBounds(period, now, zone, weekStartsOn);
  if (!bounds) return undefined;
  const last = new TZDate(bounds.end.getTime() - 1, zone);
  return clampRange(
    { start: parseDate(dayOf(bounds.start)), end: parseDate(dayOf(last)) },
    todayIn(now, zone),
  );
}

// The first month on screen. The selection's end is always visible, its
// start too when both fit, and the view never opens on months that are
// entirely in the future.
export function firstVisibleMonth(
  range: Partial<DayRange> | undefined,
  today: CalendarDate,
  months: number,
) {
  const span = months - 1;
  const end = range?.end ?? range?.start ?? today;
  const start = range?.start ?? end;
  const monthOf = (day: CalendarDate) => day.set({ day: 1 });
  const fromEnd = monthOf(end).subtract({ months: span });
  let first = monthOf(start).compare(fromEnd) > 0 ? monthOf(start) : fromEnd;
  const latest = monthOf(today).subtract({ months: span });
  if (first.compare(latest) > 0) first = latest;
  return first;
}

export function customPeriod(range: DayRange): Period {
  return {
    kind: "custom",
    from: range.start.toString(),
    to: range.end.toString(),
  };
}

export function isCompleteRange(
  range: Partial<DayRange> | null | undefined,
  today: CalendarDate,
): range is DayRange {
  return Boolean(
    range?.start &&
    range.end &&
    range.start.compare(range.end) <= 0 &&
    range.start.compare(firstDay) >= 0 &&
    range.end.compare(today) <= 0,
  );
}

export function dayCount(range: DayRange) {
  return range.end.compare(range.start) + 1;
}

export type RangePreset = { id: string; label: string; period: Period };

// The period buttons already offer the last 24 hours, 7 and 30 days and 12
// months, so the shortcuts add a longer window and the calendar periods.
// Calendar months and years stay calendar periods, so the arrows step by
// month or year after choosing them.
export function rangePresets(today: CalendarDate): RangePreset[] {
  const calendar = (
    id: string,
    label: string,
    unit: "month" | "year",
    anchor?: CalendarDate,
  ): RangePreset => ({
    id,
    label,
    period: { kind: "preset", unit, anchor: anchor?.toString() },
  });
  const month = today.set({ day: 1 });
  const year = today.set({ month: 1, day: 1 });
  return [
    {
      id: "90d",
      label: "Last 90 days",
      period: customPeriod({ start: today.subtract({ days: 89 }), end: today }),
    },
    // The current month and year keep following today, like the buttons.
    calendar("this-month", "This month", "month"),
    calendar(
      "last-month",
      "Last month",
      "month",
      month.subtract({ months: 1 }),
    ),
    calendar("this-year", "This year", "year"),
    calendar("last-year", "Last year", "year", year.subtract({ years: 1 })),
  ];
}

// A shortcut counts as chosen when it covers exactly the same days.
export function samePeriod(
  a: Period,
  b: Period,
  now: Date,
  zone: string,
  weekStartsOn: Day,
) {
  const first = periodBounds(a, now, zone, weekStartsOn);
  const second = periodBounds(b, now, zone, weekStartsOn);
  if (!first || !second) return a.kind === "all" && b.kind === "all";
  return (
    first.start.getTime() === second.start.getTime() &&
    first.end.getTime() === second.end.getTime()
  );
}

// Reka falls back to English without a locale, while the rest of the app
// formats with the browser's own when the user keeps the default format.
export function pickerLocale(locale?: string) {
  return locale ?? new Intl.DateTimeFormat().resolvedOptions().locale;
}
