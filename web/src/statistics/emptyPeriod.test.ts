import { describe, expect, it } from "vitest";

import { emptyPeriod } from "./emptyPeriod";

const zone = "Europe/Helsinki";
// Monday 16 March 2026, 00:20 in Helsinki: just after midnight.
const now = new Date("2026-03-15T22:20:00Z");
const clock = { now, zone, weekStartsOn: 1 as const, locale: "en-US" };
const summary = (result: ReturnType<typeof emptyPeriod>) => ({
  title: result.title,
  inProgress: result.inProgress,
  actions: result.actions.map(({ label, period }) => [label, period]),
});
const labels = (result: ReturnType<typeof emptyPeriod>) =>
  result.actions.map(({ label }) => label);

describe("empty period wording", () => {
  it("names today in the viewer's timezone and offers the last 24 hours", () => {
    // In UTC it is still Sunday, so the Helsinki day must decide.
    const result = emptyPeriod({ kind: "preset", unit: "day" }, clock);
    expect(summary(result)).toStrictEqual({
      title: "Nothing played today yet",
      inProgress: true,
      actions: [
        // Just after midnight, the last 24 hours still include last night.
        ["Show the last 24 hours", { kind: "rolling", span: "24h" }],
        [
          "Show yesterday",
          { kind: "preset", unit: "day", anchor: "2026-03-15" },
        ],
      ],
    });
    expect(result.detail).toBeDefined();
  });

  it("skips live windows that reach no further back than the period", () => {
    // 23:30: the last 24 hours are exactly today.
    const late = { ...clock, now: new Date("2026-03-16T21:30:00Z") };
    expect(
      emptyPeriod({ kind: "preset", unit: "day" }, late).actions[0],
    ).toStrictEqual({
      label: "Show the last 7 days",
      period: { kind: "rolling", span: "7d" },
    });
    // On the 31st, the last 30 days start after the month does.
    const monthEnd = { ...clock, now: new Date("2026-03-31T10:00:00Z") };
    expect(
      emptyPeriod({ kind: "preset", unit: "month" }, monthEnd).actions[0],
    ).toStrictEqual({
      label: "Show the last 12 months",
      period: { kind: "rolling", span: "12m" },
    });
    // In December, the last 12 months are this year.
    const december = { ...clock, now: new Date("2026-12-09T10:00:00Z") };
    expect(
      emptyPeriod({ kind: "preset", unit: "year" }, december).actions[0],
    ).toStrictEqual({ label: "Show all time", period: { kind: "all" } });
  });

  it("names yesterday and earlier days", () => {
    expect(
      summary(
        emptyPeriod(
          { kind: "preset", unit: "day", anchor: "2026-03-15" },
          clock,
        ),
      ),
    ).toStrictEqual({
      title: "Nothing played yesterday",
      inProgress: false,
      actions: [
        [
          "Show last week",
          { kind: "preset", unit: "week", anchor: "2026-03-15" },
        ],
        [
          "Show Sat, Mar 14",
          { kind: "preset", unit: "day", anchor: "2026-03-14" },
        ],
      ],
    });
    expect(
      emptyPeriod({ kind: "preset", unit: "day", anchor: "2025-12-24" }, clock)
        .title,
    ).toBe("No plays on Wednesday, December 24, 2025");
  });

  it("names weeks", () => {
    const current = emptyPeriod({ kind: "preset", unit: "week" }, clock);
    expect(current.title).toBe("Nothing played this week yet");
    // The week began at midnight, so the last 24 hours reach further back.
    expect(labels(current)).toStrictEqual([
      "Show the last 24 hours",
      "Show last week",
    ]);
    const last = emptyPeriod(
      { kind: "preset", unit: "week", anchor: "2026-03-10" },
      clock,
    );
    expect(last.title).toBe("No plays last week");
    expect(labels(last)).toStrictEqual([
      "Show this month",
      "Show the week of Mar 2",
    ]);
    expect(
      emptyPeriod({ kind: "preset", unit: "week", anchor: "2026-02-04" }, clock)
        .title,
    ).toBe("No plays in the week of February 2");
  });

  it("names a past month with its year", () => {
    const result = emptyPeriod(
      { kind: "preset", unit: "month", anchor: "2026-01-20" },
      clock,
    );
    expect(summary(result)).toStrictEqual({
      title: "No plays in January 2026",
      inProgress: false,
      actions: [
        [
          "Show this year",
          { kind: "preset", unit: "year", anchor: "2026-01-01" },
        ],
        [
          "Show December 2025",
          { kind: "preset", unit: "month", anchor: "2025-12-01" },
        ],
      ],
    });
    expect(result.detail).toBeUndefined();
    expect(
      emptyPeriod(
        { kind: "preset", unit: "month", anchor: "2026-02-03" },
        clock,
      ).actions[1].label,
    ).toBe("Show January");
  });

  it("names the current month and offers last month", () => {
    expect(
      summary(emptyPeriod({ kind: "preset", unit: "month" }, clock)),
    ).toStrictEqual({
      title: "Nothing played this month yet",
      inProgress: true,
      actions: [
        ["Show the last 30 days", { kind: "rolling", span: "30d" }],
        [
          "Show last month",
          { kind: "preset", unit: "month", anchor: "2026-02-01" },
        ],
      ],
    });
  });

  it("names years and falls back to all time as the widest window", () => {
    expect(
      summary(emptyPeriod({ kind: "preset", unit: "year" }, clock)),
    ).toStrictEqual({
      title: "Nothing played this year yet",
      inProgress: true,
      actions: [
        ["Show the last 12 months", { kind: "rolling", span: "12m" }],
        ["Show 2025", { kind: "preset", unit: "year", anchor: "2025-01-01" }],
      ],
    });
    const past = emptyPeriod(
      { kind: "preset", unit: "year", anchor: "2024-06-01" },
      clock,
    );
    expect(past.title).toBe("No plays in 2024");
    expect(past.actions[0]).toStrictEqual({
      label: "Show all time",
      period: { kind: "all" },
    });
  });

  it("names custom ranges and offers the same length before", () => {
    expect(
      summary(
        emptyPeriod(
          { kind: "custom", from: "2026-03-02", to: "2026-03-08" },
          clock,
        ),
      ),
    ).toStrictEqual({
      title: "No plays between Mar 2 and Mar 8",
      inProgress: false,
      actions: [
        ["Show all time", { kind: "all" }],
        [
          "Show the 7 days before",
          { kind: "custom", from: "2026-02-23", to: "2026-03-01" },
        ],
      ],
    });
    expect(
      emptyPeriod(
        { kind: "custom", from: "2025-12-30", to: "2025-12-30" },
        clock,
      ).title,
    ).toBe("No plays on Tuesday, December 30, 2025");
    expect(
      emptyPeriod(
        { kind: "custom", from: "2025-12-30", to: "2026-01-02" },
        clock,
      ).title,
    ).toBe("No plays between Dec 30, 2025 and Jan 2, 2026");
  });

  it("names a custom range that runs through today", () => {
    const result = emptyPeriod(
      { kind: "custom", from: "2026-03-16", to: "2026-03-16" },
      clock,
    );
    expect(result.title).toBe("No plays on Monday, March 16 yet");
    expect(result.actions[0].label).toBe("Show the last 24 hours");
    expect(result.actions[1]).toStrictEqual({
      label: "Show the day before",
      period: { kind: "custom", from: "2026-03-15", to: "2026-03-15" },
    });
  });

  it("names live rolling windows and widens to the next window", () => {
    const day = emptyPeriod({ kind: "rolling", span: "24h" }, clock);
    expect(summary(day)).toStrictEqual({
      title: "Nothing played in the last 24 hours",
      inProgress: true,
      actions: [
        ["Show the last 7 days", { kind: "rolling", span: "7d" }],
        [
          "Show the previous 24 hours",
          { kind: "rolling", span: "24h", anchor: "2026-03-15T00" },
        ],
      ],
    });
    expect(day.detail).toBeDefined();
    expect(
      labels(emptyPeriod({ kind: "rolling", span: "7d" }, clock)),
    ).toStrictEqual(["Show the last 30 days", "Show the previous 7 days"]);
    expect(emptyPeriod({ kind: "rolling", span: "30d" }, clock)).toMatchObject({
      title: "Nothing played in the last 30 days",
      actions: [
        {
          label: "Show the last 12 months",
          period: { kind: "rolling", span: "12m" },
        },
        {
          label: "Show the previous 30 days",
          period: { kind: "rolling", span: "30d", anchor: "2026-02-14" },
        },
      ],
    });
    expect(
      emptyPeriod({ kind: "rolling", span: "12m" }, clock).actions[0],
    ).toStrictEqual({ label: "Show all time", period: { kind: "all" } });
  });

  it("names a stepped-back window by its dates", () => {
    const result = emptyPeriod(
      { kind: "rolling", span: "30d", anchor: "2026-02-14" },
      clock,
    );
    expect(summary(result)).toStrictEqual({
      title: "No plays between Jan 16 and Feb 14",
      inProgress: false,
      actions: [
        [
          "Show the 12 months to Feb 2026",
          { kind: "rolling", span: "12m", anchor: "2026-02-14" },
        ],
        [
          "Show the previous 30 days",
          { kind: "rolling", span: "30d", anchor: "2026-01-15" },
        ],
      ],
    });
    expect(result.detail).toBeUndefined();
    expect(
      labels(
        emptyPeriod(
          { kind: "rolling", span: "7d", anchor: "2026-03-01" },
          clock,
        ),
      ),
    ).toStrictEqual(["Show the 30 days to Mar 1", "Show the previous 7 days"]);
    expect(
      emptyPeriod({ kind: "rolling", span: "7d", anchor: "2025-12-31" }, clock)
        .title,
    ).toBe("No plays between Dec 25 and Dec 31, 2025");
    expect(
      emptyPeriod(
        { kind: "rolling", span: "12m", anchor: "2025-02-10" },
        clock,
      ),
    ).toMatchObject({
      title: "No plays between Mar 2024 and Feb 2025",
      actions: [
        { label: "Show all time" },
        { label: "Show the previous 12 months" },
      ],
    });
  });

  it("names a stepped-back day by its hours", () => {
    const result = emptyPeriod(
      { kind: "rolling", span: "24h", anchor: "2026-03-15T00" },
      clock,
    );
    expect(result.title).toBe(
      "No plays between Mar 14, 1:00 AM and Mar 15, 1:00 AM",
    );
    expect(result.actions[0]).toStrictEqual({
      label: "Show the 7 days to Mar 15",
      period: { kind: "rolling", span: "7d", anchor: "2026-03-15" },
    });
  });

  it("has nothing wider than all time", () => {
    expect(summary(emptyPeriod({ kind: "all" }, clock))).toStrictEqual({
      title: "Nothing played yet",
      inProgress: true,
      actions: [],
    });
  });
});
