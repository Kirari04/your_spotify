import { CalendarDate, parseDate } from "@internationalized/date";
import { describe, expect, it } from "vitest";

import { periodQuery } from "../statistics/model";
import {
  calendarDay,
  clampRange,
  customPeriod,
  dayCount,
  firstDay,
  firstVisibleMonth,
  initialRange,
  isCompleteRange,
  pickerLocale,
  rangePresets,
  samePeriod,
  todayIn,
} from "./dateRange";
import { periodBounds, rangeLabel, readPeriod } from "./period";

const zone = "Europe/Helsinki";
// 23:30 in Helsinki is still the 9th in UTC.
const now = new Date("2026-12-09T21:30:00Z");
const day = (value: string) => parseDate(value);
const text = (range?: { start: CalendarDate; end: CalendarDate }) =>
  range && [range.start.toString(), range.end.toString()];

describe("date range picker", () => {
  it("takes today from the listening time zone", () => {
    expect(todayIn(now, zone).toString()).toBe("2026-12-09");
    expect(todayIn(new Date("2026-12-09T22:30:00Z"), zone).toString()).toBe(
      "2026-12-10",
    );
    expect(todayIn(new Date("2026-12-09T22:30:00Z"), "UTC").toString()).toBe(
      "2026-12-09",
    );
  });

  it("parses only real days", () => {
    expect(calendarDay("2026-02-28")?.toString()).toBe("2026-02-28");
    expect(calendarDay("2026-02-30")).toBeUndefined();
    expect(calendarDay("26-2-3")).toBeUndefined();
    expect(calendarDay("")).toBeUndefined();
  });

  it("orders the days and keeps them out of the future", () => {
    const today = day("2026-12-09");
    expect(
      text(
        clampRange({ start: day("2026-12-20"), end: day("2026-12-01") }, today),
      ),
    ).toStrictEqual(["2026-12-01", "2026-12-09"]);
    expect(
      text(
        clampRange({ start: day("2027-01-02"), end: day("2027-01-05") }, today),
      ),
    ).toStrictEqual(["2026-12-09", "2026-12-09"]);
    expect(
      text(
        clampRange({ start: new CalendarDate(900, 1, 1), end: today }, today),
      ),
    ).toStrictEqual([firstDay.toString(), "2026-12-09"]);
  });

  it("opens on the days the current period has covered so far", () => {
    expect(
      text(initialRange({ kind: "preset", unit: "month" }, now, zone, 1)),
    ).toStrictEqual(["2026-12-01", "2026-12-09"]);
    expect(
      text(initialRange({ kind: "preset", unit: "week" }, now, zone, 0)),
    ).toStrictEqual(["2026-12-06", "2026-12-09"]);
    expect(
      text(
        initialRange(
          { kind: "preset", unit: "year", anchor: "2025-04-02" },
          now,
          zone,
          1,
        ),
      ),
    ).toStrictEqual(["2025-01-01", "2025-12-31"]);
    expect(
      text(
        initialRange(
          { kind: "custom", from: "2026-10-03", to: "2026-11-05" },
          now,
          zone,
          1,
        ),
      ),
    ).toStrictEqual(["2026-10-03", "2026-11-05"]);
    expect(initialRange({ kind: "all" }, now, zone, 1)).toBeUndefined();
  });

  it("shows the selection without opening on future months", () => {
    const today = day("2026-12-09");
    const month = (
      range: { start: string; end: string } | undefined,
      n: number,
    ) =>
      firstVisibleMonth(
        range && { start: day(range.start), end: day(range.end) },
        today,
        n,
      ).toString();
    // Both ends fit: start on the left.
    expect(month({ start: "2026-10-03", end: "2026-11-05" }, 2)).toBe(
      "2026-10-01",
    );
    // A one-month range keeps today's month beside it.
    expect(month({ start: "2026-11-01", end: "2026-11-30" }, 2)).toBe(
      "2026-11-01",
    );
    // The current month sits on the right instead of next month.
    expect(month({ start: "2026-12-01", end: "2026-12-09" }, 2)).toBe(
      "2026-11-01",
    );
    // A long range shows where it ends.
    expect(month({ start: "2025-01-01", end: "2025-12-31" }, 2)).toBe(
      "2025-11-01",
    );
    expect(month({ start: "2025-01-01", end: "2025-12-31" }, 1)).toBe(
      "2025-12-01",
    );
    expect(month(undefined, 2)).toBe("2026-11-01");
    expect(month(undefined, 1)).toBe("2026-12-01");
    expect(
      firstVisibleMonth({ start: day("2026-03-04") }, today, 2).toString(),
    ).toBe("2026-03-01");
  });

  it("only applies a complete range that ends by today", () => {
    const today = day("2026-12-09");
    expect(isCompleteRange({ start: day("2026-12-01") }, today)).toBe(false);
    expect(isCompleteRange(null, today)).toBe(false);
    expect(
      isCompleteRange(
        { start: day("2026-12-05"), end: day("2026-12-01") },
        today,
      ),
    ).toBe(false);
    expect(
      isCompleteRange(
        { start: day("2026-12-01"), end: day("2026-12-10") },
        today,
      ),
    ).toBe(false);
    expect(
      isCompleteRange(
        { start: day("2026-12-01"), end: day("2026-12-09") },
        today,
      ),
    ).toBe(true);
    expect(dayCount({ start: day("2026-12-01"), end: day("2026-12-09") })).toBe(
      9,
    );
    expect(dayCount({ start: day("2026-03-29"), end: day("2026-03-29") })).toBe(
      1,
    );
  });

  it("keeps the custom period URL format", () => {
    const period = customPeriod({
      start: day("2026-10-03"),
      end: day("2026-11-05"),
    });
    const query = periodQuery(period);
    expect(query).toStrictEqual({
      period: "custom",
      from: "2026-10-03",
      to: "2026-11-05",
    });
    expect(readPeriod(query, zone)).toStrictEqual(period);
    expect(rangeLabel(period, now, zone, 1, "en-US")).toBe(
      "Oct 3 – Nov 5, 2026",
    );
  });

  it("offers calendar periods and a window the buttons do not", () => {
    const presets = rangePresets(todayIn(now, zone));
    expect(presets.map((preset) => preset.label)).toStrictEqual([
      "Last 90 days",
      "This month",
      "Last month",
      "This year",
      "Last year",
    ]);
    const labels = presets.map((preset) =>
      rangeLabel(preset.period, now, zone, 1, "en-US"),
    );
    expect(labels).toStrictEqual([
      "Sep 11 – Dec 9, 2026",
      "This month",
      "November",
      "This year",
      "2025",
    ]);
    const days = presets.map((preset) => {
      const bounds = periodBounds(preset.period, now, zone)!;
      return Math.round(
        (bounds.end.getTime() - bounds.start.getTime()) / 86_400_000,
      );
    });
    expect(days).toStrictEqual([90, 31, 30, 365, 365]);
  });

  it("handles month ends and leap days in presets", () => {
    const [window, , month, , year] = rangePresets(day("2028-03-31"));
    expect(month.period).toStrictEqual({
      kind: "preset",
      unit: "month",
      anchor: "2028-02-01",
    });
    expect(year.period).toStrictEqual({
      kind: "preset",
      unit: "year",
      anchor: "2027-01-01",
    });
    expect(window.period).toStrictEqual({
      kind: "custom",
      from: "2028-01-02",
      to: "2028-03-31",
    });
    const [leap] = rangePresets(day("2028-02-29"));
    expect(leap.period).toStrictEqual({
      kind: "custom",
      from: "2027-12-02",
      to: "2028-02-29",
    });
  });

  it("recognises a shortcut by the days it covers", () => {
    const [, , lastMonth] = rangePresets(todayIn(now, zone));
    expect(
      samePeriod(
        lastMonth.period,
        { kind: "preset", unit: "month", anchor: "2026-11-17" },
        now,
        zone,
        1,
      ),
    ).toBe(true);
    expect(
      samePeriod(
        lastMonth.period,
        { kind: "custom", from: "2026-11-01", to: "2026-11-30" },
        now,
        zone,
        1,
      ),
    ).toBe(true);
    expect(
      samePeriod(
        lastMonth.period,
        { kind: "preset", unit: "month" },
        now,
        zone,
        1,
      ),
    ).toBe(false);
    expect(samePeriod({ kind: "all" }, { kind: "all" }, now, zone, 1)).toBe(
      true,
    );
    expect(samePeriod(lastMonth.period, { kind: "all" }, now, zone, 1)).toBe(
      false,
    );
  });

  it("formats with the browser locale unless the user picked one", () => {
    expect(pickerLocale("de-DE")).toBe("de-DE");
    expect(pickerLocale()).toBe(
      new Intl.DateTimeFormat().resolvedOptions().locale,
    );
  });
});
