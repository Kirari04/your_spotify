import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { describe, expect, it } from "vitest";

import {
  PlayerStateSchema,
  RepeatMode,
  SpotifyRetryAfterSchema,
} from "../gen/yourspotify/v1/playback_pb";
import {
  confirm,
  confirmWindow,
  expectationFor,
  failureDelayFor,
  followsUp,
  formatPosition,
  nextRepeat,
  optimistic,
  pollDelay,
  positionAt,
  type PlayerSnapshot,
  received,
} from "./playerState";

function snapshot(
  playing: boolean,
  progressMs: number,
  durationMs = 200_000,
): PlayerSnapshot {
  return {
    receivedAt: 1_000,
    state: create(PlayerStateSchema, {
      playing,
      progressMs,
      item: { durationMs },
      device: { name: "Desk", volumePercent: 40, supportsVolume: true },
    }),
  };
}

describe("player position", () => {
  it("advances only while playing and stops at the track end", () => {
    expect(positionAt(snapshot(true, 10_000), 4_000)).toBe(13_000);
    expect(positionAt(snapshot(false, 10_000), 4_000)).toBe(10_000);
    expect(positionAt(snapshot(true, 199_000), 9_000)).toBe(200_000);
    expect(positionAt(undefined, 9_000)).toBe(0);
  });

  it("formats elapsed time like Spotify", () => {
    expect(formatPosition(0)).toBe("0:00");
    expect(formatPosition(61_999)).toBe("1:01");
    expect(formatPosition(3_725_000)).toBe("1:02:05");
  });
});

