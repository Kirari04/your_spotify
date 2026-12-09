import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { TZDate } from "@date-fns/tz";
import { addDays, differenceInCalendarDays } from "date-fns";
import type { LocationQueryRaw } from "vue-router";

import {
  CatalogKind,
  RankingMetric,
  type ListeningDay,
  type ListeningHour,
  type ListeningPeriod,
  type ListeningTotal,
} from "../gen/yourspotify/v1/statistics_pb";
import {
  dayOf,
  periodBounds,
  periodQuery,
  stepPeriod,
} from "../history/period";

export { periodQuery };

export const catalog = [
  {
    path: "songs",
    detail: "song",
    label: "Songs",
    singular: "Song",
    kind: CatalogKind.TRACK,
  },
  {
    path: "artists",
    detail: "artist",
    label: "Artists",
    singular: "Artist",
    kind: CatalogKind.ARTIST,
  },
  {
    path: "albums",
    detail: "album",
    label: "Albums",
    singular: "Album",
    kind: CatalogKind.ALBUM,
  },
] as const;

export type Catalog = (typeof catalog)[number];

export function itemLocation(
  item: Catalog,
  id: string,
  query?: LocationQueryRaw,
) {
  return { name: "stats-item", params: { item: item.detail, id }, query };
}

export function asListeningPeriod(
  start?: number,
  end?: number,
): ListeningPeriod | undefined {
  if (start === undefined || end === undefined) return undefined;
  return {
    $typeName: "yourspotify.v1.ListeningPeriod",
    // The exclusive start needs to include plays at local midnight.
    start: timestampFromDate(new Date(start - 1)),
    end: timestampFromDate(new Date(end)),
  };
}

export function previousBounds(...args: Parameters<typeof periodBounds>) {
  const [period, now, zone, weekStart] = args;
  if (period.kind === "all") return undefined;
  if (period.kind === "preset" || period.kind === "rolling") {
    return periodBounds(
      stepPeriod(period, -1, now, zone, weekStart),
      now,
      zone,
      weekStart,
    );
  }
  const bounds = periodBounds(...args);
  if (!bounds) return undefined;
  const { start, end } = bounds;
  return {
    start: addDays(start, -differenceInCalendarDays(end, start)),
    end: start,
  };
}

export function formatDuration(ms: bigint | number, locale?: string) {
  const minutes =
    typeof ms === "bigint" ? ms / 60_000n : BigInt(Math.floor(ms / 60_000));
  const hours = minutes / 60n;
  const left = minutes % 60n;
  if (ms > 0 && minutes === 0n) return "<1m";
  return hours
    ? `${hours.toLocaleString(locale)}h ${left.toLocaleString(locale)}m`
    : `${left.toLocaleString(locale)}m`;
}

export function formatPlays(listens: bigint, locale?: string) {
  return `${listens.toLocaleString(locale)} ${listens === 1n ? "play" : "plays"}`;
}

export function formatSpokenDuration(ms: bigint, locale?: string) {
  const seconds = ms / 1_000n;
  if (ms > 0n && seconds === 0n) return "less than one second";
  const units = [
    ["hour", seconds / 3_600n],
    ["minute", (seconds / 60n) % 60n],
    ["second", seconds % 60n],
  ] as const;
  return units
    .filter(
      ([unit, value]) => value > 0n || (seconds === 0n && unit === "second"),
    )
    .map(([unit, value]) =>
      new Intl.NumberFormat(locale, {
        style: "unit",
        unit,
        unitDisplay: "long",
      }).format(value),
    )
    .join(" ");
}

export function timelineScale(peak: number, metric: RankingMetric) {
  const time = metric === RankingMetric.DURATION;
  const [divisor, suffix] = !time
    ? ([1, ""] as const)
    : peak >= 3 * 3_600_000
      ? ([3_600_000, "h"] as const)
      : peak >= 5 * 60_000
        ? ([60_000, "m"] as const)
        : ([1_000, "s"] as const);
  const scaledPeak = peak / divisor;
  const target = Math.max(suffix === "h" ? 0.5 : 1, scaledPeak / 4);
  const magnitude = 10 ** Math.floor(Math.log10(target));
  const step =
    [1, 2, 5, 10].find((candidate) => candidate * magnitude >= target) ?? 10;
  const interval = step * magnitude;
  const max = Math.max(1, Math.ceil(scaledPeak / interval)) * interval;
  return { divisor, suffix, interval, max };
}

export function metricValue(
  total: Pick<ListeningTotal, "listens" | "durationMs"> | undefined,
  metric: RankingMetric,
) {
  return (
    (metric === RankingMetric.DURATION ? total?.durationMs : total?.listens) ??
    0n
  );
}

export type Point = { date: string; listens: bigint; durationMs: bigint };
export type Bucket = "hour" | "day" | "month" | "year";

