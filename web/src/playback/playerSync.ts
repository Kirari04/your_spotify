import { fromBinary, toBinary } from "@bufbuild/protobuf";

import { PlayerStateSchema } from "../gen/yourspotify/v1/playback_pb";
import {
  failureDelay,
  type PlayerCommand,
  type PlayerFailure,
  type PlayerSnapshot,
  pollDelay,
} from "./playerState";

// Tabs of one browser share the player. One visible tab per viewer, the
// leader, reads it and sends every reply to the other tabs, so the number
// of reads does not grow with open tabs. A tab that opens asks for the
// latest reply and shows it right away. These are the decisions behind
// that; player.ts connects them to the browser.

export const channelName = "yourspotify-player";

// A snapshot as it travels between tabs. The state is sent in its binary
// form so that every tab decodes the same message.
export type WireSnapshot = {
  state?: Uint8Array;
  receivedAt: number;
  stalls?: number;
};

export type SyncMessage =
  // A tab without the latest reply asks the leader for it.
  | { type: "hello"; owner: string }
  // The leader's latest reply, and the failure of its latest read, if any.
  | {
      type: "state";
      owner: string;
      snapshot?: WireSnapshot;
      failure?: PlayerFailure;
    }
  // Spotify accepted a command from one tab.
  | { type: "command"; owner: string; command: PlayerCommand }
  // A tab changed playback in another way and asks the leader to read.
  | { type: "refresh"; owner: string };

export function encodeSnapshot(snapshot: PlayerSnapshot): WireSnapshot {
  return {
    state: snapshot.state
      ? toBinary(PlayerStateSchema, snapshot.state)
      : undefined,
    receivedAt: snapshot.receivedAt,
    stalls: snapshot.stalls,
  };
}

export function decodeSnapshot(wire: WireSnapshot): PlayerSnapshot {
  return {
    state: wire.state ? fromBinary(PlayerStateSchema, wire.state) : undefined,
    receivedAt: wire.receivedAt,
    stalls: wire.stalls,
  };
}

const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null;

// parseMessage returns a message for owner, or nothing for a message about
// another viewer or one this version does not understand. Tabs from before
// the leader existed sent commands without a type.
export function parseMessage(
  data: unknown,
  owner: string | undefined,
): SyncMessage | undefined {
  if (!owner || !isRecord(data) || data.owner !== owner) return undefined;
  const type = data.type ?? "command";
  switch (type) {
    case "hello":
      return { type: "hello", owner };
    case "refresh":
      return { type: "refresh", owner };
    case "command":
      return isRecord(data.command) && typeof data.command.case === "string"
        ? { type: "command", owner, command: data.command as PlayerCommand }
        : undefined;
    case "state": {
      const snapshot = data.snapshot;
      if (
        snapshot !== undefined &&
        !(
          isRecord(snapshot) &&
          typeof snapshot.receivedAt === "number" &&
          (snapshot.state === undefined || snapshot.state instanceof Uint8Array)
        )
      ) {
        return undefined;
      }
      const failure = data.failure;
      if (
        failure !== undefined &&
        !(isRecord(failure) && typeof failure.code === "number")
      ) {
        return undefined;
      }
      return {
        type: "state",
        owner,
        snapshot: snapshot as WireSnapshot | undefined,
        failure: failure as PlayerFailure | undefined,
      };
    }
    default:
      return undefined;
  }
}

// newer reports whether a reply from another tab replaces the one shown.
// Replies arrive in any order around a change of leader.
export function newer(
  current: PlayerSnapshot | undefined,
  incoming: PlayerSnapshot,
) {
  return !current || incoming.receivedAt > current.receivedAt;
}

export type TabState = {
  owner: string | undefined;
  visible: boolean;
  // The browser froze the page or kept it in the back/forward cache.
  frozen: boolean;
};

// leaderLock names the lock a tab holds while it reads for owner, or
// returns nothing when the tab must not read. A hidden tab's timers are
// throttled and it does not read in the background, so it leaves the
// reading to a visible tab. Shared statistics have no owner.
export function leaderLock({ owner, visible, frozen }: TabState) {
  return owner && visible && !frozen
    ? `${channelName}:${encodeURIComponent(owner)}`
    : undefined;
}

// A leader can take this long beyond its next read before the other tabs
// count it as gone: a read can wait 15 seconds in the server's queue.
export const leaderGrace = 30_000;

// takeoverDelay returns how long a waiting tab gives a silent leader,
// counted from the leader's last message, before it takes the lock. The
// leader sends a message after every read. It returns false when the
// leader has stopped reading for a reason that a new leader shares.
export function takeoverDelay(
  snapshot: PlayerSnapshot | undefined,
  failure: PlayerFailure | undefined,
  now: number,
): number | false {
  const next = failure ? failureDelay(failure, now) : pollDelay(snapshot, now);
  return next === false ? false : next + leaderGrace;
}

// The parts of the Web Locks API that leadership needs.
export type Locks = {
  request(
    name: string,
    options: { signal?: AbortSignal; steal?: boolean },
    callback: (lock: unknown) => Promise<void> | void,
  ): Promise<unknown>;
};

export type Leadership = {
  // want queues the tab for the lock name, or leaves when name is undefined.
  want(name: string | undefined): void;
  // takeOver takes the lock from a leader that stopped sending replies.
  takeOver(): void;
  readonly leading: boolean;
  dispose(): void;
};

// createLeadership holds a Web Lock while the tab leads. Waiting tabs queue
// for the lock, and the browser hands it to the next one when the leader
// closes, hides or freezes. Without Web Locks, as on plain HTTP outside
// localhost, every wanting tab leads and the server shares their reads.
export function createLeadership(
  locks: Locks | undefined,
  onChange: (leading: boolean) => void,
): Leadership {
  type Request = { name: string; abort: AbortController; release?: () => void };
  let current: Request | undefined;
  let leading = false;
  let disposed = false;

  function lead(next: boolean) {
    if (leading === next) return;
    leading = next;
    onChange(next);
  }

  function leave() {
    const previous = current;
    current = undefined;
    previous?.abort.abort();
    previous?.release?.();
    lead(false);
  }

  function campaign(name: string, steal = false) {
    const entry: Request = { name, abort: new AbortController() };
    current = entry;
    if (!locks) {
      lead(true);
      return;
    }
    // The Web Locks API rejects a signal together with steal.
    const options = steal ? { steal: true } : { signal: entry.abort.signal };
    locks
      .request(name, options, () => {
        if (current !== entry) return;
        return new Promise<void>((resolve) => {
          entry.release = resolve;
          lead(true);
        });
      })
      .catch(() => {
        // Aborted while waiting, or another tab took the lock over.
        if (current !== entry || disposed) return;
        current = undefined;
        lead(false);
        campaign(name);
      });
  }

  return {
    want(name) {
      if (disposed || current?.name === name) return;
      leave();
      if (name !== undefined) campaign(name);
    },
    takeOver() {
      if (disposed || !current || leading || !locks) return;
      const { name } = current;
      leave();
      campaign(name, true);
    },
    get leading() {
      return leading;
    },
    dispose() {
      leave();
      disposed = true;
    },
  };
}
