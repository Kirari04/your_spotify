import { TZDate } from "@date-fns/tz";

/** The onboarding fields the prompts depend on, as GetOnboarding returns them. */
export type OnboardingState = {
  gettingStartedPending: boolean;
  statsHintPending: boolean;
  historyReadyPending: boolean;
  historyReady?: { addedPlays: bigint; oldestPlay?: Date; finishedAt?: Date };
};

export type Prompt = "getting-started" | "history-ready";

export type Place = {
  /** The route name, such as "history". */
  name?: string;
  /** The settings tab, when name is "settings". */
  tab?: string;
  /** Public share links never show account prompts. */
  shared?: boolean;
};

/** Pages where the post-import welcome may open by itself. */
function welcomesHistory(place: Place) {
  return (
    place.name === "history" ||
    place.name === "overview" ||
    (place.name === "settings" && place.tab === "imports")
  );
}

/**
 * Whether a prompt may open by itself here. Getting started belongs to the
 * History landing page so a deep link to another page is never interrupted.
 * It comes before the post-import welcome only where it can open itself.
 * Suppressed prompts were closed on this visit or are being saved.
 */
export function promptEligible(
  prompt: Prompt,
  state: OnboardingState | undefined,
  place: Place,
  suppressed: ReadonlySet<Prompt> = new Set(),
): boolean {
  if (!state || place.shared || suppressed.has(prompt)) return false;
  if (prompt === "getting-started")
    return state.gettingStartedPending && place.name === "history";
  return (
    state.historyReadyPending &&
    welcomesHistory(place) &&
    !promptEligible("getting-started", state, place, suppressed)
  );
}

/** The prompt that opens by itself here, if any. */
export function automaticPrompt(
  state: OnboardingState | undefined,
  place: Place,
  suppressed: ReadonlySet<Prompt> = new Set(),
): Prompt | undefined {
  return (["getting-started", "history-ready"] as const).find((prompt) =>
    promptEligible(prompt, state, place, suppressed),
  );
}

/**
 * Accounts that never imported get a light pointer to their statistics once
 * plays arrive. It stays out of the way of the getting-started flow.
 */
export function showsStatsHint(
  state: OnboardingState | undefined,
  hasPlays: boolean,
) {
  return Boolean(
    state &&
    hasPlays &&
    state.statsHintPending &&
    !state.gettingStartedPending &&
    !state.historyReady,
  );
}

export type Payoff = {
  /** "1,234 plays" */
  plays: string;
  /**
   * The count came from the import that finished. Otherwise it covers all
   * imported plays the account had when the welcome was first recorded.
   */
  fromImport: boolean;
  /** The oldest play's year in the account's time zone, when before this year. */
  since?: number;
};

/** What the welcome may truthfully say about an import. */
export function payoff(
  ready: OnboardingState["historyReady"],
  zone: string,
  locale: string | undefined,
  now: Date,
): Payoff | undefined {
  if (!ready || ready.addedPlays <= 0n) return;
  const count = new Intl.NumberFormat(locale).format(ready.addedPlays);
  const plays = `${count} ${ready.addedPlays === 1n ? "play" : "plays"}`;
  const fromImport = Boolean(ready.finishedAt);
  if (!ready.oldestPlay) return { plays, fromImport };
  const year = new TZDate(ready.oldestPlay.getTime(), zone).getFullYear();
  const thisYear = new TZDate(now.getTime(), zone).getFullYear();
  return year < thisYear
    ? { plays, fromImport, since: year }
    : { plays, fromImport };
}
