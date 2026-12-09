import { TZDate } from "@date-fns/tz";
import { addDays, differenceInCalendarDays, type Day } from "date-fns";
import { computed, type Ref } from "vue";

import {
  dayOf,
  isLive,
  periodBounds,
  rollingWindow,
  stepLabel,
  stepPeriod,
  windows,
  type Period,
  type Span,
  type Unit,
} from "../history/period";

export type EmptyClock = {
  now: Date;
  zone: string;
  weekStartsOn?: Day;
  locale?: string;
};

/** A one-click way out of an empty period, best first. */
export type WayOut = { label: string; period: Period };

export type EmptyPeriod = {
  title: string;
  detail?: string;
  /** The period has started and has not ended yet. */
  inProgress: boolean;
  actions: WayOut[];
};

const units: Unit[] = ["day", "week", "month", "year"];
const unitNames = { day: "today", week: "this week", month: "this month" };
const unitPlurals = { hour: "hours", day: "days", month: "months" };
const inProgressDetail = "Plays show up here as soon as they are recorded.";
const allTime: WayOut = { label: "Show all time", period: { kind: "all" } };

/**
 * Names an empty period in plain words and suggests where to look instead:
 * a wider window first, then the period before. All wording for empty
 * periods lives here so a new kind of period only needs a new branch.
 */
