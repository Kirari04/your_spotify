import { timestampDate } from "@bufbuild/protobuf/wkt";

import type { HistoryListen } from "../gen/yourspotify/v1/app_pb";

export function duration(ms: number) {
  const seconds = Math.floor(ms / 1000);
  return (
    [
      [Math.floor(seconds / 86400), "d"],
      [Math.floor(seconds / 3600) % 24, "h"],
      [Math.floor(seconds / 60) % 60, "m"],
      [seconds % 60, "s"],
    ]
      .filter(([value]) => value)
      .map(([value, unit]) => `${value}${unit}`)
      .join(" ") || "0s"
  );
}

export function listenDate(listen: HistoryListen) {
  return listen.playedAt ? timestampDate(listen.playedAt) : undefined;
}

export function listenedAt(
  listen: HistoryListen,
  timeZone: string,
  now: Date,
  locale?: string,
) {
  const date = listenDate(listen);
  if (!date) return "—";
  const time: Intl.DateTimeFormatOptions = {
    hour: "2-digit",
    minute: "2-digit",
    timeZone,
  };
  const dateOptions: Intl.DateTimeFormatOptions =
    now.getTime() - date.getTime() < 86_400_000
      ? time
      : { ...time, day: "numeric", month: "short", year: "numeric" };
  return new Intl.DateTimeFormat(locale, dateOptions).format(date);
}

export function spotifyUrl(type: "track" | "artist" | "album", id: string) {
  return id
    ? `https://open.spotify.com/${type}/${encodeURIComponent(id)}`
    : undefined;
}

export function selectListen(
  ids: string[],
  selected: string[],
  id: string,
  mode: "single" | "add" | "range" | "context",
) {
  if (mode === "context" && selected.includes(id)) return selected;
  if (mode === "add") return [...new Set([...selected, id])];
  if (mode === "range") {
    const last = selected.at(-1);
    const from = last === undefined ? -1 : ids.indexOf(last);
    const to = ids.indexOf(id);
    if (from < 0 || to < 0) return [id];
    const range = ids.slice(Math.min(from, to), Math.max(from, to) + 1);
    return [
      ...new Set([...selected, ...(from <= to ? range : range.reverse())]),
    ];
  }
  return [id];
}
