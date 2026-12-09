import { afterAll, beforeAll, describe, expect, it } from "vitest";

import { previousBounds, windowHours } from "../statistics/model";
import { duration, selectListen } from "./listens";
import {
  dateLocale,
  isLive,
  periodBounds,
  periodQuery,
  preferredSpan,
  rangeLabel,
  readPeriod,
  stepLabel,
  stepPeriod,
  weekStart,
  type Period,
  type Span,
  type SteppablePeriod,
} from "./period";

const zone = "Europe/Helsinki";
const now = new Date("2026-03-29T12:00:00Z");
const isoBounds = (bounds: ReturnType<typeof periodBounds>) =>
  bounds && [
    new Date(bounds.start).toISOString(),
    new Date(bounds.end).toISOString(),
  ];

describe("listening period", () => {
  it("uses the listening timezone on a DST transition", () => {
    expect(
      isoBounds(periodBounds({ kind: "preset", unit: "day" }, now, zone)),
    ).toStrictEqual(["2026-03-28T22:00:00.000Z", "2026-03-29T21:00:00.000Z"]);
  });

  it("uses Monday as the start of the week and steps through complete weeks", () => {
    const current = { kind: "preset", unit: "week" } as const;
    const previous = stepPeriod(current, -1, now, zone);
    expect(isoBounds(periodBounds(previous, now, zone))).toStrictEqual([
      "2026-03-15T22:00:00.000Z",
      "2026-03-22T22:00:00.000Z",
    ]);
    expect(rangeLabel(previous, now, zone)).toBe("Last week");
  });

  it("uses Sunday when configured and falls back for an invalid weekday", () => {
    const current = { kind: "preset", unit: "week" } as const;
    const sunday = weekStart(0);
    expect(isoBounds(periodBounds(current, now, zone, sunday))).toStrictEqual([
      "2026-03-28T22:00:00.000Z",
      "2026-04-04T21:00:00.000Z",
    ]);
    expect(
      rangeLabel(stepPeriod(current, -1, now, zone, sunday), now, zone, sunday),
    ).toBe("Last week");
    expect(weekStart(7)).toBe(1);
  });

  it("formats calendar labels in the configured locale", () => {
    const period = {
      kind: "custom",
      from: "2026-03-29",
      to: "2026-03-29",
    } as const;
    expect(rangeLabel(period, now, zone, 1, dateLocale("en-GB"))).toBe(
      "29 Mar 2026",
    );
    expect(dateLocale("default")).toBeUndefined();
    expect(dateLocale("invalid_locale")).toBeUndefined();
  });

  it("accepts a calendar range, with an exclusive upper boundary", () => {
    const period = readPeriod(
      { period: "custom", from: "2026-03-28", to: "2026-03-29" },
      zone,
    );
    expect(isoBounds(periodBounds(period, now, zone))).toStrictEqual([
      "2026-03-27T22:00:00.000Z",
      "2026-03-29T21:00:00.000Z",
    ]);
    expect(rangeLabel(period, now, zone)).toBe("Mar 28 – Mar 29, 2026");
  });

  it("falls back to the last 30 days for invalid calendar dates", () => {
    expect(
      readPeriod(
        { period: "custom", from: "2026-02-31", to: "2026-03-01" },
        zone,
      ),
    ).toStrictEqual({ kind: "rolling", span: "30d" });
  });

  it("lets all time include the oldest listen without an explicit boundary", () => {
    expect(periodBounds({ kind: "all" }, now, zone)).toBeUndefined();
  });
});

