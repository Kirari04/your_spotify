import { describe, expect, it } from "vitest";

import {
  automaticPrompt,
  payoff,
  showsStatsHint,
  type OnboardingState,
} from "./model";

const none: OnboardingState = {
  gettingStartedPending: false,
  statsHintPending: false,
  historyReadyPending: false,
};

describe("automaticPrompt", () => {
  const fresh = {
    ...none,
    gettingStartedPending: true,
    statsHintPending: true,
  };
  it("opens getting started only on History", () => {
    expect(automaticPrompt(fresh, { name: "history" })).toBe("getting-started");
    expect(automaticPrompt(fresh, { name: "overview" })).toBeUndefined();
    expect(automaticPrompt(fresh, { name: "stats-item" })).toBeUndefined();
  });
  it("leaves out suppressed prompts", () => {
    expect(
      automaticPrompt(fresh, { name: "history" }, new Set(["getting-started"])),
    ).toBeUndefined();
  });
  it("never prompts on shared views or without state", () => {
    expect(
      automaticPrompt(fresh, { name: "history", shared: true }),
    ).toBeUndefined();
    expect(automaticPrompt(undefined, { name: "history" })).toBeUndefined();
  });
  it("leaves existing accounts alone", () => {
    expect(automaticPrompt(none, { name: "history" })).toBeUndefined();
  });
  it("welcomes imported history on landing pages", () => {
    const ready = {
      ...none,
      historyReadyPending: true,
      historyReady: { addedPlays: 5n },
    };
    expect(automaticPrompt(ready, { name: "history" })).toBe("history-ready");
    expect(automaticPrompt(ready, { name: "overview" })).toBe("history-ready");
    expect(automaticPrompt(ready, { name: "settings", tab: "imports" })).toBe(
      "history-ready",
    );
    expect(
      automaticPrompt(ready, { name: "settings", tab: "account" }),
    ).toBeUndefined();
    expect(automaticPrompt(ready, { name: "stats-top" })).toBeUndefined();
    expect(
      automaticPrompt(ready, { name: "share-overview", shared: true }),
    ).toBeUndefined();
    // Getting started comes first where it can open itself.
    const both = { ...ready, gettingStartedPending: true };
    expect(automaticPrompt(both, { name: "history" })).toBe("getting-started");
    expect(automaticPrompt(both, { name: "overview" })).toBe("history-ready");
    expect(automaticPrompt(both, { name: "settings", tab: "imports" })).toBe(
      "history-ready",
    );
    expect(
      automaticPrompt(both, { name: "history" }, new Set(["getting-started"])),
    ).toBe("history-ready");
    expect(
      automaticPrompt(ready, { name: "history" }, new Set(["history-ready"])),
    ).toBeUndefined();
  });
});

describe("showsStatsHint", () => {
  const pending = { ...none, statsHintPending: true };
  it("shows once plays arrive for accounts that never imported", () => {
    expect(showsStatsHint(pending, true)).toBe(true);
    expect(showsStatsHint(pending, false)).toBe(false);
    expect(
      showsStatsHint({ ...pending, historyReady: { addedPlays: 1n } }, true),
    ).toBe(false);
    expect(
      showsStatsHint({ ...pending, gettingStartedPending: true }, true),
    ).toBe(false);
    expect(showsStatsHint(none, true)).toBe(false);
  });
});

describe("payoff", () => {
  const now = new Date("2026-12-10T12:00:00Z");
  it("counts added plays and the oldest year in the account time zone", () => {
    expect(
      payoff(
        { addedPlays: 12345n, oldestPlay: new Date("2015-12-31T23:30:00Z") },
        "Europe/Helsinki",
        "en-US",
        now,
      ),
    ).toEqual({ plays: "12,345 plays", fromImport: false, since: 2016 });
  });
  it("leaves out a year that is not in the past", () => {
    expect(
      payoff(
        { addedPlays: 1n, oldestPlay: new Date("2026-03-01T00:00:00Z") },
        "UTC",
        "en-US",
        now,
      ),
    ).toEqual({ plays: "1 play", fromImport: false });
    expect(
      payoff({ addedPlays: 3n, finishedAt: now }, "UTC", "en-US", now),
    ).toEqual({ plays: "3 plays", fromImport: true });
  });
  it("has nothing to say without added plays", () => {
    expect(payoff(undefined, "UTC", "en-US", now)).toBeUndefined();
    expect(payoff({ addedPlays: 0n }, "UTC", "en-US", now)).toBeUndefined();
  });
});
