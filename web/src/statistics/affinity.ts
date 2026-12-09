import type { LocationQuery, LocationQueryRaw } from "vue-router";

import type { RankedItem } from "../gen/yourspotify/v1/statistics_pb";
import { presets, type Period } from "../history/period";
import { catalog, collaboratorIds, type Catalog } from "./model";

/**
 * How the shared items are ranked. "minima" ranks by the smallest share
 * among the people compared, "average" by their mean share. The names are
 * the ones in the address, kept from the original app.
 */
export type AffinityMode = "minima" | "average";

export const affinityModes = [
  {
    id: "minima",
    label: "In common",
    description:
      "What you all play comes first. Each counts as much as its least keen listener.",
  },
  {
    id: "average",
    label: "Blended",
    description:
      "Everyone’s shares are averaged, so one person’s favorite can rank high.",
  },
] as const satisfies readonly {
  id: AffinityMode;
  label: string;
  description: string;
}[];

export type AffinityChoice = {
  kind: Catalog;
  mode: AffinityMode;
  /** The other people, without the signed-in account. */
  ids: string[];
};

type Person = { id: string };

/**
 * Reads the comparison from the address. The people are in `ids` on both
 * routes; the kind and mode are path parameters of the longer route and
 * default to songs ranked in common.
 */
export function readAffinity(
  params: Record<string, unknown>,
  query: LocationQuery | LocationQueryRaw,
  self?: string,
): AffinityChoice {
  return {
    kind: catalog.find((item) => item.path === params.kind) ?? catalog[0],
    mode: params.mode === "average" ? "average" : "minima",
    ids: collaboratorIds(query.ids, self),
  };
}

/**
 * The address for a comparison, the inverse of readAffinity. Songs ranked in
 * common keep the short address. `query` carries the period and anything
 * else to keep.
 */
export function affinityLocation(
  choice: AffinityChoice,
  query: LocationQueryRaw = {},
) {
  const rest = {
    ...query,
    ids: choice.ids.length ? choice.ids.join(",") : undefined,
  };
  if (choice.kind === catalog[0] && choice.mode === "minima") {
    return { name: "stats-affinity", query: rest };
  }
  return {
    name: "stats-affinity-top",
    params: { kind: choice.kind.path, mode: choice.mode },
    query: rest,
  };
}

/**
 * Adds or removes a person. The result follows the order of the people
 * list, so the same people always give the same address, and drops IDs of
 * people who are no longer listed.
 */
export function togglePerson(
  ids: readonly string[],
  id: string,
  people: readonly Person[],
) {
  const chosen = new Set(ids);
  if (chosen.has(id)) chosen.delete(id);
  else chosen.add(id);
  return people
    .filter((person) => chosen.has(person.id))
    .map((person) => person.id);
}

/** The chosen people who can still be compared, in the people list's order. */
export function comparablePeople(
  ids: readonly string[],
  people: readonly Person[],
) {
  const chosen = new Set(ids);
  return people
    .filter((person) => chosen.has(person.id))
    .map((person) => person.id);
}

/**
 * With only one other person on the instance, the page opens compared with
 * them, unless the address already names people. It happens once per visit,
 * so removing them afterwards sticks.
 */
export function preselection(
  people: readonly Person[],
  ids: readonly string[],
  alreadyOffered: boolean,
) {
  if (alreadyOffered || ids.length || people.length !== 1) return undefined;
  return [people[0].id];
}

/** How long a changed comparison waits for more changes before it runs. */
export const affinityDelay = 350;

/**
 * When a changed comparison runs: the one the page opened with runs at once,
 * and so does clearing it. Later changes wait so several quick clicks only
 * ask once.
 */
export function comparisonDelay(change: {
  /** The address has changed since the page opened. */
  edited: boolean;
  /** Whether there is anything to compare now. */
  comparable: boolean;
}) {
  return change.edited && change.comparable ? affinityDelay : 0;
}

/** "You", "You and Alex", "You, Alex, and Sam" or "You and 5 others". */
export function participantPhrase(names: readonly string[], locale = "en") {
  if (names.length > 3) return `You and ${names.length} others`;
  return new Intl.ListFormat(locale.startsWith("en") ? locale : "en", {
    type: "conjunction",
  }).format(["You", ...names]);
}

