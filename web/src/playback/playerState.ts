import { create } from "@bufbuild/protobuf";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";

import {
  type ControlPlayerRequest,
  type PlayerState,
  PlayerStateSchema,
  RepeatMode,
  SpotifyRetryAfterSchema,
} from "../gen/yourspotify/v1/playback_pb";

// Player decisions that do not depend on the browser or the RPC client.

export type PlayerSnapshot = {
  state?: PlayerState;
  // Client clock time for state.progressMs.
  receivedAt: number;
  // Earlier replies in a row that still showed this track after the end
  // the reply before them expected.
  stalls?: number;
};

export type PlayerCommand = ControlPlayerRequest["command"];

// Every player read counts toward the instance's Spotify request limits,
// which background imports share. One open tab that plays music all day
// reads 60 to 80 times an hour: once a minute and right after each track
// ends. Progress advances locally between reads, and commands from this app
// read the player again once Spotify settles.
const idleDelay = 120_000;
const pausedDelay = 60_000;
const playingDelay = 60_000;
const minDelay = 2_000;
const trackEndSlack = 1_200;
// Spotify sometimes still reports the finished track right after it ends.
// When it keeps doing so, as a stalled device can, reads back off.
const endedDelay = 10_000;
const defaultFailureDelay = 60_000;
// Positions this close count as the same when telling stale replies from
// playback that repeated, restarted or was sought.
const restartTolerance = 1_000;
// How long a command's result is shown although a read still contradicts it.
export const confirmWindow = 4_000;

export function positionAt(snapshot: PlayerSnapshot | undefined, now: number) {
  const state = snapshot?.state;
  if (!state) return 0;
  const duration = state.item?.durationMs ?? 0;
  const elapsed = state.playing ? Math.max(0, now - snapshot.receivedAt) : 0;
  const position = state.progressMs + elapsed;
  return duration > 0 ? Math.min(position, duration) : position;
}

// pollDelay keeps reads sparse and checks again shortly after the track
// ends. Replies that keep showing the same ending track back off to the
// normal playing delay. The server applies the same bound across tabs.
export function pollDelay(snapshot: PlayerSnapshot | undefined, now: number) {
  const state = snapshot?.state;
  if (!state) return idleDelay;
  if (!state.playing) return pausedDelay;
  const duration = state.item?.durationMs ?? 0;
  if (duration <= 0) return playingDelay;
  const stalls = snapshot.stalls ?? 0;
  if (stalls > 0 || state.progressMs >= duration) {
    // Sample a different part of a repeating track once if the first
    // suspected stall was at an early position.
    const offset =
      stalls === 1 &&
      state.repeat !== RepeatMode.OFF &&
      state.progressMs < duration / 2
        ? minDelay
        : 0;
    return Math.min(playingDelay, endedDelay * 2 ** stalls + offset);
  }
  const remaining = duration - positionAt(snapshot, now);
  return Math.min(playingDelay, Math.max(minDelay, remaining + trackEndSlack));
}

// expectsEnd reports whether the next read is timed by the track end.
function expectsEnd(state: PlayerState) {
  const duration = state.item?.durationMs ?? 0;
  return (
    state.playing &&
    duration > 0 &&
    duration - state.progressMs + trackEndSlack < playingDelay
  );
}

function sameItem(a: PlayerState, b: PlayerState) {
  return (
    a.item?.kind === b.item?.kind &&
    a.item?.id === b.item?.id &&
    a.item?.name === b.item?.name &&
    a.item?.durationMs === b.item?.durationMs
  );
}

// received makes the snapshot of a reply and counts replies that still show
// the track after the end that the previous one expected. A reply before
// that end, such as one read on window focus, keeps the count.
export function received(
  previous: PlayerSnapshot | undefined,
  state: PlayerState | undefined,
  now: number,
): PlayerSnapshot {
  return { state, receivedAt: now, stalls: stallsAfter(previous, state, now) };
}

function stallsAfter(
  previous: PlayerSnapshot | undefined,
  state: PlayerState | undefined,
  now: number,
) {
  const before = previous?.state;
  if (!previous || !before || !state) return 0;
  if (!expectsEnd(before) || !expectsEnd(state) || !sameItem(before, state)) {
    return 0;
  }
  const elapsed = Math.max(0, now - previous.receivedAt);
  if (moved(before, state)) return 0;
  const stalls = previous.stalls ?? 0;
  const remaining = (before.item?.durationMs ?? 0) - before.progressMs;
  return elapsed < remaining ? stalls : stalls + 1;
}

// moved reports a reset or meaningful progress short of the track end.
// The server applies the same rule.
function moved(before: PlayerState, after: PlayerState) {
  const duration = after.item?.durationMs ?? 0;
  return (
    after.progressMs + restartTolerance < before.progressMs ||
    (after.progressMs > before.progressMs + restartTolerance &&
      after.progressMs + restartTolerance < duration)
  );
}

