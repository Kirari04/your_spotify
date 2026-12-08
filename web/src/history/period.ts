import { TZDate } from "@date-fns/tz";
import {
  addDays,
  addMonths,
  addWeeks,
  addYears,
  startOfDay,
  startOfMonth,
  startOfWeek,
  startOfYear,
  type Day,
} from "date-fns";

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

export type Unit = (typeof presets)[number]["id"];
export type Period =
  | { kind: "preset"; unit: Unit; anchor?: string }
  | { kind: "all" }
  | { kind: "custom"; from: string; to: string };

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

export function periodBounds(
  period: Period,
  now: Date,
  zone: string,
  weekStartsOn: Day = 1,
) {
  if (period.kind === "all") return undefined;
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

export function stepPeriod(
  period: Extract<Period, { kind: "preset" }>,
  change: number,
  now: Date,
  zone: string,
  weekStartsOn: Day = 1,
): Period {
  const preset = presets.find((option) => option.id === period.unit)!;
  const range = periodBounds(period, now, zone, weekStartsOn)!;
  return { ...period, anchor: dayOf(preset.shift(range.start, change)) };
}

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
  const preset = presets.find((option) => option.id === query.period);
  const anchor =
    typeof query.at === "string" && parseDay(query.at, zone)
      ? query.at
      : undefined;
  return { kind: "preset", unit: preset?.id ?? "day", anchor };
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
