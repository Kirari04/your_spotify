// Decides when the top loading bar shows. The bar follows foreground work
// only: a route module still loading, or a query the visible page waits on
// because it has nothing cached for its key yet. Background refetches,
// polling, prefetches, next pages and search stay quiet because they either
// already have data or have no one on screen waiting for them. Queries the
// app shell runs for itself stay quiet too, even on their first read.

import { shallowRef } from "vue";

export type ForegroundQuery = {
  queryKey: readonly unknown[];
  meta?: Record<string, unknown>;
  state: { fetchStatus: string; data: unknown };
  getObserversCount(): number;
};

export function isForegroundFetch(query: ForegroundQuery) {
  return (
    query.state.fetchStatus === "fetching" &&
    query.state.data === undefined &&
    query.getObserversCount() > 0 &&
    query.meta?.progress !== false &&
    !shellQueries.includes(query.queryKey[0])
  );
}

// The startup screen already reports the session request. The player bar
// shows its own state, and a player read waits on Spotify, which can take
// up to 15 seconds in the shared request queue or fail and retry later.
const shellQueries: readonly unknown[] = ["session", "player"];

export type ProgressPhase = "idle" | "waiting" | "active" | "finishing";

export type ProgressTimers = {
  set(callback: () => void, delay: number): number;
  clear(id: number): void;
};

const windowTimers: ProgressTimers = {
  set: (callback, delay) => window.setTimeout(callback, delay),
  clear: (id) => window.clearTimeout(id),
};

// Work that ends within `delay` never shows the bar. Once shown, the bar
// stays for at least `minimum` and then completes over `finish`, so short
// bursts of work read as one load instead of a flicker. After `maximum` the
// bar completes even if work is still running, which matches the longest
// server deadline for a page request. The page's own placeholders keep
// showing that work, and the bar returns with the next load.
export function createProgress(
  onPhase: (phase: ProgressPhase) => void,
  { delay = 150, minimum = 300, finish = 220, maximum = 15_000 } = {},
  timers: ProgressTimers = windowTimers,
) {
  let phase: ProgressPhase = "idle";
  let timer: number | undefined;
  let shownAt = 0;
  // Set when the bar completed at `maximum` and the work has not ended yet.
  let capped = false;

  function enter(next: ProgressPhase) {
    if (phase === next) return;
    phase = next;
    onPhase(next);
  }
  function schedule(callback: () => void, ms: number) {
    if (timer !== undefined) timers.clear(timer);
    timer = timers.set(() => {
      timer = undefined;
      callback();
    }, ms);
  }
  function cancel() {
    if (timer !== undefined) timers.clear(timer);
    timer = undefined;
  }
  function complete() {
    enter("finishing");
    schedule(() => enter("idle"), finish);
  }
  // Shows the bar, or keeps it shown, until `maximum` after it first appeared.
  function show() {
    enter("active");
    schedule(
      () => {
        capped = true;
        complete();
      },
      Math.max(0, maximum - (Date.now() - shownAt)),
    );
  }

  return {
    get phase() {
      return phase;
    },
    update(busy: boolean) {
      if (busy) {
        if (capped) return;
        if (phase === "idle") {
          enter("waiting");
          schedule(() => {
            shownAt = Date.now();
            show();
          }, delay);
        } else if (phase !== "waiting") {
          // Busy again while finishing or waiting out the minimum: one bar.
          show();
        }
        return;
      }
      capped = false;
      if (phase === "waiting") {
        cancel();
        enter("idle");
      } else if (phase === "active") {
        const left = minimum - (Date.now() - shownAt);
        if (left > 0) schedule(complete, left);
        else complete();
      }
    },
    dispose() {
      cancel();
    },
  };
}

export function useProgressPhase(
  options?: Parameters<typeof createProgress>[1],
) {
  const phase = shallowRef<ProgressPhase>("idle");
  const progress = createProgress((next) => {
    phase.value = next;
  }, options);
  return { phase, progress };
}