export function emptyPeriod(period: Period, clock: EmptyClock): EmptyPeriod {
  const { now, zone } = clock;
  const format = (date: Date, options: Intl.DateTimeFormatOptions) =>
    new Intl.DateTimeFormat(clock.locale, {
      ...options,
      timeZone: zone,
    }).format(date);
  const yearOf = (date: Date) => new TZDate(date.getTime(), zone).getFullYear();
  const thisYear = yearOf(now);
  const yearIf = (show: boolean) => (show ? ("numeric" as const) : undefined);
  const dayName = (date: Date, weekday: "long" | "short" = "long") =>
    format(date, {
      weekday,
      month: weekday,
      day: "numeric",
      year: yearIf(yearOf(date) !== thisYear),
    });
  const bounds = (value: Period) =>
    periodBounds(value, now, zone, clock.weekStartsOn);

  if (period.kind === "all") {
    return {
      title: "Nothing played yet",
      detail: inProgressDetail,
      inProgress: true,
      actions: [],
    };
  }

  const range = bounds(period);
  if (!range) {
    return {
      title: "No plays in this period",
      inProgress: false,
      actions: [allTime],
    };
  }
  const inProgress =
    range.start.getTime() <= now.getTime() &&
    range.end.getTime() > now.getTime();

  // While a period is under way, the live windows end where it ends, so the
  // first one that reaches further back is the next larger choice.
  const liveWider = (): WayOut => {
    const span = windows.find(
      ({ id }) =>
        bounds({ kind: "rolling", span: id })!.start.getTime() <
        range.start.getTime(),
    );
    return span
      ? {
          label: `Show the ${span.name.toLowerCase()}`,
          period: { kind: "rolling", span: span.id },
        }
      : allTime;
  };

  if (period.kind === "rolling") {
    const live = isLive(period, now, zone);
    const option = rollingWindow(period.span);
    const last = new TZDate(range.end.getTime() - 1, zone);
    const lastLabel = (span: Span, date: Date) => {
      const unit = rollingWindow(span).unit;
      return unit === "month"
        ? format(date, { month: "short", year: "numeric" })
        : format(date, {
            month: "short",
            day: "numeric",
            year: yearIf(yearOf(date) !== thisYear),
          });
    };

    let title: string;
    if (live) {
      title = `Nothing played in the ${option.name.toLowerCase()}`;
    } else {
      // Hours are named by where they start and end, days and months by
      // the first and last one included.
      const sameYear = yearOf(range.start) === yearOf(last);
      const edge = (date: Date, first: boolean) => {
        const year = yearIf(first ? !sameYear : yearOf(date) !== thisYear);
        if (option.unit === "month")
          return format(date, { month: "short", year: "numeric" });
        if (option.unit === "hour")
          return format(date, {
            month: "short",
            day: "numeric",
            hour: "numeric",
            minute: "2-digit",
            year: yearIf(yearOf(date) !== thisYear),
          });
        return format(date, { month: "short", day: "numeric", year });
      };
      title =
        option.unit === "hour"
          ? `No plays between ${edge(range.start, true)} and ${edge(range.end, false)}`
          : `No plays between ${edge(range.start, true)} and ${edge(last, false)}`;
    }

    let wider: WayOut = allTime;
    if (live) {
      wider = liveWider();
    } else {
      const next =
        windows[windows.findIndex(({ id }) => id === period.span) + 1];
      if (next) {
        const candidate: Period = {
          kind: "rolling",
          span: next.id,
          anchor: dayOf(last),
        };
        wider = isLive(candidate, now, zone)
          ? {
              label: `Show the ${next.name.toLowerCase()}`,
              period: { kind: "rolling", span: next.id },
            }
          : {
              label: `Show the ${next.size} ${unitPlurals[next.unit]} to ${lastLabel(next.id, last)}`,
              period: candidate,
            };
      }
    }

    return {
      title,
      detail: live ? inProgressDetail : undefined,
      inProgress: live,
      actions: [
        wider,
        {
          label: `Show the ${stepLabel(period, -1).toLowerCase()}`,
          period: stepPeriod(period, -1, now, zone, clock.weekStartsOn),
        },
      ],
    };
  }

  if (period.kind === "custom") {
    const days = differenceInCalendarDays(range.end, range.start);
    const last = addDays(range.end, -1);
    const short = (date: Date) =>
      format(date, {
        month: "short",
        day: "numeric",
        year: yearIf(
          yearOf(range.start) !== yearOf(last) || yearOf(last) !== thisYear,
        ),
      });
    const title =
      days === 1
        ? `No plays on ${dayName(range.start)}`
        : `No plays between ${short(range.start)} and ${short(last)}`;
    const before = addDays(range.start, -days);
    return {
      title: inProgress ? `${title} yet` : title,
      detail: inProgress ? inProgressDetail : undefined,
      inProgress,
      actions: [
        inProgress ? liveWider() : allTime,
        {
          label: `Show the ${days === 1 ? "day" : `${days} days`} before`,
          period: {
            kind: "custom",
            from: dayOf(before),
            to: dayOf(addDays(range.start, -1)),
          },
        },
      ],
    };
  }

  // Calendar periods: compare with the period of the same unit around now.
  const currentOf = (unit: Unit) => bounds({ kind: "preset", unit })!;
  const isCurrent = (unit: Unit, start: Date) =>
    currentOf(unit).start.getTime() === start.getTime();
  const isLast = (unit: Unit, end: Date) =>
    currentOf(unit).start.getTime() === end.getTime();

  const { unit } = period;
  const title = (() => {
    if (isCurrent(unit, range.start)) {
      return unit === "year"
        ? "Nothing played this year yet"
        : `Nothing played ${unitNames[unit]} yet`;
    }
    switch (unit) {
      case "day":
        return isLast("day", range.end)
          ? "Nothing played yesterday"
          : `No plays on ${dayName(range.start)}`;
      case "week":
        return isLast("week", range.end)
          ? "No plays last week"
          : `No plays in the week of ${format(range.start, {
              month: "long",
              day: "numeric",
              year: yearIf(yearOf(range.start) !== thisYear),
            })}`;
      case "month":
        return `No plays in ${format(range.start, { month: "long", year: "numeric" })}`;
      case "year":
        return `No plays in ${yearOf(range.start)}`;
    }
  })();

  const presetLabel = (target: Unit, start: Date, end: Date) => {
    if (isCurrent(target, start)) {
      return target === "year" ? "Show this year" : `Show ${unitNames[target]}`;
    }
    switch (target) {
      case "day":
        return isLast("day", end)
          ? "Show yesterday"
          : `Show ${dayName(start, "short")}`;
      case "week":
        return isLast("week", end)
          ? "Show last week"
          : `Show the week of ${format(start, {
              month: "short",
              day: "numeric",
              year: yearIf(yearOf(start) !== thisYear),
            })}`;
      case "month":
        return isLast("month", end)
          ? "Show last month"
          : `Show ${format(start, {
              month: "long",
              year: yearIf(yearOf(start) !== thisYear),
            })}`;
      case "year":
        return `Show ${yearOf(start)}`;
    }
  };

  // A finished period widens to the calendar period around it, so the
  // view stays on the same dates.
  let wider: WayOut = allTime;
  if (inProgress) {
    wider = liveWider();
  } else {
    const target = units[units.indexOf(unit) + 1];
    if (target) {
      const candidate: Period = {
        kind: "preset",
        unit: target,
        anchor: dayOf(range.start),
      };
      const reach = bounds(candidate)!;
      wider = {
        label: presetLabel(target, reach.start, reach.end),
        period: candidate,
      };
    }
  }

  const previousPeriod = stepPeriod(period, -1, now, zone, clock.weekStartsOn);
  const previousRange = bounds(previousPeriod)!;

  return {
    title,
    detail: inProgress ? inProgressDetail : undefined,
    inProgress,
    actions: [
      wider,
      {
        label: presetLabel(unit, previousRange.start, previousRange.end),
        period: previousPeriod,
      },
    ],
  };
}

/** What QueryState shows for an empty page: the ways out run on click. */
export type EmptyState = {
  title: string;
  detail?: string;
  actions?: { label: string; select: () => void }[];
};

export function useEmptyPeriod(context: {
  period: Ref<Period>;
  now: Ref<Date>;
  zone: Ref<string>;
  weekStartsOn: Ref<Day>;
  locale: Ref<string | undefined>;
  changePeriod: (period: Period) => void;
}) {
  return computed<EmptyState>(() => {
    const empty = emptyPeriod(context.period.value, {
      now: context.now.value,
      zone: context.zone.value,
      weekStartsOn: context.weekStartsOn.value,
      locale: context.locale.value,
    });
    return {
      ...empty,
      actions: empty.actions.map(({ label, period }) => ({
        label,
        select: () => context.changePeriod(period),
      })),
    };
  });
}
