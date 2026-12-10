import { timestampDate } from "@bufbuild/protobuf/wkt";

import {
  type TrackingStatus,
  TrackingInterruption_Cause as Cause,
} from "../gen/yourspotify/v1/account_pb";

const dayMs = 86_400_000;
// Match trackingInterruptionThreshold in internal/spotifydb/tracking.go.
const interruptionThresholdMs = 60 * 60_000;
export const trackingWindowDays = 30;

type TimeRange = { start: number; end: number };

export type TrackingInterval = TimeRange & {
  /** While the interruption is ongoing, its end is `now`. */
  ongoing: boolean;
  provisional?: boolean;
  cause: Cause;
  importOverlap: TimeRange[];
};

export type TrackingSegment = {
  /** Percent of the window from its start. */
  left: number;
  width: number;
  ongoing: boolean;
  /** The interruptions drawn as this segment, newest first. */
  intervals: TrackingInterval[];
};

export type TrackingTimeline = {
  start: number;
  end: number;
  /** Percent of the window before the recorded history begins. */
  unrecorded: number;
  segments: TrackingSegment[];
  importOverlap: { left: number; width: number }[];
  ticks: { at: number; position: number }[];
  /** Interruptions that overlap the window, newest first. */
  inWindow: TrackingInterval[];
};

/** Recorded interruptions and any current collection delay, newest first. */
export function trackingIntervals(
  status: TrackingStatus,
  now: number,
): TrackingInterval[] {
  const imported = mergeRanges(
    status.importRanges.flatMap(({ firstPlayAt, lastPlayAt }) =>
      firstPlayAt && lastPlayAt
        ? [
            {
              start: timestampDate(firstPlayAt).getTime(),
              end: timestampDate(lastPlayAt).getTime(),
            },
          ]
        : [],
    ),
  );
  const intervals: Omit<TrackingInterval, "importOverlap">[] =
    status.interruptions
      .flatMap((interruption) => {
        if (!interruption.startedAt) return [];
        const start = timestampDate(interruption.startedAt).getTime();
        const ongoing = !interruption.endedAt;
        const end = interruption.endedAt
          ? timestampDate(interruption.endedAt).getTime()
          : Math.max(now, start);
        return [{ start, end, ongoing, cause: interruption.cause }];
      })
      .sort((a, b) => b.start - a.start || b.end - a.end);
  const lastCheckedAt = status.lastCheckedAt;
  const lastChecked = lastCheckedAt && timestampDate(lastCheckedAt).getTime();
  if (
    lastChecked !== undefined &&
    now - lastChecked >= interruptionThresholdMs &&
    !intervals.some((interval) => interval.ongoing)
  ) {
    intervals.unshift({
      start: lastChecked,
      end: now,
      ongoing: true,
      provisional: true,
      cause: Cause.COLLECTION,
    });
  }
  return intervals.map((interval) => ({
    ...interval,
    importOverlap: imported
      .map((range) => ({
        start: Math.max(interval.start, range.start),
        end: Math.min(interval.end, range.end),
      }))
      .filter(
        (range) => range.start <= range.end && range.start < interval.end,
      ),
  }));
}

function mergeRanges(ranges: TimeRange[]): TimeRange[] {
  const merged: TimeRange[] = [];
  for (const range of ranges.sort((a, b) => a.start - b.start)) {
    const last = merged.at(-1);
    if (last && range.start <= last.end)
      last.end = Math.max(last.end, range.end);
    else merged.push({ ...range });
  }
  return merged;
}

export function importCoverageLabel(interval: TrackingInterval) {
  const [first] = interval.importOverlap;
  if (!first) return "";
  if (first.start === interval.start && first.end === interval.end)
    return interval.ongoing
      ? "Import file dates span the range so far."
      : "Import file dates span this entire interruption.";
  return "Import file dates overlap part of this interruption.";
}

/**
 * Lays out the window ending at `now`. Overlapping interruptions share a
 * segment, and time before the recorded history is marked as unrecorded
 * rather than as uninterrupted.
 */
export function trackingTimeline(
  status: TrackingStatus,
  now: number,
  days = trackingWindowDays,
): TrackingTimeline {
  const end = now;
  const start = now - days * dayMs;
  const span = end - start;
  const position = (at: number) =>
    (100 * (Math.min(end, Math.max(start, at)) - start)) / span;
  const since = status.recordedSince
    ? timestampDate(status.recordedSince).getTime()
    : end;

  const inWindow = trackingIntervals(status, now).filter(
    (interval) => interval.end >= start && interval.start <= end,
  );
  const merged: {
    start: number;
    end: number;
    intervals: TrackingInterval[];
  }[] = [];
  for (const interval of [...inWindow].sort((a, b) => a.start - b.start)) {
    const last = merged.at(-1);
    if (last && interval.start <= last.end) {
      last.end = Math.max(last.end, interval.end);
      last.intervals.unshift(interval);
    } else
      merged.push({
        start: interval.start,
        end: interval.end,
        intervals: [interval],
      });
  }
  const segments = merged.map((group) => ({
    left: position(group.start),
    width: position(group.end) - position(group.start),
    ongoing: group.intervals.some((interval) => interval.ongoing),
    intervals: group.intervals,
  }));
  const importOverlap = mergeRanges(
    inWindow.flatMap((interval) => interval.importOverlap),
  )
    .filter((range) => range.start <= end && range.end >= start)
    .map((range) => ({
      left: position(range.start),
      width: position(range.end) - position(range.start),
    }));

  const step = Math.max(1, Math.round(days / 4)) * dayMs;
  const ticks = [];
  for (let at = start; at < end - step / 2; at += step)
    ticks.push({ at, position: position(at) });
  ticks.push({ at: end, position: 100 });

  return {
    start,
    end,
    unrecorded: position(since),
    segments,
    importOverlap,
    ticks,
    inWindow,
  };
}

export function formatGapDuration(ms: number) {
  const minutes = Math.max(0, Math.round(ms / 60_000));
  if (minutes < 1) return "under a minute";
  const days = Math.floor(minutes / 1_440);
  const hours = Math.floor((minutes % 1_440) / 60);
  const rest = minutes % 60;
  const parts = [
    days && `${days} ${days === 1 ? "day" : "days"}`,
    hours && `${hours} h`,
    !days && rest && `${rest} min`,
  ].filter(Boolean);
  return parts.join(" ");
}

export function causeLabel(cause: Cause) {
  switch (cause) {
    case Cause.AUTHORIZATION:
      return "Spotify authorization was rejected";
    case Cause.COLLECTION:
      return "No completed check for an hour or more";
    default:
      return "Tracking interrupted";
  }
}
