import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { describe, expect, it } from "vitest";

import {
  PlayerStateSchema,
  SpotifyRetryAfterSchema,
} from "../gen/yourspotify/v1/playback_pb";
import {
  describeFailure,
  failureDelay,
  failureDelayFor,
  needsReconnect,
  type PlayerSnapshot,
  reconnects,
} from "./playerState";
import {
  createLeadership,
  decodeSnapshot,
  encodeSnapshot,
  leaderGrace,
  leaderLock,
  type Locks,
  newer,
  parseMessage,
  takeoverDelay,
} from "./playerSync";

function snapshot(receivedAt: number, playing = true): PlayerSnapshot {
  return {
    receivedAt,
    stalls: 1,
    state: create(PlayerStateSchema, {
      playing,
      progressMs: 10_000,
      item: { id: "a".repeat(22), name: "Song", durationMs: 200_000 },
      device: { name: "Desk", volumePercent: 40, supportsVolume: true },
    }),
  };
}

describe("player messages", () => {
  it("carries a reply between tabs without losing playback", () => {
    const sent = snapshot(5_000);
    const wire = encodeSnapshot(sent);
    expect(wire.state).toBeInstanceOf(Uint8Array);
    // BroadcastChannel copies messages with structured clone.
    const back = decodeSnapshot(structuredClone(wire));
    expect(back.receivedAt).toBe(5_000);
    expect(back.stalls).toBe(1);
    expect(back.state?.item?.name).toBe("Song");
    expect(back.state?.device?.volumePercent).toBe(40);
    expect(back.state?.playing).toBe(true);
    expect(decodeSnapshot(encodeSnapshot({ receivedAt: 1 }))).toStrictEqual({
      receivedAt: 1,
      state: undefined,
      stalls: undefined,
    });
  });

  it("only accepts messages about the tab's own viewer", () => {
    const wire = encodeSnapshot(snapshot(5_000));
    const state = { type: "state", owner: "alice", snapshot: wire };
    expect(parseMessage(state, "alice")).toStrictEqual({
      ...state,
      failure: undefined,
    });
    expect(parseMessage(state, "bob")).toBeUndefined();
    // Shared statistics have no viewer and take no player messages.
    expect(parseMessage(state, undefined)).toBeUndefined();
    expect(parseMessage({ type: "hello" }, "alice")).toBeUndefined();
    expect(parseMessage(null, "alice")).toBeUndefined();
  });

  it("accepts commands from tabs that sent them without a type", () => {
    const command = { case: "pause", value: true };
    expect(parseMessage({ owner: "alice", command }, "alice")).toStrictEqual({
      type: "command",
      owner: "alice",
      command,
    });
    expect(
      parseMessage({ type: "command", owner: "alice" }, "alice"),
    ).toBeUndefined();
  });

  it("rejects malformed replies and unknown types", () => {
    expect(
      parseMessage(
        { type: "state", owner: "alice", snapshot: { state: "x" } },
        "alice",
      ),
    ).toBeUndefined();
    expect(
      parseMessage(
        { type: "state", owner: "alice", failure: { code: "x" } },
        "alice",
      ),
    ).toBeUndefined();
    expect(
      parseMessage({ type: "steal", owner: "alice" }, "alice"),
    ).toBeUndefined();
    expect(
      parseMessage(
        { type: "state", owner: "alice", failure: { code: Code.Unavailable } },
        "alice",
      ),
    ).toStrictEqual({
      type: "state",
      owner: "alice",
      snapshot: undefined,
      failure: { code: Code.Unavailable },
    });
  });

  it("keeps the newest reply when replies cross during a change of leader", () => {
    expect(newer(undefined, snapshot(1))).toBe(true);
    expect(newer(snapshot(1), snapshot(2))).toBe(true);
    expect(newer(snapshot(2), snapshot(2))).toBe(false);
    expect(newer(snapshot(3), snapshot(2))).toBe(false);
  });
});