describe("player polling", () => {
  it("polls sparsely and checks again right after the track ends", () => {
    expect(pollDelay(undefined, 0)).toBe(120_000);
    expect(pollDelay({ receivedAt: 0 }, 0)).toBe(120_000);
    expect(pollDelay(snapshot(false, 10_000), 1_000)).toBe(60_000);
    expect(pollDelay(snapshot(true, 10_000), 1_000)).toBe(60_000);
    expect(pollDelay(snapshot(true, 196_000), 1_000)).toBe(5_200);
    expect(pollDelay(snapshot(true, 199_500), 1_000)).toBe(2_000);
    // Spotify still reports the finished track.
    expect(pollDelay(snapshot(true, 200_000), 1_000)).toBe(10_000);
  });

  // Background imports share the request limits (300 an hour by default)
  // with every player read, so a tab left playing must leave most of them.
  it("reads at most 80 times an hour while one tab plays all the time", () => {
    const hour = 3_600_000;
    function readsPerHour(trackMs: number) {
      let reads = 0;
      for (let now = 0; now < hour; reads++) {
        const progressMs = now % trackMs;
        const reply: PlayerSnapshot = {
          receivedAt: now,
          state: create(PlayerStateSchema, {
            playing: true,
            progressMs,
            item: { durationMs: trackMs },
          }),
        };
        now += pollDelay(reply, now);
      }
      return reads;
    }
    expect(readsPerHour(210_000)).toBeLessThanOrEqual(80);
    // Short tracks add a read after each one.
    expect(readsPerHour(120_000)).toBeLessThanOrEqual(90);
    expect(readsPerHour(600_000)).toBeLessThanOrEqual(66);
  });

  // A stalled device can keep reporting the end of a track. Each reply
  // here is fresh from Spotify, so the tab must back off by itself.
  it("backs off while Spotify keeps reporting the same track end", () => {
    function reads(progressMs: number, until: number) {
      let count = 0;
      let previous: PlayerSnapshot | undefined;
      for (let now = 0; now < until; count++) {
        const state = create(PlayerStateSchema, {
          playing: true,
          progressMs,
          item: { id: "song", name: "Song", durationMs: 200_000 },
        });
        previous = received(previous, state, now);
        now += pollDelay(previous, now);
      }
      return count;
    }
    for (const progress of [199_500, 200_000, 180_000]) {
      expect(reads(progress, 600_000)).toBeLessThanOrEqual(14);
      expect(reads(progress, 3_600_000)).toBeLessThanOrEqual(64);
    }
  });

  it("reads right after a track end that Spotify reports on time", () => {
    const ending = received(
      undefined,
      create(PlayerStateSchema, {
        playing: true,
        progressMs: 199_500,
        item: { id: "song", name: "Song", durationMs: 200_000 },
      }),
      0,
    );
    expect(pollDelay(ending, 0)).toBe(2_000);
    const next = received(
      ending,
      create(PlayerStateSchema, {
        playing: true,
        progressMs: 1_500,
        item: { id: "next", name: "Next", durationMs: 200_000 },
      }),
      2_000,
    );
    expect(next.stalls).toBe(0);
    expect(pollDelay(next, 2_000)).toBe(60_000);
    // A repeated track starts again from the beginning.
    const repeated = received(
      ending,
      create(PlayerStateSchema, {
        playing: true,
        progressMs: 1_500,
        item: { id: "song", name: "Song", durationMs: 200_000 },
      }),
      2_000,
    );
    expect(repeated.stalls).toBe(0);
  });

  // Window focus reads the player again soon after a read that expected the
  // track to end. Spotify still plays that track, so it is not a stall.
  it("reads at the track end after a focus read before it", () => {
    const song = { id: "song", name: "Song", durationMs: 200_000 };
    const first = received(
      undefined,
      create(PlayerStateSchema, {
        playing: true,
        progressMs: 196_000,
        item: song,
      }),
      0,
    );
    expect(pollDelay(first, 0)).toBe(5_200);
    const focused = received(
      first,
      create(PlayerStateSchema, {
        playing: true,
        progressMs: 196_330,
        item: song,
      }),
      330,
    );
    expect(focused.stalls).toBe(0);
    expect(pollDelay(focused, 330)).toBe(4_870);
    // A stalled reply after the end still backs off, and a focus read
    // before the next expected end keeps the count.
    const stalled = received(
      focused,
      create(PlayerStateSchema, {
        playing: true,
        progressMs: 200_000,
        item: song,
      }),
      5_200,
    );
    expect(stalled.stalls).toBe(1);
    const again = received(
      stalled,
      create(PlayerStateSchema, {
        playing: true,
        progressMs: 200_000,
        item: song,
      }),
      5_530,
    );
    expect(again.stalls).toBe(2);
    expect(pollDelay(again, 5_530)).toBe(40_000);
  });

  it("does not count a short track playing again as a stall", () => {
    const song = { id: "song", name: "Song", durationMs: 20_000 };
    const at = (progressMs: number, repeat = RepeatMode.OFF) =>
      create(PlayerStateSchema, {
        playing: true,
        progressMs,
        item: song,
        repeat,
      });
    // Restarted from another app after the end the previous read expected.
    const ending = received(undefined, at(19_000), 0);
    const restarted = received(ending, at(1_000), 2_200);
    expect(restarted.stalls).toBe(0);
    expect(pollDelay(restarted, 2_200)).toBe(20_200);
    // An identical sample one full track later is also consistent with a
    // frozen device, even with repeat enabled. Keep those reads bounded.
    let previous = received(undefined, at(1_200, RepeatMode.TRACK), 0);
    for (const now of [20_000, 40_000, 80_000]) {
      previous = received(previous, at(1_200, RepeatMode.TRACK), now);
    }
    expect(previous.stalls).toBe(3);
    expect(pollDelay(previous, 80_000)).toBe(60_000);
    // Sought back within the same track.
    expect(received(ending, at(5_000), 2_200).stalls).toBe(0);
  });

  it("stops for missing access and waits out Spotify rate limits", () => {
    for (const code of [
      Code.Unauthenticated,
      Code.PermissionDenied,
      Code.Unimplemented,
    ]) {
      expect(failureDelayFor(new ConnectError("", code), 0)).toBe(false);
    }
    const limited = new ConnectError(
      "Spotify is rate limiting requests.",
      Code.ResourceExhausted,
      undefined,
      [
        {
          desc: SpotifyRetryAfterSchema,
          value: { until: timestampFromDate(new Date(120_000)) },
        },
      ],
    );
    expect(failureDelayFor(limited, 10_000)).toBe(111_000);
    expect(
      failureDelayFor(new ConnectError("", Code.ResourceExhausted), 0),
    ).toBe(30_000);
    expect(failureDelayFor(new ConnectError("", Code.Unavailable), 0)).toBe(
      60_000,
    );
  });

  it("follows up a command after a passing failure but not a block", () => {
    expect(followsUp(null)).toBe(true);
    expect(followsUp(new ConnectError("", Code.Unavailable))).toBe(true);
    for (const code of [
      Code.ResourceExhausted,
      Code.Unauthenticated,
      Code.PermissionDenied,
    ]) {
      expect(followsUp(new ConnectError("", code))).toBe(false);
    }
  });
});

