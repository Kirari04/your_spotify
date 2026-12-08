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
const endedDelay = 10_000;
const failureDelay = 60_000;

export function positionAt(snapshot: PlayerSnapshot | undefined, now: number) {
  const state = snapshot?.state;
  if (!state) return 0;
  const duration = state.item?.durationMs ?? 0;
  const elapsed = state.playing ? Math.max(0, now - snapshot.receivedAt) : 0;
  const position = state.progressMs + elapsed;
  return duration > 0 ? Math.min(position, duration) : position;
}

// pollDelay keeps reads sparse and checks again shortly after the track ends.
export function pollDelay(snapshot: PlayerSnapshot | undefined, now: number) {
  const state = snapshot?.state;
  if (!state) return idleDelay;
  if (!state.playing) return pausedDelay;
  const duration = state.item?.durationMs ?? 0;
  if (duration <= 0) return playingDelay;
  if (state.progressMs >= duration) return endedDelay;
  const remaining = duration - positionAt(snapshot, now);
  return Math.min(playingDelay, Math.max(minDelay, remaining + trackEndSlack));
}

// failureDelay returns false when only reconnecting or reloading can help.
export function failureDelayFor(error: unknown, now: number): number | false {
  const rpc = ConnectError.from(error);
  switch (rpc.code) {
    case Code.Unauthenticated:
    case Code.PermissionDenied:
    case Code.Unimplemented:
      return false;
    case Code.ResourceExhausted: {
      const [retry] = rpc.findDetails(SpotifyRetryAfterSchema);
      const until = retry?.until ? timestampDate(retry.until).getTime() : 0;
      return Math.max(failureDelay / 2, until - now + 1_000);
    }
    default:
      return failureDelay;
  }
}

export function needsReconnect(error: unknown) {
  const code = ConnectError.from(error).code;
  return code === Code.Unauthenticated || code === Code.PermissionDenied;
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
