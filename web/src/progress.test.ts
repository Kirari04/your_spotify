import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  createProgress,
  isForegroundFetch,
  type ForegroundQuery,
  type ProgressPhase,
} from "./progress";

function query(overrides: {
  key?: unknown[];
  fetching?: boolean;
  data?: unknown;
  observers?: number;
  meta?: Record<string, unknown>;
}): ForegroundQuery {
  return {
    queryKey: overrides.key ?? ["statistics", "user"],
    meta: overrides.meta,
    state: {
      fetchStatus: overrides.fetching === false ? "idle" : "fetching",
      data: overrides.data,
    },
    getObserversCount: () => overrides.observers ?? 1,
  };
}

describe("isForegroundFetch", () => {
  it("counts a first load the page is waiting for", () => {
    expect(isForegroundFetch(query({}))).toBe(true);
  });

  it("ignores refetches, prefetches, idle, opted-out and session queries", () => {
    expect(isForegroundFetch(query({ data: { items: [] } }))).toBe(false);
    expect(isForegroundFetch(query({ observers: 0 }))).toBe(false);
    expect(isForegroundFetch(query({ fetching: false }))).toBe(false);
    expect(isForegroundFetch(query({ meta: { progress: false } }))).toBe(false);
    expect(isForegroundFetch(query({ key: ["session"] }))).toBe(false);
  });
});

describe("createProgress", () => {
  let phases: ProgressPhase[];
  const timers = {
    set: (callback: () => void, delay: number) =>
      setTimeout(callback, delay) as unknown as number,
    clear: (id: number) => clearTimeout(id),
  };
  const make = () =>
    createProgress(
      (phase) => phases.push(phase),
      { delay: 150, minimum: 300, finish: 200 },
      timers,
    );

  beforeEach(() => {
    vi.useFakeTimers();
    phases = [];
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it("stays hidden for work that ends before the delay", () => {
    const progress = make();
    progress.update(true);
    vi.advanceTimersByTime(140);
    progress.update(false);
    vi.advanceTimersByTime(1000);
    expect(phases).toStrictEqual(["waiting", "idle"]);
  });

  it("shows after the delay, holds a minimum and then completes", () => {
    const progress = make();
    progress.update(true);
    vi.advanceTimersByTime(150);
    expect(progress.phase).toBe("active");
    vi.advanceTimersByTime(50);
    progress.update(false);
    vi.advanceTimersByTime(249);
    expect(progress.phase).toBe("active");
    vi.advanceTimersByTime(1);
    expect(progress.phase).toBe("finishing");
    vi.advanceTimersByTime(200);
    expect(phases).toStrictEqual(["waiting", "active", "finishing", "idle"]);
  });

  it("keeps one bar through back-to-back work", () => {
    const progress = make();
    progress.update(true);
    vi.advanceTimersByTime(500);
    progress.update(false);
    expect(progress.phase).toBe("finishing");
    progress.update(true);
    expect(progress.phase).toBe("active");
    vi.advanceTimersByTime(1000);
    expect(progress.phase).toBe("active");
    progress.update(false);
    vi.advanceTimersByTime(200);
    expect(phases).toStrictEqual([
      "waiting",
      "active",
      "finishing",
      "active",
      "finishing",
      "idle",
    ]);
  });
});