// A failed read in a form other tabs can receive.
export type PlayerFailure = {
  code: Code;
  // When Spotify accepts requests again, in client clock milliseconds.
  retryAt?: number;
};

export function describeFailure(error: unknown): PlayerFailure {
  const rpc = ConnectError.from(error);
  if (rpc.code !== Code.ResourceExhausted) return { code: rpc.code };
  const [retry] = rpc.findDetails(SpotifyRetryAfterSchema);
  return retry?.until
    ? { code: rpc.code, retryAt: timestampDate(retry.until).getTime() }
    : { code: rpc.code };
}

// failureDelay returns false when only reconnecting or reloading can help.
export function failureDelay(
  failure: PlayerFailure,
  now: number,
): number | false {
  switch (failure.code) {
    case Code.Unauthenticated:
    case Code.PermissionDenied:
    case Code.Unimplemented:
      return false;
    case Code.ResourceExhausted:
      return Math.max(
        defaultFailureDelay / 2,
        (failure.retryAt ?? 0) - now + 1_000,
      );
    default:
      return defaultFailureDelay;
  }
}

export function failureDelayFor(error: unknown, now: number): number | false {
  return failureDelay(describeFailure(error), now);
}

export function reconnects(failure: PlayerFailure | undefined) {
  return (
    failure?.code === Code.Unauthenticated ||
    failure?.code === Code.PermissionDenied
  );
}

export function needsReconnect(error: unknown) {
  return reconnects(describeFailure(error));
}

// followsUp reports whether a command's follow-up read may run after error,
// the last read's failure. It waits out Spotify blocks and missing access.
export function followsUp(error: unknown) {
  if (!error) return true;
  if (ConnectError.from(error).code === Code.ResourceExhausted) return false;
  return failureDelayFor(error, 0) !== false;
}

// optimistic shows a command's expected result until Spotify confirms it.
export function optimistic(
  snapshot: PlayerSnapshot,
  command: PlayerCommand,
  now: number,
): PlayerSnapshot {
  const current = snapshot.state;
  if (!current) return snapshot;
  const state = create(PlayerStateSchema, {
    ...current,
    progressMs: positionAt(snapshot, now),
  });
  switch (command.case) {
    case "pause":
      state.playing = false;
      break;
    case "resume":
      state.playing = true;
      break;
    case "seekPositionMs":
      state.progressMs = command.value;
      break;
    case "shuffle":
      state.shuffle = command.value;
      break;
    case "repeat":
      state.repeat = command.value;
      break;
    case "volumePercent":
      if (state.device) {
        state.device = { ...state.device, volumePercent: command.value };
      }
      break;
    default:
      return snapshot;
  }
  return { state, receivedAt: now };
}

// A command Spotify accepted, whose result a read may not show yet.
export type Expectation = { command: PlayerCommand; until: number };

export function expectationFor(
  command: PlayerCommand,
  now: number,
): Expectation {
  return { command, until: now + confirmWindow };
}

// contradicts reports whether a read still lacks a predictable command result.
function contradicts(state: PlayerState, command: PlayerCommand) {
  switch (command.case) {
    case "pause":
      return state.playing;
    case "resume":
      return !state.playing;
    case "shuffle":
      return state.shuffle !== command.value;
    case "repeat":
      return state.repeat !== command.value;
    case "volumePercent":
      return (
        state.device?.volumePercent !== undefined &&
        state.device.volumePercent !== command.value
      );
    default:
      return false;
  }
}

// confirm shows the result of accepted commands over a read that was taken
// before Spotify applied them. A read that shows a command's result confirms
// it, and after confirmWindow the read is trusted as it is. pending lists
// the commands a later read still has to check.
export function confirm(
  snapshot: PlayerSnapshot,
  expectations: readonly Expectation[],
  now: number,
): { snapshot: PlayerSnapshot; pending: Expectation[] } {
  const pending: Expectation[] = [];
  let result = snapshot;
  for (const expectation of expectations) {
    if (now >= expectation.until) continue;
    const { command } = expectation;
    // A changed track can be the result of an earlier skip. Show the reported
    // track and keep one final check for the latest skip.
    if (command.case === "next" || command.case === "previous") {
      pending.push(expectation);
      continue;
    }
    const state = snapshot.state;
    if (!state || !contradicts(state, command)) continue;
    result = optimistic(result, command, now);
    pending.push(expectation);
  }
  return { snapshot: result, pending };
}

export function nextRepeat(mode: RepeatMode) {
  switch (mode) {
    case RepeatMode.CONTEXT:
      return RepeatMode.TRACK;
    case RepeatMode.TRACK:
      return RepeatMode.OFF;
    default:
      return RepeatMode.CONTEXT;
  }
}

export function formatPosition(ms: number) {
  const total = Math.max(0, Math.floor(ms / 1000));
  const hours = Math.floor(total / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const seconds = String(total % 60).padStart(2, "0");
  return hours
    ? `${hours}:${String(minutes).padStart(2, "0")}:${seconds}`
    : `${minutes}:${seconds}`;
}