describe("player leader", () => {
  it("lets only a visible, active tab of a signed-in viewer read", () => {
    const tab = { owner: "alice", visible: true, frozen: false };
    expect(leaderLock(tab)).toBe("yourspotify-player:alice");
    expect(leaderLock({ ...tab, owner: "a b/c" })).toBe(
      "yourspotify-player:a%20b%2Fc",
    );
    expect(leaderLock({ ...tab, owner: undefined })).toBeUndefined();
    expect(leaderLock({ ...tab, visible: false })).toBeUndefined();
    expect(leaderLock({ ...tab, frozen: true })).toBeUndefined();
  });

  it("gives a silent leader its next read and a grace period", () => {
    const now = 1_000;
    // Paused playback is read once a minute.
    expect(takeoverDelay(snapshot(now, false), undefined, now)).toBe(
      60_000 + leaderGrace,
    );
    // Nothing is playing yet.
    expect(takeoverDelay(undefined, undefined, now)).toBe(
      120_000 + leaderGrace,
    );
    expect(takeoverDelay(snapshot(now), { code: Code.Unavailable }, now)).toBe(
      60_000 + leaderGrace,
    );
    expect(
      takeoverDelay(
        undefined,
        { code: Code.ResourceExhausted, retryAt: now + 300_000 },
        now,
      ),
    ).toBe(301_000 + leaderGrace);
    // A new leader would not read either.
    expect(
      takeoverDelay(snapshot(now), { code: Code.Unauthenticated }, now),
    ).toBe(false);
  });
});

describe("player failures", () => {
  it("describes a failure so other tabs can wait it out", () => {
    const until = new Date(200_000);
    const limited = new ConnectError(
      "limited",
      Code.ResourceExhausted,
      undefined,
      [
        {
          desc: SpotifyRetryAfterSchema,
          value: { until: timestampFromDate(until) },
        },
      ],
    );
    const failure = describeFailure(limited);
    expect(failure).toStrictEqual({
      code: Code.ResourceExhausted,
      retryAt: 200_000,
    });
    expect(failureDelay(failure, 100_000)).toBe(101_000);
    expect(failureDelayFor(limited, 100_000)).toBe(101_000);
    expect(describeFailure(new Error("network"))).toStrictEqual({
      code: Code.Unknown,
    });
  });

  it("asks to reconnect only for missing access", () => {
    expect(reconnects({ code: Code.Unauthenticated })).toBe(true);
    expect(reconnects({ code: Code.PermissionDenied })).toBe(true);
    expect(reconnects({ code: Code.Unavailable })).toBe(false);
    expect(reconnects(undefined)).toBe(false);
    expect(needsReconnect(null)).toBe(false);
    expect(needsReconnect(new ConnectError("no", Code.PermissionDenied))).toBe(
      true,
    );
  });
});

// FakeLocks hands out exclusive locks in request order like the Web Locks API.
class FakeLocks implements Locks {
  private held = new Map<string, { steal: (error: Error) => void }>();
  private waiting = new Map<string, (() => void)[]>();

  request(
    name: string,
    options: { signal?: AbortSignal; steal?: boolean },
    callback: (lock: unknown) => Promise<void> | void,
  ) {
    return new Promise<unknown>((resolve, reject) => {
      const grant = () => {
        const holder = { steal: reject };
        this.held.set(name, holder);
        void Promise.resolve(callback({ name })).then(() => {
          if (this.held.get(name) !== holder) return;
          this.held.delete(name);
          this.waiting.get(name)?.shift()?.();
          resolve(undefined);
        });
      };
      if (options.steal) {
        const previous = this.held.get(name);
        this.held.delete(name);
        previous?.steal(new DOMException("Stolen", "AbortError"));
        grant();
        return;
      }
      if (!this.held.has(name)) {
        grant();
        return;
      }
      const queue = this.waiting.get(name) ?? [];
      queue.push(grant);
      this.waiting.set(name, queue);
      // Aborting only withdraws a request that is still waiting.
      options.signal?.addEventListener("abort", () => {
        const index = queue.indexOf(grant);
        if (index < 0) return;
        queue.splice(index, 1);
        reject(new DOMException("Aborted", "AbortError"));
      });
    });
  }
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 0));

