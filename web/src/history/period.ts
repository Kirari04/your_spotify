import { TZDate } from "@date-fns/tz";
import {
  addDays,
  addHours,
  addMonths,
  addWeeks,
  addYears,
  startOfDay,
  startOfHour,
  startOfMonth,
  startOfWeek,
  startOfYear,
  type Day,
} from "date-fns";

// Calendar periods: today, this week, a given month… They are reached from
// the date picker and from links to a specific day, month or year.
export const presets = [
  {
    id: "day",
    label: "Day",
    current: "Today",
    start: startOfDay,
    shift: addDays,
  },
  {
    id: "week",
    label: "Week",
    current: "This week",
    start: startOfWeek,
    shift: addWeeks,
  },
  {
    id: "month",
    label: "Month",
    current: "This month",
    start: startOfMonth,
    shift: addMonths,
  },
  {
    id: "year",
    label: "Year",
    current: "This year",
    start: startOfYear,
    shift: addYears,
  },
] as const;

// Rolling windows end now and are what the period buttons choose. 24h
// counts whole hours, 7d and 30d whole days including today, and 12m whole
// months including the current one, so no bucket is cut off at the start.
export const windows = [
  { id: "24h", label: "24h", name: "Last 24 hours", unit: "hour", size: 24 },
  { id: "7d", label: "7d", name: "Last 7 days", unit: "day", size: 7 },
  { id: "30d", label: "30d", name: "Last 30 days", unit: "day", size: 30 },
  { id: "12m", label: "12m", name: "Last 12 months", unit: "month", size: 12 },
] as const;

export type Unit = (typeof presets)[number]["id"];
export type Span = (typeof windows)[number]["id"];
export type Period =
  | { kind: "preset"; unit: Unit; anchor?: string }
  // Without an anchor the window is live and ends now. A stepped window's
  // anchor is the last hour (24h, `YYYY-MM-DDTHH`) or day it includes.
  | { kind: "rolling"; span: Span; anchor?: string }
  | { kind: "all" }
  | { kind: "custom"; from: string; to: string };

export const defaultSpan: Span = "30d";
export const defaultPeriod: Period = { kind: "rolling", span: defaultSpan };

export function rollingWindow(span: Span) {
  return windows.find((option) => option.id === span)!;
}

export function parseDay(day: string, zone: string) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(day)) return undefined;
  const [year, month, date] = day.split("-").map(Number);
  if (year < 1000) return undefined;
  const parsed = new TZDate(year, month - 1, date, zone);
  return dayOf(parsed) === day ? parsed : undefined;
}

export function dayOf(date: Date) {
  return [date.getFullYear(), date.getMonth() + 1, date.getDate()]
    .map((value) => String(value).padStart(2, "0"))
    .join("-");
}

export function hourOf(date: Date) {
  return `${dayOf(date)}T${String(date.getHours()).padStart(2, "0")}`;
}

// Local hours that a DST change skips are rejected rather than moved.
export function parseHour(value: string, zone: string) {
  const match = /^(\d{4}-\d{2}-\d{2})T(\d{2})$/.exec(value);
  const day = match && parseDay(match[1], zone);
  if (!day || Number(match[2]) > 23) return undefined;
  const parsed = new TZDate(
    day.getFullYear(),
    day.getMonth(),
    day.getDate(),
    Number(match[2]),
    zone,
  );
  return hourOf(parsed) === value ? parsed : undefined;
}

export function timeZoneOrLocal(zone: string) {
  try {
    return new Intl.DateTimeFormat("en-US", {
      timeZone: zone || undefined,
    }).resolvedOptions().timeZone;
  } catch {
    return new Intl.DateTimeFormat().resolvedOptions().timeZone;
  }
}

export function dateLocale(format?: string) {
  if (!format || format === "default") return undefined;
  try {
    return Intl.getCanonicalLocales(format)[0];
  } catch {
    return undefined;
  }
}

export function weekStart(day?: number): Day {
  return day !== undefined && Number.isInteger(day) && day >= 0 && day <= 6
    ? (day as Day)
    : 1;
}

