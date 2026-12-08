import { timestampDate } from "@bufbuild/protobuf/wkt";

import {
  ListeningPhaseKind,
  type ForgottenFavorite,
  type ListeningEra,
  type ListeningPhase,
  type LoyalFavorite,
} from "../gen/yourspotify/v1/insights_pb";
import { catalog, formatPlays, periodQuery } from "../statistics/model";

export const quietWindows = [
  { value: "3m", label: "3 months", days: 91 },
  { value: "6m", label: "6 months", days: 182 },
  { value: "1y", label: "1 year", days: 365 },
] as const;

export function quantity(value: number, unit: string, locale?: string) {
  return `${value.toLocaleString(locale)} ${unit}${value === 1 ? "" : "s"}`;
}

// Calendar strings are already local to the account.
export function calendarLabel(
  day: string,
  options: Intl.DateTimeFormatOptions,
  locale?: string,
) {
  if (!day) return "";
  const date = new Date(`${day.length === 7 ? day + "-01" : day}T00:00:00Z`);
  if (!Number.isFinite(date.getTime())) return "";
  return new Intl.DateTimeFormat(locale, {
    ...options,
    timeZone: "UTC",
  }).format(date);
}

export const monthLabel = (month: string, locale?: string) =>
  calendarLabel(month.slice(0, 7), { month: "short", year: "numeric" }, locale);

export function monthIndex(month: string) {
  return Number(month.slice(0, 4)) * 12 + Number(month.slice(5, 7)) - 1;
}

export function eraLabel(era: ListeningEra, locale?: string) {
  return era.firstMonth === era.lastMonth
    ? monthLabel(era.firstMonth, locale)
    : `${monthLabel(era.firstMonth, locale)} – ${monthLabel(era.lastMonth, locale)}`;
}

export function eraShare(era: ListeningEra, locale?: string) {
  if (era.totalListens === 0n) return "";
  return (Number(era.listens) / Number(era.totalListens)).toLocaleString(
    locale,
    { style: "percent", maximumFractionDigits: 0 },
  );
}

export function topLocation(
  kind: (typeof catalog)[number]["path"],
  from: string,
  to = from,
) {
  return {
    name: "stats-top",
    params: { kind },
    query: { ...periodQuery({ kind: "custom", from, to }), metric: "listens" },
  };
}

export function eraLocation(era: ListeningEra) {
  const last = new Date(`${era.lastMonth}-01T00:00:00Z`);
  last.setUTCMonth(last.getUTCMonth() + 1, 0);
  return topLocation(
    "artists",
    `${era.firstMonth}-01`,
    last.toISOString().slice(0, 10),
  );
}

export function forgottenNote(
  item: ForgottenFavorite,
  zone: string,
  locale?: string,
) {
  const heard = item.lastPlayedAt
    ? new Intl.DateTimeFormat(locale, {
        dateStyle: "medium",
        timeZone: zone,
      }).format(timestampDate(item.lastPlayedAt))
    : "";
  return [
    heard && `last heard ${heard}`,
    item.peakMonth &&
      `most in ${monthLabel(item.peakMonth, locale)} (${formatPlays(item.peakListens, locale)})`,
  ]
    .filter(Boolean)
    .join(" · ");
}

export function loyalNote(item: LoyalFavorite, locale?: string) {
  return [
    `in ${quantity(item.activeMonths, "month", locale)}`,
    item.firstMonth && `since ${monthLabel(item.firstMonth, locale)}`,
  ]
    .filter(Boolean)
    .join(" ");
}

function daysLabel(days: number, locale?: string) {
  if (days < 60) return quantity(days, "day", locale);
  if (days < 365) return quantity(Math.round(days / 30.44), "month", locale);
  return quantity(Math.round(days / 36.525) / 10, "year", locale);
}

export function phaseNote(phase: ListeningPhase, locale?: string) {
  const month = monthLabel(phase.startDate, locale);
  const event =
    {
      [ListeningPhaseKind.HOOK]: "Hooked",
      [ListeningPhaseKind.COMEBACK]: "Came back",
      [ListeningPhaseKind.AGAIN]: "Played a lot again",
      [ListeningPhaseKind.UNSPECIFIED]: "Listening phase",
    }[phase.kind] ?? "Listening phase";
  const detail =
    phase.kind === ListeningPhaseKind.COMEBACK && phase.breakDays
      ? `after a break of ${daysLabel(phase.breakDays, locale)}`
      : phase.kind === ListeningPhaseKind.HOOK && phase.knownDays >= 60
        ? `clicked after ${daysLabel(phase.knownDays, locale)}`
        : "";
  return [
    month ? `${event} in ${month}` : event,
    detail,
    formatPlays(phase.listens, locale),
    phase.keptAYearLater === true ? "still played a year later" : "",
  ]
    .filter(Boolean)
    .join(" · ");
}