export function hourlyPoints(
  date: string,
  heatmap: ListeningHour[],
  lastHour: number,
) {
  const weekday = new Date(`${date}T00:00:00Z`).getUTCDay() || 7;
  const hours = new Map(
    heatmap
      .filter((cell) => cell.weekday === weekday && cell.hour <= lastHour)
      .map((cell) => [cell.hour, cell.total]),
  );
  if (!hours.size) return [];
  return Array.from({ length: lastHour + 1 }, (_, hour): Point => ({
    date: `${date}T${String(hour).padStart(2, "0")}:00`,
    listens: hours.get(hour)?.listens ?? 0n,
    durationMs: hours.get(hour)?.durationMs ?? 0n,
  }));
}

// One point per local hour of a window shorter than a week, such as the
// last 24 hours, from the weekday-by-hour totals the overview already
// returns. Within such a window each local weekday and hour occurs once,
// except the hour a DST change repeats, which the totals already merge.
export function windowHours(
  start: Date,
  end: Date,
  zone: string,
  heatmap: ListeningHour[],
) {
  const cells = new Map(
    heatmap.map((cell) => [`${cell.weekday}:${cell.hour}`, cell.total]),
  );
  const points: Point[] = [];
  for (let at = start.getTime(); at < end.getTime(); at += 3_600_000) {
    const local = new TZDate(at, zone);
    const hour = local.getHours();
    const date = `${dayOf(local)}T${String(hour).padStart(2, "0")}:00`;
    if (points.at(-1)?.date === date) continue;
    const total = cells.get(`${local.getDay() || 7}:${hour}`);
    points.push({
      date,
      listens: total?.listens ?? 0n,
      durationMs: total?.durationMs ?? 0n,
    });
  }
  return points;
}

export function timeline(
  days: ListeningDay[],
  preferMonths: boolean,
  start?: string,
  end?: string,
) {
  const observed = days.map((day) => day.date).sort();
  const first = start ?? observed[0];
  const last = end ?? observed.at(-1);
  if (!first || !last || days.length === 0 || last < first)
    return { bucket: "day" as const, points: [] };
  const span = (Date.parse(last) - Date.parse(first)) / 86_400_000;
  const bucket: Bucket = preferMonths
    ? "month"
    : span >= 366 * 4
      ? "year"
      : span >= 62
        ? "month"
        : "day";
  const length = bucket === "day" ? 10 : bucket === "month" ? 7 : 4;
  const sums = new Map<string, Point>();
  for (const day of days) {
    if (day.date < first || day.date > last) continue;
    const date = day.date.slice(0, length);
    const point = sums.get(date) ?? { date, listens: 0n, durationMs: 0n };
    point.listens += day.total?.listens ?? 0n;
    point.durationMs += day.total?.durationMs ?? 0n;
    sums.set(date, point);
  }
  const points = [];
  const cursor = new Date(
    `${first.slice(0, length).padEnd(10, "-01")}T00:00:00Z`,
  );
  for (
    let date = first.slice(0, length);
    date <= last.slice(0, length);
    date = cursor.toISOString().slice(0, length)
  ) {
    points.push(sums.get(date) ?? { date, listens: 0n, durationMs: 0n });
    if (bucket === "day") cursor.setUTCDate(cursor.getUTCDate() + 1);
    else if (bucket === "month") cursor.setUTCMonth(cursor.getUTCMonth() + 1);
    else cursor.setUTCFullYear(cursor.getUTCFullYear() + 1);
  }
  return { bucket, points };
}

export function dateLabel(
  date: string,
  bucket: Bucket,
  locale?: string,
  compact = false,
) {
  if (bucket === "hour") {
    return new Intl.DateTimeFormat(locale, {
      timeZone: "UTC",
      hourCycle: "h23",
      hour: "2-digit",
      minute: "2-digit",
      year: compact ? undefined : "numeric",
      month: compact ? undefined : "short",
      day: compact ? undefined : "numeric",
    }).format(new Date(`${date}Z`));
  }
  const value = new Date(`${date.padEnd(10, "-01")}T00:00:00Z`);
  return new Intl.DateTimeFormat(locale, {
    timeZone: "UTC",
    year: bucket === "day" && compact ? undefined : "numeric",
    month: bucket === "year" ? undefined : "short",
    day: bucket === "day" ? "numeric" : undefined,
  }).format(value);
}

export function collaboratorIds(query: unknown, self?: string) {
  if (typeof query !== "string") return [];
  return [
    ...new Set(
      query
        .split(",")
        .map((id) => id.trim())
        .filter((id) => id && id !== self),
    ),
  ];
}

/**
 * Builds a `placeholderData` function that keeps the previous answer only
 * while the query still describes the same subject. Queries tag their
 * subject (viewer, share, item, ranking kind…) in `meta.subject`, so a new
 * period or metric keeps the old figures on screen, but another item, user or
 * share never shows the previous one's data.
 */
export function keepSubject(subject: readonly unknown[]) {
  const key = subjectKey(subject);
  return <T>(
    previous: T | undefined,
    query?: { meta?: Record<string, unknown> },
  ) => (query?.meta?.subject === key ? previous : undefined);
}

export function subjectKey(subject: readonly unknown[]) {
  return JSON.stringify(subject, (_, value: unknown) =>
    typeof value === "bigint" ? value.toString() : value,
  );
}