describe("optimistic player commands", () => {
  it("freezes the position on pause and moves it on seek", () => {
    const paused = optimistic(
      snapshot(true, 10_000),
      { case: "pause", value: true },
      3_000,
    );
    expect(paused.state?.playing).toBe(false);
    expect(paused.state?.progressMs).toBe(12_000);
    expect(paused.receivedAt).toBe(3_000);

    const seeked = optimistic(
      snapshot(false, 10_000),
      { case: "seekPositionMs", value: 90_000 },
      3_000,
    );
    expect(positionAt(seeked, 9_000)).toBe(90_000);
  });

  it("updates toggles and volume, and leaves skips to Spotify", () => {
    const base = snapshot(true, 0);
    expect(
      optimistic(base, { case: "shuffle", value: true }, 0).state?.shuffle,
    ).toBe(true);
    expect(
      optimistic(base, { case: "volumePercent", value: 0 }, 0).state?.device
        ?.volumePercent,
    ).toBe(0);
    expect(optimistic(base, { case: "next", value: true }, 5_000)).toBe(base);
  });

  it("cycles repeat through all, one and off", () => {
    expect(nextRepeat(RepeatMode.OFF)).toBe(RepeatMode.CONTEXT);
    expect(nextRepeat(RepeatMode.CONTEXT)).toBe(RepeatMode.TRACK);
    expect(nextRepeat(RepeatMode.TRACK)).toBe(RepeatMode.OFF);
  });
});

describe("command confirmation", () => {
  const pause = { case: "pause", value: true } as const;

  it("keeps an accepted pause over a read from before Spotify applied it", () => {
    const expectations = [{ command: pause, until: confirmWindow }];
    // Another tab cached this read while the pause was applying.
    const stale = snapshot(true, 50_000);
    const shown = confirm(stale, expectations, 1_900);
    expect(shown.snapshot.state?.playing).toBe(false);
    expect(shown.snapshot.state?.progressMs).toBe(50_900);
    expect(shown.pending).toEqual(expectations);

    // A read that shows the pause confirms it.
    const settled = confirm(snapshot(false, 51_000), expectations, 2_000);
    expect(settled.snapshot.state?.playing).toBe(false);
    expect(settled.pending).toEqual([]);
  });

  it("trusts reads once the confirmation window passed", () => {
    const expectations = [{ command: pause, until: confirmWindow }];
    const late = confirm(snapshot(true, 50_000), expectations, confirmWindow);
    expect(late.snapshot.state?.playing).toBe(true);
    expect(late.pending).toEqual([]);
  });

  it("expects a skip to leave the track it was sent from", () => {
    const playing = snapshot(true, 50_000);
    const next = expectationFor(
      { case: "next", value: true },
      playing.state,
      2_500,
    );
    expect(next.until).toBe(2_500 + confirmWindow);
    expect(next.before?.progressMs).toBe(50_000);
    // A read from before Spotify skipped keeps the skip unconfirmed, but
    // shows the track Spotify reports.
    const stale = { ...snapshot(true, 51_400), receivedAt: 3_400 };
    const shown = confirm(stale, [next], 3_400);
    expect(shown.pending).toEqual([next]);
    expect(shown.snapshot.state?.progressMs).toBe(51_400);
    // Any other track confirms it.
    const skipped = snapshot(true, 1_000);
    skipped.state!.item!.id = "other";
    expect(confirm(skipped, [next], 3_400).pending).toEqual([]);
    // Previous can restart the same track.
    const previous = {
      ...next,
      command: { case: "previous", value: true } as const,
    };
    expect(confirm(snapshot(true, 900), [previous], 3_400).pending).toEqual([]);
  });

  it("checks only results it can predict", () => {
    const expectations = [
      { command: { case: "next", value: true } as const, until: 10_000 },
      { command: { case: "shuffle", value: true } as const, until: 10_000 },
    ];
    const shown = confirm(snapshot(true, 50_000), expectations, 1_000);
    expect(shown.snapshot.state?.shuffle).toBe(true);
    expect(shown.pending.map((e) => e.command.case)).toEqual(["shuffle"]);
  });
});
