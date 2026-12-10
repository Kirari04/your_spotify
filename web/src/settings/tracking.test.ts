import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { describe, expect, test } from "vitest";

import {
  TrackingInterruption_Cause as Cause,
  TrackingInterruptionSchema,
  TrackingImportRangeSchema,
  TrackingStatusSchema,
} from "../gen/yourspotify/v1/account_pb";
import {
  formatGapDuration,
  importCoverageLabel,
  trackingTimeline,
} from "./tracking";

const day = 86_400_000;
const now = Date.parse("2026-12-10T12:00:00Z");
const at = (offset: number) => timestampFromDate(new Date(now + offset));
const gap = (
  start: number,
  end: number | undefined,
  cause = Cause.COLLECTION,
) =>
  create(TrackingInterruptionSchema, {
    startedAt: at(start),
    endedAt: end === undefined ? undefined : at(end),
    cause,
  });

describe("tracking timeline", () => {
  test("marks the window before the recorded history as unrecorded", () => {
    const status = create(TrackingStatusSchema, {
      recordedSince: at(-6 * day),
    });
    const timeline = trackingTimeline(status, now);
    expect(timeline.unrecorded).toBeCloseTo(80);
    expect(timeline.segments).toEqual([]);
    expect(timeline.ticks.at(-1)).toEqual({ at: now, position: 100 });
    expect(timeline.ticks[0].position).toBe(0);
  });

  test("history older than the window leaves nothing unrecorded", () => {
    const status = create(TrackingStatusSchema, {
      recordedSince: at(-90 * day),
    });
    expect(trackingTimeline(status, now).unrecorded).toBe(0);
  });

  test("runs an ongoing interruption to now and merges overlaps", () => {
    const status = create(TrackingStatusSchema, {
      recordedSince: at(-40 * day),
      interruptions: [
        gap(-1 * day, undefined, Cause.AUTHORIZATION),
        gap(-1.5 * day, -0.5 * day),
        gap(-3 * day, -2 * day),
        gap(-35 * day, -31 * day),
        gap(-31 * day, -29 * day),
      ],
    });
    const timeline = trackingTimeline(status, now);
    expect(timeline.inWindow).toHaveLength(4);
    const [clipped, resolved, ongoing] = timeline.segments;
    expect(clipped.left).toBe(0);
    expect(clipped.width).toBeCloseTo(100 / 30);
    expect(resolved).toMatchObject({ ongoing: false });
    expect(resolved.width).toBeCloseTo(100 / 30);
    expect(ongoing.ongoing).toBe(true);
    expect(ongoing.intervals).toHaveLength(2);
    expect(ongoing.left + ongoing.width).toBeCloseTo(100);
    expect(ongoing.left).toBeCloseTo(100 - 150 / 30);
  });

  test("shows a delay from the last successful check after an hour", () => {
    const hour = 3_600_000;
    const status = create(TrackingStatusSchema, {
      recordedSince: at(-day),
      lastCheckedAt: at(-hour),
    });
    expect(trackingTimeline(status, now - 1).segments).toEqual([]);
    const timeline = trackingTimeline(status, now);
    expect(timeline.inWindow).toMatchObject([
      { start: now - hour, end: now, ongoing: true, provisional: true },
    ]);
    expect(timeline.segments[0].left + timeline.segments[0].width).toBeCloseTo(
      100,
    );
    expect(status.interruptionCount).toBe(0n);
    status.interruptions = [gap(-2 * hour, undefined, Cause.AUTHORIZATION)];
    expect(trackingTimeline(status, now).inWindow).toMatchObject([
      {
        start: now - 2 * hour,
        end: now,
        ongoing: true,
        cause: Cause.AUTHORIZATION,
      },
    ]);
  });

  test("combines overlapping file dates without bridging separate ranges", () => {
    const file = (start: number, end: number) =>
      create(TrackingImportRangeSchema, {
        firstPlayAt: at(start * day),
        lastPlayAt: at(end * day),
      });
    const status = create(TrackingStatusSchema, {
      recordedSince: at(-40 * day),
      interruptions: [gap(-4 * day, -2 * day), gap(-9 * day, -5 * day)],
      importRanges: [file(-10, -8), file(-7, -6), file(-5, -3), file(-3.5, -1)],
    });
    const timeline = trackingTimeline(status, now);
    expect(timeline.importOverlap.map((range) => range.width)).toEqual([
      expect.closeTo(100 / 30),
      expect.closeTo(100 / 30),
      expect.closeTo(200 / 30),
    ]);
    expect(importCoverageLabel(timeline.inWindow[0])).toContain(
      "entire interruption",
    );
    expect(importCoverageLabel(timeline.inWindow[1])).toContain("overlap part");
  });
});

test("formats interruption lengths", () => {
  expect(formatGapDuration(20_000)).toBe("under a minute");
  expect(formatGapDuration(65 * 60_000)).toBe("1 h 5 min");
  expect(formatGapDuration(day + 3 * 3_600_000)).toBe("1 day 3 h");
  expect(formatGapDuration(2 * day)).toBe("2 days");
});
