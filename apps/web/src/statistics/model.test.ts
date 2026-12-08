import { timestampDate } from "@bufbuild/protobuf/wkt";
import { describe, expect, it } from "vitest";

import {
  RankingMetric,
  type ListeningDay,
} from "../gen/yourspotify/v1/statistics_pb";
import {
  asListeningPeriod,
  collaboratorIds,
  formatSpokenDuration,
  hourlyPoints,
  keepSubject,
  previousBounds,
  subjectKey,
  timeline,
  timelineScale,
} from "./model";

function day(date: string, listens: bigint): ListeningDay {
  return {
    $typeName: "yourspotify.v1.ListeningDay",
    date,
    total: {
      $typeName: "yourspotify.v1.ListeningTotal",
      listens,
      durationMs: listens * 120_000n,
    },
  };
}

describe("listening statistics", () => {
  it("translates inclusive local dates into exclusive API bounds over a DST transition", () => {
    const bounds = previousBounds(
      { kind: "preset", unit: "week", anchor: "2026-03-30" },
      new Date(),
      "Europe/Helsinki",
    )!;
    const period = asListeningPeriod(+bounds.start, +bounds.end)!;
    expect(timestampDate(period.start!).toISOString()).toBe(
      "2026-03-22T21:59:59.999Z",
    );
    expect(timestampDate(period.end!).toISOString()).toBe(
      "2026-03-29T21:00:00.000Z",
    );
  });

  it("totals dates in sorted calendar buckets and keeps silent months", () => {
    expect(
      timeline(
        [day("2026-03-01", 2n), day("2026-01-03", 5n), day("2026-01-01", 3n)],
        true,
      ),
    ).toStrictEqual({
      bucket: "month",
      points: [
        { date: "2026-01", listens: 8n, durationMs: 960_000n },
        { date: "2026-02", listens: 0n, durationMs: 0n },
        { date: "2026-03", listens: 2n, durationMs: 240_000n },
      ],
    });
  });

  it("keeps item histories monthly across years", () => {
    const days = [day("2019-10-01", 1n), day("2026-10-01", 2n)];
    expect(timeline(days, true).points).toHaveLength(85);
    expect(timeline(days, true).bucket).toBe("month");
    expect(timeline(days, false).bucket).toBe("year");
  });

  it("fills local hours and uses only the selected weekday", () => {
    const heatmap = [
      {
        $typeName: "yourspotify.v1.ListeningHour" as const,
        weekday: 7,
        hour: 1,
        total: day("2026-10-11", 2n).total,
      },
      {
        $typeName: "yourspotify.v1.ListeningHour" as const,
        weekday: 1,
        hour: 0,
        total: day("2026-10-12", 3n).total,
      },
    ];
    expect(hourlyPoints("2026-10-11", heatmap, 1)).toStrictEqual([
      { date: "2026-10-11T00:00", listens: 0n, durationMs: 0n },
      { date: "2026-10-11T01:00", listens: 2n, durationMs: 240_000n },
    ]);
    expect(hourlyPoints("2026-10-13", heatmap, 23)).toStrictEqual([]);
  });

  it("uses readable ticks in seconds, minutes, hours, and whole plays", () => {
    expect(timelineScale(8_000, RankingMetric.DURATION)).toStrictEqual({
      divisor: 1_000,
      suffix: "s",
      interval: 2,
      max: 8,
    });
    expect(timelineScale(2_400_000, RankingMetric.DURATION)).toStrictEqual({
      divisor: 60_000,
      suffix: "m",
      interval: 10,
      max: 40,
    });
    expect(timelineScale(3 * 3_600_000, RankingMetric.DURATION)).toStrictEqual({
      divisor: 3_600_000,
      suffix: "h",
      interval: 1,
      max: 3,
    });
    expect(timelineScale(1, RankingMetric.LISTENS)).toStrictEqual({
      divisor: 1,
      suffix: "",
      interval: 1,
      max: 1,
    });
  });

  it("speaks short durations without rounding them to zero minutes", () => {
    expect(formatSpokenDuration(15_000n, "en-US")).toBe("15 seconds");
    expect(formatSpokenDuration(3_661_000n, "en-US")).toBe(
      "1 hour 1 minute 1 second",
    );
  });

  it("deduplicates collaborator IDs and removes the current user from the selection", () => {
    expect(
      collaboratorIds("friend, ,self, friend, other", "self"),
    ).toStrictEqual(["friend", "other"]);
  });
});

describe("keepSubject", () => {
  const data = { items: [1, 2] };

  it("keeps data from a query about the same subject", () => {
    const keep = keepSubject(["user", "UTC", "artist"]);
    expect(
      keep(data, { meta: { subject: subjectKey(["user", "UTC", "artist"]) } }),
    ).toStrictEqual(data);
  });

  it("drops data from another subject or an untagged query", () => {
    const keep = keepSubject(["user", "UTC", "artist"]);
    expect(
      keep(data, { meta: { subject: subjectKey(["other", "UTC", "artist"]) } }),
    ).toBeUndefined();
    expect(
      keep(data, { meta: { subject: subjectKey(["user", "UTC", "song"]) } }),
    ).toBeUndefined();
    expect(keep(data, {})).toBeUndefined();
    expect(keep(data, undefined)).toBeUndefined();
  });

  it("encodes bigint parts", () => {
    expect(subjectKey(["a", 3n])).toBe('["a","3"]');
  });
});
