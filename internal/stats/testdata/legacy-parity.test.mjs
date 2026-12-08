import {
  medianYear,
  musicalAge,
} from "../../../apps/client/src/services/taste";
import { periodDays } from "../../../apps/server/src/database/queries/hooks";
import {
  computeStreaks,
  mergeDaysIntoWeeks,
  topOfPeriod,
  topOfSteps,
} from "../../../apps/server/src/database/queries/insights";
import { longestSessions } from "../../../apps/server/src/database/queries/sessions";
import { dayIn, pad } from "../../../apps/server/src/tools/date";
import fixture from "./legacy-parity.json";

const minute = 60_000;

for (const row of fixture.sessions) {
  test(`sessions/${row.name}`, () => {
    const plays = row.playsMinutes.map(([at, duration]) => ({
      played_at: new Date(at * minute),
      durationMs: duration * minute,
    }));
    const actual = longestSessions(plays, row.gapMinutes * minute, row.limit);
    expect(
      actual.map(({ plays, sessionLength }) => [
        plays[0].played_at.getTime() / minute,
        sessionLength / minute,
        plays.length,
      ]),
    ).toStrictEqual(row.expected);
  });
}

for (const row of fixture.localDays) {
  test(`local-day/${row.zone}/${row.day}`, () => {
    expect(dayIn(row.zone)(new Date(row.at))).toBe(row.day);
  });
}

for (const row of fixture.periodDays) {
  test(`period-days/${row.start}`, () => {
    expect(
      periodDays(new Date(row.start), new Date(row.end), row.zone),
    ).toStrictEqual(row.expected);
  });
}

for (const row of fixture.streaks) {
  test(`streaks/${row.name}`, () => {
    expect(computeStreaks(row.days, row.asOf)).toStrictEqual({
      current: row.current,
      longest: row.longest,
    });
  });
}

function toStep({ day, artists }) {
  const [year, month, date] = day.split("-").map(Number);
  const items = Object.entries(artists).map(([id, plays]) => ({ id, plays }));
  return {
    _id: { year, month, day: date },
    plays: items.reduce((sum, item) => sum + item.plays, 0),
    artists: items,
  };
}

for (const row of fixture.weeks) {
  test(`weeks/${row.name}`, () => {
    const weeks = mergeDaysIntoWeeks(row.days.map(toStep), row.weekStartsOn);
    expect(
      weeks.map(({ _id, plays, artists }) => ({
        day: `${_id.year}-${pad(_id.month)}-${pad(_id.day)}`,
        plays,
        artists: Object.fromEntries(
          artists.map(({ id, plays }) => [id, plays]),
        ),
      })),
    ).toStrictEqual(
      row.expected.map((step) => ({ ...step, plays: toStep(step).plays })),
    );
  });
}

for (const row of fixture.artistRanks) {
  test(`artist-ranks/${row.name}`, () => {
    const steps = row.steps.map(toStep);
    expect(topOfSteps(steps, row.limit)).toStrictEqual(row.expectedSteps);
    expect(topOfPeriod(steps, row.limit)).toStrictEqual(row.expectedPeriod);
  });
}

for (const row of fixture.taste) {
  test(`taste/${row.name}`, () => {
    const median = medianYear(row.years);
    expect(median ?? null).toBe(row.median);
    if (median !== undefined) {
      expect(musicalAge(median, row.asOfYear)).toBe(row.musicalAge);
    }
  });
}