// The window that ends with `last`, the final hour or day it includes.
function windowEnding(span: Span, last: Date, zone: string) {
  const option = rollingWindow(span);
  const local = new TZDate(last.getTime(), zone);
  if (option.unit === "hour") {
    // Real hours, so a DST change still gives 24 of them.
    const end = addHours(startOfHour(local), 1);
    return { start: addHours(end, -option.size), end };
  }
  if (option.unit === "day") {
    const end = addDays(startOfDay(local), 1);
    return { start: addDays(end, -option.size), end };
  }
  const end = addMonths(startOfMonth(local), 1);
  return { start: addMonths(end, -option.size), end };
}

function rollingAnchor(span: Span, anchor: string | undefined, zone: string) {
  if (!anchor) return undefined;
  return rollingWindow(span).unit === "hour"
    ? parseHour(anchor, zone)
    : parseDay(anchor, zone);
}

function rollingBounds(
  period: Extract<Period, { kind: "rolling" }>,
  now: Date,
  zone: string,
) {
  const live = windowEnding(period.span, now, zone);
  const last = rollingAnchor(period.span, period.anchor, zone);
  if (!last) return live;
  const stepped = windowEnding(period.span, last, zone);
  // A window reaching past the live one is the live one.
  return stepped.end.getTime() >= live.end.getTime() ? live : stepped;
}

/** Whether a period is a rolling window that ends now. */
export function isLive(period: Period, now: Date, zone: string) {
  if (period.kind !== "rolling") return false;
  return (
    rollingBounds(period, now, zone).end.getTime() ===
    windowEnding(period.span, now, zone).end.getTime()
  );
}

export function periodBounds(
  period: Period,
  now: Date,
  zone: string,
  weekStartsOn: Day = 1,
) {
  if (period.kind === "all") return undefined;
  if (period.kind === "rolling") return rollingBounds(period, now, zone);
  if (period.kind === "custom") {
    const start = parseDay(period.from, zone);
    const last = parseDay(period.to, zone);
    return start && last && start <= last
      ? { start, end: addDays(last, 1) }
      : undefined;
  }
  const preset = presets.find((option) => option.id === period.unit)!;
  const anchor =
    (period.anchor && parseDay(period.anchor, zone)) ||
    new TZDate(now.getTime(), zone);
  const start = preset.start(anchor, { weekStartsOn });
  return { start, end: preset.shift(start, 1) };
}

export type SteppablePeriod = Extract<Period, { kind: "preset" | "rolling" }>;

/**
 * Moves a calendar period by whole units, and a rolling window by its own
 * length. Stepping a window forward onto the live one returns the live one.
 */
export function stepPeriod(
  period: SteppablePeriod,
  change: number,
  now: Date,
  zone: string,
  weekStartsOn: Day = 1,
): SteppablePeriod {
  if (period.kind === "rolling") {
    const option = rollingWindow(period.span);
    const range = rollingBounds(period, now, zone);
    const last = new TZDate(range.end.getTime() - 1, zone);
    let anchor: string;
    if (option.unit === "hour")
      anchor = hourOf(new TZDate(addHours(last, change * 24).getTime(), zone));
    else if (option.unit === "day")
      anchor = dayOf(addDays(last, change * option.size));
    else
      anchor = dayOf(addDays(addMonths(range.end, change * option.size), -1));
    const next = { kind: "rolling", span: period.span, anchor } as const;
    return isLive(next, now, zone)
      ? { kind: "rolling", span: period.span }
      : next;
  }
  const preset = presets.find((option) => option.id === period.unit)!;
  const range = periodBounds(period, now, zone, weekStartsOn)!;
  return { ...period, anchor: dayOf(preset.shift(range.start, change)) };
}

/**
 * Reads a period from the URL. `period=24h|7d|30d|12m` (with `at` once
 * stepped back), `day|week|month|year` with `at`, `custom` with `from` and
 * `to`, and `all` are understood; anything else is the default window.
 */
export function readPeriod(
  query: Record<string, unknown>,
  zone: string,
): Period {
  if (query.period === "all") return { kind: "all" };
  if (
    query.period === "custom" &&
    typeof query.from === "string" &&
    typeof query.to === "string"
  ) {
    const period = { kind: "custom", from: query.from, to: query.to } as const;
    if (periodBounds(period, new Date(), zone)) return period;
  }
  const at = typeof query.at === "string" ? query.at : undefined;
  const option = windows.find((item) => item.id === query.period);
  if (option) {
    return {
      kind: "rolling",
      span: option.id,
      anchor: rollingAnchor(option.id, at, zone) ? at : undefined,
    };
  }
  const preset = presets.find((item) => item.id === query.period);
  if (preset) {
    return {
      kind: "preset",
      unit: preset.id,
      anchor: at && parseDay(at, zone) ? at : undefined,
    };
  }
  return defaultPeriod;
}