/**
 * How the period reads at the end of a sentence: "in the last 30 days",
 * "this month", "in March 2025", or "overall" for all time. `label` is what
 * the period selector shows.
 */
export function periodPhrase(period: Period, label: string) {
  if (period.kind === "all") return "overall";
  if (/^last \d/i.test(label)) return `in the ${label.toLowerCase()}`;
  const relative = [
    ...presets.map((preset) => preset.current),
    "Yesterday",
    "Last week",
  ];
  if (relative.includes(label)) return label.toLowerCase();
  if (period.kind === "preset" && period.unit === "day") return `on ${label}`;
  return `in ${label}`;
}

function plural(kind: Catalog, count: number | bigint) {
  return count === 1 || count === 1n
    ? kind.singular.toLowerCase()
    : kind.label.toLowerCase();
}

/** The sentence above the results, e.g. "You and Alex share 42 songs in the last 30 days." */
export function affinitySummary(summary: {
  names: readonly string[];
  shared: bigint;
  kind: Catalog;
  phrase: string;
  locale?: string;
}) {
  const who = participantPhrase(summary.names, summary.locale);
  if (summary.shared === 0n) {
    return `${who} have no ${plural(summary.kind, 0)} in common ${summary.phrase}.`;
  }
  const count = summary.shared.toLocaleString(summary.locale);
  return `${who} share ${count} ${plural(summary.kind, summary.shared)} ${summary.phrase}.`;
}

/**
 * The items to list. Ranked in common, an item only some of the people
 * played scores zero and says nothing about shared taste, so it is left out.
 */
export function visibleItems(items: readonly RankedItem[], mode: AffinityMode) {
  return mode === "minima"
    ? items.filter((item) => item.score > 0)
    : [...items];
}

/**
 * Each person keeps one colour on the page: you take the first chart
 * colour and the others follow the people list, so choosing someone else
 * does not repaint anyone.
 */
export function personColor(
  id: string,
  self: string | undefined,
  people: readonly Person[],
) {
  const index =
    id === self ? 0 : people.findIndex((person) => person.id === id) + 1;
  return `var(--series-${(Math.max(index, 0) % 8) + 1})`;
}

/** The largest share in the list, which fills a listener bar. */
export function largestShare(items: readonly RankedItem[]) {
  let largest = 0;
  for (const item of items) {
    for (const listener of item.listeners) {
      largest = Math.max(largest, listener.share);
    }
  }
  return largest;
}

/** A way out of a comparison with nothing to show. */
export type AffinityWayOut =
  | { label: string; period: Period }
  | { label: string; choice: Partial<Omit<AffinityChoice, "ids">> };

/**
 * What to say when the comparison lists nothing, and where to look next:
 * a longer period, then artists (which overlap more easily than songs or
 * albums), then the blended ranking. `wider` is the period selector's
 * suggestion for a longer period, if there is one.
 */
export function noOverlap(state: {
  names: readonly string[];
  kind: Catalog;
  mode: AffinityMode;
  phrase: string;
  /** Anyone compared played anything in the period. */
  played: boolean;
  wider?: { label: string; period: Period };
  locale?: string;
}) {
  const who = participantPhrase(state.names, state.locale);
  const things = plural(state.kind, 0);
  const title = state.played
    ? `${who} have no ${things} in common ${state.phrase}`
    : `Nothing to compare ${state.phrase}`;
  const detail = state.played
    ? `Everyone needs to have played the same ${state.kind.singular.toLowerCase()} for it to show here.`
    : "None of you played anything in this period.";
  const actions: AffinityWayOut[] = [];
  if (state.wider) actions.push(state.wider);
  if (state.played && state.kind.detail !== "artist") {
    actions.push({
      label: "Compare artists",
      choice: { kind: catalog.find((item) => item.detail === "artist")! },
    });
  }
  if (state.played && state.mode === "minima") {
    actions.push({ label: "Show a blend", choice: { mode: "average" } });
  }
  return { title, detail, actions };
}