function openTab(locks: Locks | undefined) {
  const changes: boolean[] = [];
  const leadership = createLeadership(locks, (leading) =>
    changes.push(leading),
  );
  return { leadership, changes };
}

describe("player leadership", () => {
  const lock = "yourspotify-player:alice";

  it("lets one tab lead and hands over when it closes", async () => {
    const locks = new FakeLocks();
    const a = openTab(locks);
    const b = openTab(locks);
    a.leadership.want(lock);
    await settle();
    b.leadership.want(lock);
    await settle();
    expect(a.leadership.leading).toBe(true);
    expect(b.leadership.leading).toBe(false);

    a.leadership.dispose();
    await settle();
    expect(a.changes).toStrictEqual([true, false]);
    expect(b.leadership.leading).toBe(true);
    // A closed tab never leads again.
    a.leadership.want(lock);
    await settle();
    expect(a.leadership.leading).toBe(false);
  });

  it("hands over when the leader hides and waits behind the new leader", async () => {
    const locks = new FakeLocks();
    const a = openTab(locks);
    const b = openTab(locks);
    a.leadership.want(lock);
    await settle();
    b.leadership.want(lock);
    await settle();

    a.leadership.want(undefined);
    await settle();
    expect(a.leadership.leading).toBe(false);
    expect(b.leadership.leading).toBe(true);

    // Visible again, the tab waits until the new leader leaves.
    a.leadership.want(lock);
    await settle();
    expect(a.leadership.leading).toBe(false);
    b.leadership.want(undefined);
    await settle();
    expect(a.leadership.leading).toBe(true);
  });

  it("does not hand the lock to a hidden tab", async () => {
    const locks = new FakeLocks();
    const a = openTab(locks);
    const b = openTab(locks);
    const c = openTab(locks);
    for (const each of [a, b, c]) each.leadership.want(lock);
    await settle();
    b.leadership.want(undefined);
    a.leadership.dispose();
    await settle();
    expect(b.leadership.leading).toBe(false);
    expect(c.leadership.leading).toBe(true);
    expect(b.changes).toStrictEqual([]);
  });

  it("takes over from a silent leader, which then waits", async () => {
    const locks = new FakeLocks();
    const a = openTab(locks);
    const b = openTab(locks);
    a.leadership.want(lock);
    await settle();
    b.leadership.want(lock);
    await settle();

    b.leadership.takeOver();
    await settle();
    expect(b.leadership.leading).toBe(true);
    expect(a.leadership.leading).toBe(false);
    expect(a.changes).toStrictEqual([true, false]);

    b.leadership.dispose();
    await settle();
    expect(a.leadership.leading).toBe(true);
  });

  it("separates viewers", async () => {
    const locks = new FakeLocks();
    const a = openTab(locks);
    const b = openTab(locks);
    a.leadership.want("yourspotify-player:alice");
    b.leadership.want("yourspotify-player:bob");
    await settle();
    expect(a.leadership.leading).toBe(true);
    expect(b.leadership.leading).toBe(true);
  });

  it("lets every visible tab read without Web Locks", () => {
    const a = openTab(undefined);
    const b = openTab(undefined);
    a.leadership.want(lock);
    b.leadership.want(lock);
    expect(a.leadership.leading).toBe(true);
    expect(b.leadership.leading).toBe(true);
    b.leadership.takeOver();
    expect(b.leadership.leading).toBe(true);
    a.leadership.want(undefined);
    expect(a.changes).toStrictEqual([true, false]);
  });
});
