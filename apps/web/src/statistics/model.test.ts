import { timestampDate } from "@bufbuild/protobuf/wkt";
import { describe, expect, it } from "vitest";

import type { ListeningDay } from "../gen/yourspotify/v1/statistics_pb";
import {
  asListeningPeriod,
  collaboratorIds,
  previousBounds,
  timeline,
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

  it("deduplicates collaborator IDs and removes the current user from the selection", () => {
    expect(
      collaboratorIds("friend, ,self, friend, other", "self"),
    ).toStrictEqual(["friend", "other"]);
  });
});
