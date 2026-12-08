import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";
import type { LocationQueryRaw } from "vue-router";

import {
  DayPart,
  ListeningPhaseKind,
  type DiscoveryItem,
  type ListeningPhase,
} from "../gen/yourspotify/v1/insights_pb";
import type {
  ListeningDay,
  RankedItem,
} from "../gen/yourspotify/v1/statistics_pb";
import { dateLabel } from "../statistics/model";

export const dayParts = [
  {
    id: "morning",
    value: DayPart.MORNING,
    label: "Morning",
    hours: "05:00–11:00",
  },
  {
    id: "afternoon",
    value: DayPart.AFTERNOON,
    label: "Afternoon",
    hours: "11:00–17:00",
  },
  {
    id: "evening",
    value: DayPart.EVENING,
    label: "Evening",
    hours: "17:00–22:00",
  },
  { id: "night", value: DayPart.NIGHT, label: "Night", hours: "22:00–05:00" },
] as const;

export function percent(part: bigint, whole: bigint, locale?: string) {
  return whole > 0n
    ? (Number(part) / Number(whole)).toLocaleString(locale, {
        style: "percent",
        maximumFractionDigits: 1,
      })
    : "—";
}

export function count(value: number | bigint, unit: string, locale?: string) {
  return `${value.toLocaleString(locale)} ${unit}${Number(value) === 1 ? "" : "s"}`;
}

export function localDate(
  date: Timestamp | undefined,
  zone: string,
  locale?: string,
  time = false,
) {
  if (!date) return "";
  return new Intl.DateTimeFormat(locale, {
    timeZone: zone,
    dateStyle: time ? undefined : "medium",
    timeStyle: time ? "short" : undefined,
  }).format(timestampDate(date));
}

export function bestDay(days: ListeningDay[]) {
  return days.reduce<ListeningDay | undefined>(
    (best, day) =>
      (day.total?.durationMs ?? 0n) > (best?.total?.durationMs ?? 0n) || !best
        ? day
        : best,
    undefined,
  );
}

export function topLocation(kind: string, query: LocationQueryRaw) {
  return { name: "stats-top", params: { kind }, query };
}

export function dayTop(date: string) {
  return topLocation("songs", { period: "day", at: date });
}

export function discoveryRows(
  items: DiscoveryItem[],
  zone: string,
  locale?: string,
) {
  return items.flatMap(
    ({
      item,
      firstPlayedAt,
      lastPlayedBeforePeriod,
      activeMonths,
      laterListens,
      firstTrack,
    }) => {
      if (!item) return [];
      const heard = localDate(firstPlayedAt, zone, locale);
      const before = localDate(lastPlayedBeforePeriod, zone, locale);
      const note = [
        item.subtitle,
        heard &&
          (before
            ? `Returned ${heard}`
            : `First heard ${heard}${firstTrack?.name ? ` with ${firstTrack.name}` : ""}`),
        before && `Previously heard ${before}`,
        activeMonths > 0 && count(activeMonths, "active month", locale),
        laterListens > 0n && `${count(laterListens, "later play", locale)}`,
      ]
        .filter(Boolean)
        .join(" · ");
      return [{ ...item, subtitle: note }];
    },
  );
}

export function phaseLabel(phase: ListeningPhase, locale?: string) {
  const kind = {
    [ListeningPhaseKind.HOOK]: "New find",
    [ListeningPhaseKind.COMEBACK]: "Comeback",
    [ListeningPhaseKind.AGAIN]: "Hooked again",
    [ListeningPhaseKind.UNSPECIFIED]: "Listening phase",
  }[phase.kind];
  return [
    kind,
    phase.startDate && dateLabel(phase.startDate, "day", locale),
    count(phase.weeks, "week", locale),
    count(phase.listens, "play", locale),
    phase.ongoing && "Ongoing",
    phase.breakDays > 0 && `${count(phase.breakDays, "day", locale)} away`,
    phase.knownDays > 0 &&
      `First heard ${count(phase.knownDays, "day", locale)} earlier`,
    phase.keptAYearLater === true && "Still listening a year later",
    phase.keptAYearLater === false && "No plays a year later",
  ]
    .filter(Boolean)
    .join(" · ");
}

export function ranks(items: { item?: RankedItem }[]) {
  return items.flatMap(({ item }) => item ?? []);
}