describe("rolling windows", () => {
  // The listener's zone differs from the runtime's, as in a browser
  // abroad, so nothing may depend on the process time zone.
  const processZone = process.env.TZ;
  beforeAll(() => {
    process.env.TZ = "America/Los_Angeles";
  });
  afterAll(() => {
    process.env.TZ = processZone;
  });

  // 9 December 2026, 12:34 in Helsinki.
  const noon = new Date("2026-12-09T10:34:00Z");
  const live = (span: Span): SteppablePeriod => ({ kind: "rolling", span });
  const range = (period: Period, at = noon, tz = zone) =>
    isoBounds(periodBounds(period, at, tz));

  it("counts the last 30 and 7 days in whole days including today", () => {
    expect(range(live("30d"))).toStrictEqual([
      "2026-11-09T22:00:00.000Z",
      "2026-12-09T22:00:00.000Z",
    ]);
    expect(range(live("7d"))).toStrictEqual([
      "2026-12-02T22:00:00.000Z",
      "2026-12-09T22:00:00.000Z",
    ]);
    expect(rangeLabel(live("30d"), noon, zone)).toBe("Last 30 days");
    expect(isLive(live("30d"), noon, zone)).toBe(true);
  });

  it("uses the listener's time zone rather than the runtime's", () => {
    // Already 23:34 on the 9th in Auckland, still the 9th in Los Angeles.
    expect(range(live("7d"), noon, "Pacific/Auckland")).toStrictEqual([
      "2026-12-02T11:00:00.000Z",
      "2026-12-09T11:00:00.000Z",
    ]);
    // 00:34 on the 10th on Kiritimati, while it is still the 9th elsewhere.
    expect(range(live("24h"), noon, "Pacific/Kiritimati")).toStrictEqual([
      "2026-12-08T11:00:00.000Z",
      "2026-12-09T11:00:00.000Z",
    ]);
    expect(
      rangeLabel(
        stepPeriod(live("7d"), -1, noon, "Pacific/Kiritimati"),
        noon,
        "Pacific/Kiritimati",
        1,
        "en-US",
      ),
    ).toBe("Nov 27 – Dec 3");
  });

  it("keeps whole days and 24 real hours across DST changes", () => {
    // Clocks in Helsinki go forward on 29 March 2026.
    const spring = new Date("2026-03-30T09:00:00Z");
    expect(range(live("7d"), spring)).toStrictEqual([
      "2026-03-23T22:00:00.000Z",
      "2026-03-30T21:00:00.000Z",
    ]);
    const sunday = new Date("2026-03-29T10:30:00Z");
    const hours = periodBounds(live("24h"), sunday, zone)!;
    expect(isoBounds(hours)).toStrictEqual([
      "2026-03-28T11:00:00.000Z",
      "2026-03-29T11:00:00.000Z",
    ]);
    const points = windowHours(hours.start, hours.end, zone, []);
    expect(points).toHaveLength(24);
    expect(points[0].date).toBe("2026-03-28T13:00");
    // 24 real hours end with 13:00 local, as 03:00 never happened.
    expect(points.at(-1)!.date).toBe("2026-03-29T13:00");
    expect(points.map((point) => point.date)).not.toContain("2026-03-29T03:00");

    // And back on 25 October, when 03:00 happens twice.
    const autumn = new Date("2026-10-25T10:30:00Z");
    const back = periodBounds(live("24h"), autumn, zone)!;
    const merged = windowHours(back.start, back.end, zone, [
      { weekday: 7, hour: 3, total: { listens: 2n, durationMs: 1n } },
    ] as never);
    expect(merged).toHaveLength(23);
    expect(
      merged.filter((point) => point.date === "2026-10-25T03:00"),
    ).toStrictEqual([
      { date: "2026-10-25T03:00", listens: 2n, durationMs: 1n },
    ]);
  });

  it("takes 24 whole hours ending with the current one, in hourly points", () => {
    const hours = periodBounds(live("24h"), noon, zone)!;
    expect(isoBounds(hours)).toStrictEqual([
      "2026-12-08T11:00:00.000Z",
      "2026-12-09T11:00:00.000Z",
    ]);
    const points = windowHours(hours.start, hours.end, zone, [
      // Tuesday 8 December at 13:00 and Wednesday 9 December at 12:00.
      { weekday: 2, hour: 13, total: { listens: 1n, durationMs: 60_000n } },
      { weekday: 3, hour: 12, total: { listens: 2n, durationMs: 90_000n } },
      // Earlier on Tuesday, outside the window.
      { weekday: 2, hour: 9, total: { listens: 9n, durationMs: 9n } },
    ] as never);
    expect(points).toHaveLength(24);
    expect(points[0]).toStrictEqual({
      date: "2026-12-08T13:00",
      listens: 1n,
      durationMs: 60_000n,
    });
    expect(points.at(-1)).toStrictEqual({
      date: "2026-12-09T12:00",
      listens: 2n,
      durationMs: 90_000n,
    });
    expect(points.reduce((sum, point) => sum + point.listens, 0n)).toBe(3n);

    const earlier = stepPeriod(live("24h"), -1, noon, zone);
    expect(earlier).toStrictEqual({
      kind: "rolling",
      span: "24h",
      anchor: "2026-12-08T12",
    });
    expect(rangeLabel(earlier, noon, zone, 1, "en-US")).toBe(
      "Dec 7, 1:00 PM – Dec 8, 1:00 PM",
    );
  });

  it("counts the last 12 months in whole months including this one", () => {
    expect(range(live("12m"))).toStrictEqual([
      "2025-12-31T22:00:00.000Z",
      "2026-12-31T22:00:00.000Z",
    ]);
    const earlier = stepPeriod(live("12m"), -1, noon, zone);
    expect(earlier).toStrictEqual({
      kind: "rolling",
      span: "12m",
      anchor: "2025-12-31",
    });
    expect(rangeLabel(earlier, noon, zone, 1, "en-US")).toBe(
      "Jan 2025 – Dec 2025",
    );
    // On a leap day the window still starts on the first of a month.
    const leap = new Date("2028-02-29T12:00:00Z");
    expect(range(live("12m"), leap)).toStrictEqual([
      "2027-02-28T22:00:00.000Z",
      "2028-02-29T22:00:00.000Z",
    ]);
    expect(stepPeriod(live("12m"), -1, leap, zone)).toStrictEqual({
      kind: "rolling",
      span: "12m",
      anchor: "2027-02-28",
    });
  });

  it("steps by the window length and returns to the live window", () => {
    const earlier = stepPeriod(live("30d"), -1, noon, zone);
    expect(earlier).toStrictEqual({
      kind: "rolling",
      span: "30d",
      anchor: "2026-11-09",
    });
    expect(range(earlier)).toStrictEqual([
      "2026-10-10T21:00:00.000Z",
      "2026-11-09T22:00:00.000Z",
    ]);
    expect(rangeLabel(earlier, noon, zone, 1, "en-US")).toBe("Oct 11 – Nov 9");
    expect(isLive(earlier, noon, zone)).toBe(false);
    expect(stepPeriod(earlier, 1, noon, zone)).toStrictEqual(live("30d"));

    // Across February and back into the previous year.
    const march = new Date("2027-03-15T12:00:00Z");
    const labels = [];
    let period = live("30d");
    for (let step = 0; step < 4; step++) {
      period = stepPeriod(period, -1, march, zone);
      labels.push(rangeLabel(period, march, zone, 1, "en-US"));
    }
    expect(labels).toStrictEqual([
      "Jan 15 – Feb 13",
      "Dec 16, 2026 – Jan 14",
      "Nov 16 – Dec 15, 2026",
      "Oct 17 – Nov 15, 2026",
    ]);
    expect(
      range(stepPeriod(live("30d"), -1, march, zone), march),
    ).toStrictEqual(["2027-01-14T22:00:00.000Z", "2027-02-13T22:00:00.000Z"]);
    expect(stepLabel(live("30d"), -1)).toBe("Previous 30 days");
    expect(stepLabel(live("24h"), 1)).toBe("Next 24 hours");
    expect(stepLabel({ kind: "preset", unit: "month" }, -1)).toBe(
      "Previous month",
    );
  });

  it("compares with the window of the same length just before", () => {
    expect(isoBounds(previousBounds(live("30d"), noon, zone))).toStrictEqual([
      "2026-10-10T21:00:00.000Z",
      "2026-11-09T22:00:00.000Z",
    ]);
    expect(isoBounds(previousBounds(live("24h"), noon, zone))).toStrictEqual([
      "2026-12-07T11:00:00.000Z",
      "2026-12-08T11:00:00.000Z",
    ]);
    expect(isoBounds(previousBounds(live("12m"), noon, zone))).toStrictEqual([
      "2024-12-31T22:00:00.000Z",
      "2025-12-31T22:00:00.000Z",
    ]);
  });

  it("reads short URLs and keeps the older calendar ones working", () => {
    expect(readPeriod({}, zone)).toStrictEqual(live("30d"));
    expect(readPeriod({ period: "7d" }, zone)).toStrictEqual({
      kind: "rolling",
      span: "7d",
      anchor: undefined,
    });
    expect(readPeriod({ period: "30d", at: "2026-11-09" }, zone)).toStrictEqual(
      { kind: "rolling", span: "30d", anchor: "2026-11-09" },
    );
    expect(readPeriod({ period: "24h", at: "2026-12-08T12" }, zone).kind).toBe(
      "rolling",
    );
    // A day is not an hour, and DST skips 03:00 on 29 March.
    expect(readPeriod({ period: "24h", at: "2026-12-08" }, zone)).toStrictEqual(
      { kind: "rolling", span: "24h", anchor: undefined },
    );
    expect(
      readPeriod({ period: "24h", at: "2026-03-29T03" }, zone),
    ).toStrictEqual({ kind: "rolling", span: "24h", anchor: undefined });
    // A window in the future is the live one.
    const future = readPeriod({ period: "7d", at: "2027-01-01" }, zone);
    expect(isLive(future, noon, zone)).toBe(true);
    expect(rangeLabel(future, noon, zone)).toBe("Last 7 days");

    expect(
      readPeriod({ period: "month", at: "2026-11-05" }, zone),
    ).toStrictEqual({ kind: "preset", unit: "month", anchor: "2026-11-05" });
    expect(readPeriod({ period: "day" }, zone)).toStrictEqual({
      kind: "preset",
      unit: "day",
      anchor: undefined,
    });
    expect(readPeriod({ period: "all" }, zone)).toStrictEqual({ kind: "all" });

    for (const period of [
      live("24h"),
      { kind: "rolling", span: "30d", anchor: "2026-11-09" },
      { kind: "preset", unit: "year", anchor: "2025-01-01" },
      { kind: "custom", from: "2026-01-02", to: "2026-01-03" },
      { kind: "all" },
    ] satisfies Period[]) {
      const query = Object.fromEntries(
        Object.entries(periodQuery(period)).filter(([, v]) => v !== undefined),
      );
      expect(readPeriod(query, zone)).toMatchObject(period);
    }
  });

  it("maps saved calendar defaults onto windows", () => {
    expect(preferredSpan("day")).toBe("30d");
    expect(preferredSpan("week")).toBe("7d");
    expect(preferredSpan("month")).toBe("30d");
    expect(preferredSpan("year")).toBe("12m");
    expect(preferredSpan("24h")).toBe("24h");
    expect(preferredSpan("all")).toBe("all");
    expect(preferredSpan(undefined)).toBe("30d");
  });
});

describe("history rows", () => {
  it("keeps a selection of listen IDs when a selected row opens the context menu", () => {
    const ids = ["4", "3", "2", "1"];
    const range = selectListen(ids, ["4"], "2", "range");
    expect(range).toStrictEqual(["4", "3", "2"]);
    expect(selectListen(ids, range, "3", "context")).toStrictEqual(range);
    expect(selectListen(ids, range, "1", "context")).toStrictEqual(["1"]);
  });

  it("formats playback duration using the existing units", () => {
    expect(duration(3_665_000)).toBe("1h 1m 5s");
    expect(duration(0)).toBe("0s");
  });
});
