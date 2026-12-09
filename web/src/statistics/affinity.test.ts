import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";

import {
  ListenerShareSchema,
  RankedItemSchema,
} from "../gen/yourspotify/v1/statistics_pb";
import {
  affinityDelay,
  affinityLocation,
  affinitySummary,
  comparablePeople,
  comparisonDelay,
  largestShare,
  noOverlap,
  participantPhrase,
  periodPhrase,
  personColor,
  preselection,
  readAffinity,
  togglePerson,
  visibleItems,
} from "./affinity";
import { catalog } from "./model";

const [songs, artists, albums] = catalog;
const people = [{ id: "2" }, { id: "3" }, { id: "4" }];

function item(id: string, score: number, shares: number[] = []) {
  return create(RankedItemSchema, {
    id,
    name: id,
    score,
    listeners: shares.map((share, index) =>
      create(ListenerShareSchema, {
        userId: String(index + 1),
        listens: BigInt(Math.round(share * 100)),
        share,
      }),
    ),
  });
}

describe("affinity address", () => {
  it("reads songs ranked in common by default", () => {
    expect(readAffinity({}, {}, "1")).toStrictEqual({
      kind: songs,
      mode: "minima",
      ids: [],
    });
  });

  it("reads the kind, mode and people, without the viewer", () => {
    expect(
      readAffinity(
        { kind: "albums", mode: "average" },
        { ids: "3,1, 2,3", period: "7d" },
        "1",
      ),
    ).toStrictEqual({ kind: albums, mode: "average", ids: ["3", "2"] });
    expect(readAffinity({ kind: "nope", mode: "odd" }, {}).mode).toBe("minima");
  });

  it("keeps songs in common on the short address and the period", () => {
    expect(
      affinityLocation(
        { kind: songs, mode: "minima", ids: ["2", "3"] },
        { period: "30d", ids: "9" },
      ),
    ).toStrictEqual({
      name: "stats-affinity",
      query: { period: "30d", ids: "2,3" },
    });
  });

  it("puts other kinds and the blend in the path and drops empty people", () => {
    expect(
      affinityLocation(
        { kind: artists, mode: "average", ids: [] },
        { period: "all", ids: "2" },
      ),
    ).toStrictEqual({
      name: "stats-affinity-top",
      params: { kind: "artists", mode: "average" },
      query: { period: "all", ids: undefined },
    });
  });

  it("round-trips a comparison through the address", () => {
    const choice = { kind: albums, mode: "minima" as const, ids: ["4", "2"] };
    const location = affinityLocation(choice, { period: "12m" });
    expect(
      readAffinity(location.params ?? {}, location.query, "1"),
    ).toStrictEqual(choice);
  });
});

describe("choosing people", () => {
  it("toggles a person and keeps the people list's order", () => {
    expect(togglePerson(["4"], "2", people)).toStrictEqual(["2", "4"]);
    expect(togglePerson(["2", "4"], "2", people)).toStrictEqual(["4"]);
  });

  it("drops people who are no longer listed", () => {
    expect(togglePerson(["9", "3"], "2", people)).toStrictEqual(["2", "3"]);
    expect(comparablePeople(["9", "4", "2"], people)).toStrictEqual(["2", "4"]);
  });

  it("chooses the only other person once, when the address names nobody", () => {
    expect(preselection([{ id: "2" }], [], false)).toStrictEqual(["2"]);
    expect(preselection([{ id: "2" }], [], true)).toBeUndefined();
    expect(preselection([{ id: "2" }], ["2"], false)).toBeUndefined();
    expect(preselection(people, [], false)).toBeUndefined();
    expect(preselection([], [], false)).toBeUndefined();
  });

  it("gives everyone a color that does not depend on the selection", () => {
    expect(personColor("1", "1", people)).toBe("var(--series-1)");
    expect(personColor("3", "1", people)).toBe("var(--series-3)");
    expect(personColor("3", "1", [{ id: "3" }])).toBe("var(--series-2)");
  });
});

describe("when a comparison runs", () => {
  it("runs the opening comparison at once", () => {
    expect(comparisonDelay({ edited: false, comparable: true })).toBe(0);
  });

  it("waits after a change so quick clicks ask once", () => {
    expect(comparisonDelay({ edited: true, comparable: true })).toBe(
      affinityDelay,
    );
  });

  it("clears at once when nobody is left to compare", () => {
    expect(comparisonDelay({ edited: true, comparable: false })).toBe(0);
  });
});

