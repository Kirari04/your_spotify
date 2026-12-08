import { describe, expect, it } from "vitest";

import { duration, selectListen } from "./listens";
import { periodBounds, rangeLabel, readPeriod, stepPeriod } from "./period";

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

  it("falls back to today for invalid calendar dates", () => {
    expect(
      readPeriod(
        { period: "custom", from: "2026-02-31", to: "2026-03-01" },
        zone,
      ),
    ).toStrictEqual({ kind: "preset", unit: "day", anchor: undefined });
  });

  it("lets all time include the oldest listen without an explicit boundary", () => {
    expect(periodBounds({ kind: "all" }, now, zone)).toBeUndefined();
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