/** The URL query for a period, the inverse of readPeriod. */
export function periodQuery(period: Period) {
  switch (period.kind) {
    case "all":
      return { period: "all" };
    case "custom":
      return { period: "custom", from: period.from, to: period.to };
    case "preset":
      return { period: period.unit, at: period.anchor };
    case "rolling":
      return { period: period.span, at: period.anchor };
  }
}

/**
 * The saved default period for statistics pages. Older versions saved a
 * calendar unit, and "day" was the default nobody had to choose, so the
 * calendar units map onto the nearest window and "day" onto the default.
 */
export function preferredSpan(value?: string): Span | "all" {
  switch (value) {
    case "24h":
    case "7d":
    case "30d":
    case "12m":
    case "all":
      return value;
    case "week":
      return "7d";
    case "year":
      return "12m";
    default:
      return defaultSpan;
  }
}

export function rangeLabel(
  period: Period,
  now: Date,
  zone: string,
  weekStartsOn: Day = 1,
  locale?: string,
) {
  if (period.kind === "all") return "All time";
  const bounds = periodBounds(period, now, zone, weekStartsOn);
  if (!bounds) return "Choose dates";
  const format = (date: Date, options: Intl.DateTimeFormatOptions) =>
    new Intl.DateTimeFormat(locale, { ...options, timeZone: zone }).format(
      date,
    );
  const { start, end } = bounds;
  const last = new TZDate(end.getTime() - 1, zone);
  const full = { month: "short", day: "numeric", year: "numeric" } as const;
  const thisYear = new TZDate(now.getTime(), zone).getFullYear();

  if (period.kind === "rolling") {
    const option = rollingWindow(period.span);
    if (isLive(period, now, zone)) return option.name;
    const local = (date: Date) => new TZDate(date.getTime(), zone);
    const sameYear = local(start).getFullYear() === local(last).getFullYear();
    if (option.unit === "month") {
      const month = { month: "short", year: "numeric" } as const;
      return `${format(start, month)} – ${format(last, month)}`;
    }
    if (option.unit === "hour") {
      const hour = {
        month: "short",
        day: "numeric",
        hour: "numeric",
        minute: "2-digit",
      } as const;
      const year = (date: Date) =>
        local(date).getFullYear() === thisYear ? undefined : "numeric";
      return `${format(start, { ...hour, year: year(start) })} – ${format(end, { ...hour, year: year(end) })}`;
    }
    const day = { month: "short", day: "numeric" } as const;
    const lastYear = local(last).getFullYear() === thisYear;
    return `${format(start, { ...day, year: sameYear ? undefined : "numeric" })} – ${format(last, { ...day, year: lastYear ? undefined : "numeric" })}`;
  }

  if (period.kind === "preset") {
    const current = periodBounds(
      { kind: "preset", unit: period.unit },
      now,
      zone,
      weekStartsOn,
    )!;
    if (current.start.getTime() === start.getTime())
      return presets.find((option) => option.id === period.unit)!.current;
    if (period.unit === "day") {
      if (addDays(start, 1).getTime() === current.start.getTime())
        return "Yesterday";
      return format(start, { ...full, weekday: "short" });
    }
    if (period.unit === "week" && end.getTime() === current.start.getTime())
      return "Last week";
    if (period.unit === "month") {
      return format(start, {
        month: "long",
        year:
          start.getFullYear() === current.start.getFullYear()
            ? undefined
            : "numeric",
      });
    }
    if (period.unit === "year") return String(start.getFullYear());
  }

  if (dayOf(start) === dayOf(last)) return format(last, full);
  const first = format(start, {
    ...full,
    year: start.getFullYear() === last.getFullYear() ? undefined : "numeric",
  });
  return `${first} – ${format(last, full)}`;
}

/** What the step arrows say, e.g. "Previous 30 days" or "Next month". */
export function stepLabel(period: SteppablePeriod, change: -1 | 1) {
  const direction = change < 0 ? "Previous" : "Next";
  if (period.kind === "preset") return `${direction} ${period.unit}`;
  const option = rollingWindow(period.span);
  const unit = { hour: "hours", day: "days", month: "months" }[option.unit];
  return `${direction} ${option.size} ${unit}`;
}
