import { findDives, findPhases, listeningOf } from "../../../apps/server/src/database/queries/hooks";
import { findEras } from "../../../apps/server/src/database/queries/story";
import fixture from "./legacy-parity.json";

const day = (offset) => new Date(Date.UTC(2024, 0, 1 + offset)).toISOString().slice(0, 10);
const on = ([offset, plays]) => ({ day: day(offset), plays });

for (const row of fixture.eras) {
  test(`eras/${row.name}`, () => {
    const months = row.months.map((_, i) => `2024-${String(i + 1).padStart(2, "0")}`);
    const counts = row.months.map(([, a, b]) =>
      new Map([["a", a], ["b", b]].filter(([, plays]) => plays > 0)),
    );
    const actual = findEras(months, counts, row.months.map(([total]) => total), row.minShare);
    expect(actual.map((e) => [e.key, e.from, e.to, e.plays, e.total])).toStrictEqual(row.expected);
  });
}

for (const row of fixture.phases) {
  test(`phases/${row.name}`, () => {
    const days = row.days.map(on);
    const today = day(row.today);
    const all = Array.from({ length: Math.floor((row.today - row.allStart) / 7) + 1 },
      (_, i) => on([row.allStart + i * 7, row.allWeekly]));
    const phases = row.allWeekly
      ? findDives(days, listeningOf(all, today), today, row.weekStart)
      : findPhases(days, today, row.weekStart);
    expect(phases.firstWeek).toBe(day(row.firstWeek));
    expect(phases.knownDays).toBe(row.knownDays);
    expect(phases.yearLater).toBe(row.yearLater);
    expect(phases.phases.map((p) => [p.kind, p.start, p.weeks, p.plays, p.ongoing, p.breakDays]))
      .toStrictEqual(row.expected.map(([kind, start, ...fields]) => [kind, day(start), ...fields]));
    if (row.firstShape) expect(phases.phases[0].shape).toStrictEqual(row.firstShape);
  });
}