describe("affinity wording", () => {
  it("names the people compared", () => {
    expect(participantPhrase([])).toBe("You");
    expect(participantPhrase(["Alex"])).toBe("You and Alex");
    expect(participantPhrase(["Alex", "Sam"], "en-US")).toBe(
      "You, Alex, and Sam",
    );
    expect(participantPhrase(["A", "B", "C", "D"])).toBe("You and 4 others");
  });

  it("ends the sentence with the period", () => {
    expect(periodPhrase({ kind: "all" }, "All time")).toBe("overall");
    expect(periodPhrase({ kind: "rolling", span: "30d" }, "Last 30 days")).toBe(
      "in the last 30 days",
    );
    expect(periodPhrase({ kind: "preset", unit: "month" }, "This month")).toBe(
      "this month",
    );
    expect(periodPhrase({ kind: "preset", unit: "day" }, "Yesterday")).toBe(
      "yesterday",
    );
    expect(
      periodPhrase(
        { kind: "preset", unit: "day", anchor: "2026-03-03" },
        "Tue, Mar 3, 2026",
      ),
    ).toBe("on Tue, Mar 3, 2026");
    expect(
      periodPhrase(
        { kind: "preset", unit: "month", anchor: "2025-03-01" },
        "March 2025",
      ),
    ).toBe("in March 2025");
    expect(
      periodPhrase(
        { kind: "rolling", span: "7d", anchor: "2026-03-01" },
        "Feb 23 – Mar 1",
      ),
    ).toBe("in Feb 23 – Mar 1");
  });

  it("summarises how much is shared", () => {
    const phrase = "in the last 30 days";
    expect(
      affinitySummary({
        names: ["Misha"],
        shared: 42n,
        kind: songs,
        phrase,
        locale: "en-US",
      }),
    ).toBe("You and Misha share 42 songs in the last 30 days.");
    expect(
      affinitySummary({ names: ["Misha"], shared: 1n, kind: artists, phrase }),
    ).toBe("You and Misha share 1 artist in the last 30 days.");
    expect(
      affinitySummary({
        names: ["Alex", "Sam"],
        shared: 1234n,
        kind: albums,
        phrase: "overall",
        locale: "en-US",
      }),
    ).toBe("You, Alex, and Sam share 1,234 albums overall.");
    expect(
      affinitySummary({ names: ["Misha"], shared: 0n, kind: songs, phrase }),
    ).toBe("You and Misha have no songs in common in the last 30 days.");
  });
});

describe("affinity results", () => {
  it("leaves out items not everyone played when ranked in common", () => {
    const items = [item("a", 0.2), item("b", 0), item("c", 0.1)];
    expect(visibleItems(items, "minima").map(({ id }) => id)).toStrictEqual([
      "a",
      "c",
    ]);
    expect(visibleItems(items, "average")).toHaveLength(3);
  });

  it("scales the bars to the largest share in the list", () => {
    expect(
      largestShare([item("a", 0, [0.1, 0.3]), item("b", 0, [0.5, 0])]),
    ).toBe(0.5);
    expect(largestShare([])).toBe(0);
  });

  const base = {
    names: ["Alex"],
    kind: songs,
    mode: "minima" as const,
    phrase: "in the last 7 days",
    played: true,
  };

  it("offers a longer period, artists and the blend when nothing overlaps", () => {
    const wider = {
      label: "Show the last 30 days",
      period: { kind: "rolling", span: "30d" } as const,
    };
    const state = noOverlap({ ...base, wider });
    expect(state.title).toBe(
      "You and Alex have no songs in common in the last 7 days",
    );
    expect(state.actions).toStrictEqual([
      wider,
      { label: "Compare artists", choice: { kind: artists } },
      { label: "Show a blend", choice: { mode: "average" } },
    ]);
  });

  it("does not suggest what is already shown", () => {
    expect(
      noOverlap({ ...base, kind: artists, mode: "average" }).actions,
    ).toStrictEqual([]);
  });

  it("says so when nobody played anything", () => {
    const state = noOverlap({ ...base, played: false });
    expect(state.title).toBe("Nothing to compare in the last 7 days");
    expect(state.actions).toStrictEqual([]);
  });
});
