import { create, toBinary } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { type BrowserContext, expect, test, type Page } from "@playwright/test";

import {
  QueueProgressSchema,
  SpotifyRetryAfterSchema,
} from "../src/gen/yourspotify/v1/playback_pb";

const trackId = (index: number) => index.toString().padStart(22, "a");
const songId = trackId(7);

type Failure = {
  status: number;
  code: string;
  message: string;
  details?: unknown[];
};
type Call = { method: string; request: Record<string, unknown> };

function playerState(overrides: Record<string, unknown> = {}) {
  return {
    device: {
      name: "Kitchen speaker",
      type: "Speaker",
      volumePercent: 40,
      supportsVolume: true,
    },
    playing: true,
    progressMs: 61_000,
    item: {
      kind: "PLAYER_ITEM_KIND_TRACK",
      id: songId,
      name: "Fixture Song",
      artists: [{ id: trackId(8), name: "Fixture Artist" }],
      albumName: "Fixture Album",
      durationMs: 200_000,
      spotifyUrl: `https://open.spotify.com/track/${songId}`,
    },
    shuffle: false,
    repeat: "REPEAT_MODE_OFF",
    disallows: {},
    ...overrides,
  };
}

async function fixture(
  page: Page | BrowserContext,
  options: {
    player?: Record<string, unknown> | null;
    playerFailure?: Failure;
    controlFailure?: Failure;
    queueFailure?: Failure;
    // Reads after a command that still show the state from before it.
    staleReads?: number;
    // Replaces the reply to the read with this 1-based number.
    reply?: (
      read: number,
    ) => { state?: Record<string, unknown> } | Failure | undefined;
    beforeCommand?: (request: Call["request"]) => Promise<void>;
    // The state after Spotify accepts a command, if not the default.
    afterCommand?: (
      state: Record<string, unknown> | null,
    ) => Record<string, unknown> | null;
  } = {},
) {
  const calls: Call[] = [];
  let state = options.player === undefined ? playerState() : options.player;
  let stale: { state: typeof state; reads: number } | undefined;
  const items = Array.from({ length: 3 }, (_, index) => ({
    id: trackId(index + 1),
    name: `Track ${index + 1}`,
    total: { listens: "3" },
  }));
  await page.route("**/api/**", async (route) => {
    const method = route.request().url().split("/").at(-1)!;
    const request = (route.request().postDataJSON() ?? {}) as Record<
      string,
      unknown
    >;
    calls.push({ method, request });
    switch (method) {
      case "GetSession":
        return route.fulfill({
          json: {
            user: {
              id: "owner",
              displayName: "Listener",
              timezone: "UTC",
              spotifyOauthAvailable: true,
            },
          },
        });
      case "GetPreferences":
        return route.fulfill({ json: { preferences: {} } });
      case "ListHistory":
        return route.fulfill({
          json: {
            listens: items.map((item, index) => ({
              id: String(index + 1),
              trackId: item.id,
              trackName: item.name,
              playedAt: new Date().toISOString(),
              durationMs: 180_000,
            })),
          },
        });
      case "GetTop":
        return route.fulfill({ json: { items } });
      case "GetItem":
        return route.fulfill({
          json: { item: { id: songId, name: "Fixture Song" } },
        });
      case "GetPlayer": {
        const scripted = options.reply?.(
          calls.filter((call) => call.method === "GetPlayer").length,
        );
        if (scripted && "status" in scripted) {
          return route.fulfill({ status: scripted.status, json: scripted });
        }
        if (scripted) return route.fulfill({ json: scripted });
        if (options.playerFailure) {
          return route.fulfill({
            status: options.playerFailure.status,
            json: options.playerFailure,
          });
        }
        if (stale && stale.reads-- > 0) {
          return route.fulfill({
            json: stale.state ? { state: stale.state } : {},
          });
        }
        return route.fulfill({ json: state ? { state } : {} });
      }
      case "ControlPlayer":
        await options.beforeCommand?.(request);
        if (options.controlFailure) {
          return route.fulfill({
            status: options.controlFailure.status,
            json: options.controlFailure,
          });
        }
        stale = { state, reads: options.staleReads ?? 0 };
        if (options.afterCommand) {
          state = options.afterCommand(state);
        } else {
          if (state && "pause" in request) state = { ...state, playing: false };
          if (state && "resume" in request) state = { ...state, playing: true };
        }
        return route.fulfill({ json: {} });
      case "QueueTracks":
        if (options.queueFailure) {
          return route.fulfill({
            status: options.queueFailure.status,
            json: options.queueFailure,
          });
        }
        return route.fulfill({
          json: { queuedCount: (request.trackIds as string[]).length },
        });
      default:
        return route.fulfill({ status: 501, json: { code: "unimplemented" } });
    }
  });
  return (method: string) =>
    calls.filter((call) => call.method === method).map((call) => call.request);
}

function detail(schema: typeof QueueProgressSchema, value: object): unknown;
function detail(schema: typeof SpotifyRetryAfterSchema, value: object): unknown;
function detail(
  schema: typeof QueueProgressSchema | typeof SpotifyRetryAfterSchema,
  value: object,
) {
  return {
    type: schema.typeName,
    value: Buffer.from(
      // oxlint-disable-next-line typescript/no-explicit-any
      toBinary(schema as any, create(schema as any, value)),
    ).toString("base64"),
  };
}

for (const colorScheme of ["dark", "light"] as const) {
  test(`shows and controls the active Spotify playback in ${colorScheme} mode`, async ({
    page,
  }) => {
    await page.emulateMedia({ colorScheme, reducedMotion: "reduce" });
    const calls = await fixture(page);
    await page.goto("/history");
    const player = page.getByRole("region", { name: "Spotify player" });
    await expect(player.getByText("Fixture Song")).toBeVisible();
    await expect(player.getByText("Fixture Artist")).toBeVisible();
    await expect(player.getByText("Kitchen speaker")).toBeVisible();
    await expect(player.getByText("3:20")).toBeVisible();
    await expect(player.getByText(/^1:0\d$/)).toBeVisible();
    await expect(
      player.getByRole("link", { name: "Open in Spotify" }),
    ).toHaveAttribute("href", `https://open.spotify.com/track/${songId}`);
    const background = await player.evaluate(
      (element) => getComputedStyle(element).backgroundImage,
    );
    expect(background).toContain("gradient");

    await player.getByRole("button", { name: "Pause", exact: true }).click();
    await expect(
      player.getByRole("button", { name: "Play", exact: true }),
    ).toBeVisible();
    await expect
      .poll(() => calls("ControlPlayer"))
      .toStrictEqual([{ pause: true }]);

    await player.getByRole("button", { name: "Next track" }).click();
    await expect
      .poll(() => calls("ControlPlayer").at(-1))
      .toStrictEqual({ next: true });

    const shuffle = player.getByRole("button", { name: "Shuffle" });
    await expect(shuffle).toHaveAttribute("aria-pressed", "false");
    await shuffle.click();
    await expect
      .poll(() => calls("ControlPlayer").at(-1))
      .toStrictEqual({ shuffle: true });

    await player.getByRole("button", { name: "Repeat off" }).click();
    await expect
      .poll(() => calls("ControlPlayer").at(-1))
      .toStrictEqual({ repeat: "REPEAT_MODE_CONTEXT" });

    // Several arrow presses send a single seek once the user settles.
    const seek = player.getByRole("slider", { name: "Seek" });
    await expect(seek).toBeEnabled();
    const before = calls("ControlPlayer").length;
    await seek.focus();
    await seek.press("Home");
    await seek.press("ArrowRight");
    await seek.press("ArrowRight");
    await expect
      .poll(() => calls("ControlPlayer").slice(before))
      .toStrictEqual([{ seekPositionMs: 2000 }]);
    await expect(seek).toHaveAttribute("aria-valuetext", /^0:0\d of 3:20$/);

    await player.getByRole("link", { name: "Fixture Song" }).click();
    await expect(page).toHaveURL(new RegExp(`/song/${songId}$`));
  });
}

test("keeps an accepted pause in every tab while Spotify still reports playback", async ({
  context,
}) => {
  // The first tab reads for both, and its read after the command arrives
  // before Spotify applies the pause.
  const calls = await fixture(context, { staleReads: 1 });
  const pages = [await context.newPage(), await context.newPage()];
  const players = pages.map((page) =>
    page.getByRole("region", { name: "Spotify player" }),
  );
  for (const [index, page] of pages.entries()) {
    await page.goto("/history");
    await expect(
      players[index].getByRole("button", { name: "Pause", exact: true }),
    ).toBeVisible();
  }
  const reads = calls("GetPlayer").length;
  expect(reads).toBe(1);

  await players[1].getByRole("button", { name: "Pause", exact: true }).click();
  await expect.poll(() => calls("GetPlayer").length).toBe(reads + 1);
  await pages[0].waitForTimeout(300);
  for (const player of players) {
    await expect(
      player.getByRole("button", { name: "Play", exact: true }),
    ).toBeVisible();
  }

  // The reading tab reads again once the confirmation window ends, and
  // both tabs show the pause that Spotify now reports.
  await expect
    .poll(() => calls("GetPlayer").length, { timeout: 10_000 })
    .toBe(reads + 2);
  await pages[0].waitForTimeout(300);
  for (const player of players) {
    await expect(
      player.getByRole("button", { name: "Play", exact: true }),
    ).toBeVisible();
  }
  expect(calls("GetPlayer")).toHaveLength(reads + 2);
});

test("reads at the track end after a window focus read just before it", async ({
  page,
}) => {
  await page.clock.install();
  const ending = playerState({ progressMs: 196_000 });
  const item = ending.item as Record<string, unknown>;
  const calls = await fixture(page, {
    reply: (read) => {
      // The focus read 330 ms later shows the same track playing on.
      if (read === 1) return { state: ending };
      if (read === 2) return { state: { ...ending, progressMs: 196_330 } };
      return {
        state: {
          ...ending,
          progressMs: 1_000,
          item: { ...item, id: trackId(9), name: "Second Song" },
        },
      };
    },
  });
  await page.goto("/history");
  const player = page.getByRole("region", { name: "Spotify player" });
  await expect(player.getByText("Fixture Song")).toBeVisible();
  await page.clock.runFor(330);
  await page.evaluate(() => {
    document.dispatchEvent(new Event("visibilitychange"));
    window.dispatchEvent(new Event("visibilitychange"));
  });
  await expect.poll(() => calls("GetPlayer").length).toBe(2);
  // The track ends 3.67 seconds later and is read right after.
  await page.clock.runFor(6_000);
  await expect(player.getByText("Second Song")).toBeVisible();
  expect(calls("GetPlayer")).toHaveLength(3);
});

test("keeps checking the track boundary after a same-track repeat", async ({
  page,
}) => {
  await page.clock.install();
  const state = playerState({
    progressMs: 19_000,
    repeat: "REPEAT_MODE_TRACK",
  });
  const item = {
    ...(state.item as Record<string, unknown>),
    durationMs: 20_000,
  };
  const calls = await fixture(page, {
    reply: (read) => ({
      state: {
        ...state,
        progressMs: read === 1 ? 19_000 : read === 3 ? 3_000 : 1_000,
        item:
          read > 3 ? { ...item, id: trackId(9), name: "Second Song" } : item,
      },
    }),
  });
  await page.goto("/history");
  const player = page.getByRole("region", { name: "Spotify player" });
  const seek = player.getByRole("slider", { name: "Seek" });
  await expect(seek).toHaveAttribute("aria-valuetext", "0:19 of 0:20");
  await page.clock.runFor(2_500);
  await expect(seek).toHaveAttribute("aria-valuetext", /^0:0[12] of 0:20$/);
  // The repeated track ends in 19 seconds. Count its next reply as a stall
  // only if playback has stopped making progress.
  await page.clock.runFor(21_000);
  await expect.poll(() => calls("GetPlayer")).toHaveLength(3);
  await expect(seek).toHaveAttribute("aria-valuetext", /^0:0[34] of 0:20$/);
  await page.clock.runFor(19_000);
  await expect(player.getByText("Second Song")).toBeVisible();
  expect(calls("GetPlayer")).toHaveLength(4);
});

for (const failure of ["unavailable", "resource_exhausted"] as const) {
  test(`expires an accepted pause after a ${failure} verification`, async ({
    page,
  }) => {
    await page.clock.install();
    let commanded = false;
    const calls = await fixture(page, {
      // Spotify accepts the pause, but the device keeps playing.
      afterCommand: (state) => {
        commanded = true;
        return state;
      },
      reply: () =>
        commanded
          ? {
              status: failure === "unavailable" ? 503 : 429,
              code: failure,
              message: "Try again.",
              details:
                failure === "resource_exhausted"
                  ? [
                      detail(SpotifyRetryAfterSchema, {
                        until: timestampFromDate(
                          new Date(Date.now() + 120_000),
                        ),
                      }),
                    ]
                  : undefined,
            }
          : undefined,
    });
    await page.goto("/history");
    const player = page.getByRole("region", { name: "Spotify player" });
    const pause = player.getByRole("button", { name: "Pause", exact: true });
    await expect(pause).toBeVisible();
    const reads = calls("GetPlayer").length;
    await pause.click();
    await expect(
      player.getByRole("button", { name: "Play", exact: true }),
    ).toBeVisible();
    await expect
      .poll(() => calls("ControlPlayer"))
      .toStrictEqual([{ pause: true }]);
    await page.clock.runFor(1_500);
    await expect.poll(() => calls("GetPlayer")).toHaveLength(reads + 1);
    await page.clock.runFor(4_000);
    // The optimistic display expires even if the follow-up fails or has to wait.
    await expect(pause).toBeVisible();
    const expected = reads + (failure === "unavailable" ? 2 : 1);
    await expect.poll(() => calls("GetPlayer")).toHaveLength(expected);
    await page.clock.runFor(20_000);
    expect(calls("GetPlayer")).toHaveLength(expected);
  });
}

for (const command of ["Next", "Previous"] as const) {
  test(`reads once more when the read after ${command} still shows the old track`, async ({
    page,
  }) => {
    await page.clock.install();
    const calls = await fixture(page, {
      staleReads: 1,
      afterCommand: (state) =>
        state && {
          ...state,
          progressMs: 0,
          item: {
            ...(state.item as Record<string, unknown>),
            id: trackId(9),
            name: "Second Song",
          },
        },
    });
    await page.goto("/history");
    const player = page.getByRole("region", { name: "Spotify player" });
    await expect(player.getByText("Fixture Song")).toBeVisible();
    const reads = calls("GetPlayer").length;
    await player.getByRole("button", { name: `${command} track` }).click();
    await expect
      .poll(() => calls("ControlPlayer"))
      .toStrictEqual([{ [command.toLowerCase()]: true }]);
    await page.clock.runFor(1_500);
    await expect.poll(() => calls("GetPlayer")).toHaveLength(reads + 1);
    await expect(player.getByText("Fixture Song")).toBeVisible();
    await page.clock.runFor(4_000);
    await expect(player.getByText("Second Song")).toBeVisible();
    await page.clock.runFor(20_000);
    expect(calls("GetPlayer")).toHaveLength(reads + 2);
  });
}

test("verifies the final track when rapid skips first show the intermediate track", async ({
  page,
}) => {
  await page.clock.install();
  let releaseFirstSkip!: () => void;
  const firstSkip = new Promise<void>((resolve) => {
    releaseFirstSkip = resolve;
  });
  const state = playerState();
  const tracks = ["Second Song", "Third Song"].map((name, index) => ({
    ...state,
    progressMs: 0,
    item: { ...state.item, id: trackId(9 + index), name },
  }));
  const calls = await fixture(page, {
    beforeCommand: () => firstSkip,
    staleReads: 1,
    afterCommand: () => tracks.shift()!,
  });
  await page.goto("/history");
  const player = page.getByRole("region", { name: "Spotify player" });
  await expect(player.getByText("Fixture Song")).toBeVisible();
  const next = player.getByRole("button", { name: "Next track" });
  await next.dblclick();
  await expect.poll(() => calls("ControlPlayer")).toHaveLength(1);
  releaseFirstSkip();
  await expect
    .poll(() => calls("ControlPlayer"))
    .toStrictEqual([{ next: true }, { next: true }]);
  await page.clock.runFor(1_500);
  await expect(player.getByText("Second Song")).toBeVisible();
  expect(calls("GetPlayer")).toHaveLength(2);
  await page.clock.runFor(4_000);
  await expect(player.getByText("Third Song")).toBeVisible();
  await page.clock.runFor(20_000);
  expect(calls("GetPlayer")).toHaveLength(3);
});

for (const command of ["Next track", "Shuffle"] as const) {
  test(`expires a pause while ${command} is still pending`, async ({
    page,
  }) => {
    await page.clock.install();
    let releaseCommand!: () => void;
    const pending = new Promise<void>((resolve) => {
      releaseCommand = resolve;
    });
    const calls = await fixture(page, {
      beforeCommand: (request) =>
        "pause" in request ? Promise.resolve() : pending,
      reply: (read) =>
        read === 2
          ? { status: 503, code: "unavailable", message: "Try again." }
          : undefined,
      afterCommand: (state) =>
        state && { ...state, shuffle: command === "Shuffle" },
    });
    await page.goto("/history");
    const player = page.getByRole("region", { name: "Spotify player" });
    const pause = player.getByRole("button", { name: "Pause", exact: true });
    const verification = page.waitForResponse(
      (response) =>
        response.url().endsWith("/GetPlayer") && response.status() === 503,
    );
    await pause.click();
    await expect
      .poll(() => calls("ControlPlayer"))
      .toStrictEqual([{ pause: true }]);
    await page.clock.runFor(1_500);
    await verification;
    const play = player.getByRole("button", { name: "Play", exact: true });
    await expect(play).toBeVisible();

    await player.getByRole("button", { name: command, exact: true }).click();
    await expect.poll(() => calls("ControlPlayer")).toHaveLength(2);
    await expect(play).toBeVisible();
    await page.clock.runFor(3_000);
    await expect(pause).toBeVisible();
    await expect(player).toHaveAttribute("aria-busy", "true");
    if (command === "Shuffle") {
      await expect(
        player.getByRole("button", { name: "Shuffle", pressed: true }),
      ).toBeVisible();
    }
    expect(calls("GetPlayer")).toHaveLength(2);

    releaseCommand();
    await page.clock.runFor(1_500);
    await expect.poll(() => calls("GetPlayer")).toHaveLength(3);
    await expect(pause).toBeVisible();
  });
}

test("hides the player with no active device and never polls shared pages", async ({
  page,
}) => {
  const calls = await fixture(page, { player: null });
  await page.goto("/history");
  await expect.poll(() => calls("GetPlayer").length).toBeGreaterThan(0);
  await expect(
    page.getByRole("region", { name: "Spotify player" }),
  ).toHaveCount(0);

  const reads = calls("GetPlayer").length;
  await page.goto("/share/fixture-share?period=all");
  await expect.poll(() => calls("GetShareInfo").length).toBeGreaterThan(0);
  await page.waitForTimeout(300);
  expect(calls("GetPlayer")).toHaveLength(reads);
  await expect(
    page.getByRole("region", { name: "Spotify player" }),
  ).toHaveCount(0);
});

test("explains Premium and device restrictions without retrying commands", async ({
  page,
}) => {
  const calls = await fixture(page, {
    player: playerState({ disallows: { skippingPrev: true } }),
    controlFailure: {
      status: 403,
      code: "permission_denied",
      message: "Spotify Premium is required to control playback from here.",
    },
  });
  await page.goto("/history");
  const player = page.getByRole("region", { name: "Spotify player" });
  await expect(
    player.getByRole("button", { name: "Previous track" }),
  ).toBeDisabled();
  await player.getByRole("button", { name: "Pause", exact: true }).click();
  await expect(player.getByRole("alert")).toContainText("Spotify Premium");
  // The optimistic pause rolls back when Spotify refuses the command.
  await expect(
    player.getByRole("button", { name: "Pause", exact: true }),
  ).toBeVisible();
  expect(calls("ControlPlayer")).toHaveLength(1);
});

test("disables every control for a restricted device", async ({ page }) => {
  await fixture(page, {
    player: playerState({
      device: { name: "Car", type: "Automobile", restricted: true },
    }),
  });
  await page.goto("/history");
  const player = page.getByRole("region", { name: "Spotify player" });
  await expect(player.getByText("does not allow remote control")).toBeVisible();
  for (const name of ["Pause", "Next track", "Previous track", "Shuffle"]) {
    await expect(
      player.getByRole("button", { name, exact: true }),
    ).toBeDisabled();
  }
  await expect(player.getByRole("slider", { name: "Volume" })).toHaveCount(0);
});

test("offers one dismissible reconnect when the grant lacks player access", async ({
  page,
}) => {
  const calls = await fixture(page, {
    playerFailure: {
      status: 401,
      code: "unauthenticated",
      message: "Reconnect Spotify to show and control your playback here.",
    },
  });
  await page.goto("/history");
  const prompt = page.getByRole("complementary", { name: "Spotify player" });
  await expect(prompt.getByRole("link", { name: "Reconnect" })).toHaveAttribute(
    "href",
    "/oauth/spotify",
  );
  await expect(page.locator("[data-listen-id='1']")).toBeVisible();
  await prompt
    .getByRole("button", { name: "Dismiss player reconnect message" })
    .click();
  await expect(prompt).toHaveCount(0);
  const reads = calls("GetPlayer").length;
  await page.reload();
  await expect(page.locator("[data-listen-id='1']")).toBeVisible();
  await expect.poll(() => calls("GetPlayer").length).toBeGreaterThan(reads);
  await expect(
    page.getByRole("complementary", { name: "Spotify player" }),
  ).toHaveCount(0);
  // Polling stops until the user reconnects.
  await page.waitForTimeout(500);
  expect(calls("GetPlayer").length).toBe(reads + 1);
});

test("waits out a Spotify rate limit before reading the player again", async ({
  page,
}) => {
  await page.clock.install();
  const calls = await fixture(page, {
    playerFailure: {
      status: 429,
      code: "resource_exhausted",
      message: "Spotify is rate limiting requests.",
      details: [
        detail(SpotifyRetryAfterSchema, {
          until: timestampFromDate(new Date(Date.now() + 120_000)),
        }),
      ],
    },
  });
  await page.goto("/history");
  await expect.poll(() => calls("GetPlayer").length).toBe(1);
  await page.clock.runFor(90_000);
  expect(calls("GetPlayer")).toHaveLength(1);
  await expect(page.getByRole("alert")).toHaveCount(0);
});

test("adds history and chart songs to the Spotify queue", async ({ page }) => {
  const calls = await fixture(page);
  await page.goto("/history");
  const first = page.locator("[data-listen-id='1']");
  await first.press("Space");
  await page.locator("[data-listen-id='3']").press("Control+Space");
  await page.locator("[data-listen-id='3']").press("Shift+F10");
  await page.getByRole("menuitem", { name: "Add to queue" }).click();
  await expect(
    page.getByText("Added 2 tracks to your Spotify queue."),
  ).toBeVisible();
  expect(calls("QueueTracks")).toStrictEqual([
    { trackIds: [trackId(1), trackId(3)] },
  ]);
  // Playback reads again after Spotify accepts the change.
  const reads = calls("GetPlayer").length;
  await expect.poll(() => calls("GetPlayer").length).toBeGreaterThan(reads);

  await page.goto("/top/songs");
  await page
    .getByRole("button", { name: "Options for Track 2", exact: true })
    .press("Enter");
  await page.getByRole("menuitem", { name: "Add to queue" }).press("Enter");
  await expect(page.getByText("Added to your Spotify queue.")).toBeVisible();
  expect(calls("QueueTracks").at(-1)).toStrictEqual({ trackIds: [trackId(2)] });
});

test("reports how much of an interrupted queue request Spotify confirmed", async ({
  page,
}) => {
  const calls = await fixture(page, {
    queueFailure: {
      status: 503,
      code: "unavailable",
      message: "Spotify confirmed 1 queued tracks. Spotify could not confirm.",
      details: [
        detail(QueueProgressSchema, { queuedCount: 1, outcomeUncertain: true }),
      ],
    },
  });
  await page.goto("/history");
  await page.locator("[data-listen-id='1']").press("Space");
  await page.locator("[data-listen-id='2']").press("Shift+Space");
  await page.locator("[data-listen-id='2']").press("Shift+F10");
  await page.getByRole("menuitem", { name: "Add to queue" }).click();
  await expect(page.getByRole("alert").first()).toContainText(
    "Added 1 of 2 tracks to your Spotify queue. Spotify could not confirm the queue.",
  );
  expect(calls("QueueTracks")).toHaveLength(1);
});

async function touchInput(page: Page) {
  const session = await page.context().newCDPSession(page);
  return (
    type: "touchStart" | "touchMove" | "touchEnd" | "touchCancel",
    point?: { x: number; y: number },
  ) =>
    session.send("Input.dispatchTouchEvent", {
      type,
      touchPoints: point ? [point] : [],
    });
}

test.describe("phone player", () => {
  test.use({
    hasTouch: true,
    isMobile: true,
    viewport: { width: 360, height: 720 },
  });

  test("sits above the navigation and expands to full controls", async ({
    page,
  }) => {
    const calls = await fixture(page);
    await page.goto("/history");
    const player = page.getByRole("region", { name: "Spotify player" });
    await expect(player.getByText("Fixture Song")).toBeVisible();
    const bar = (await player.boundingBox())!;
    const navigation = (await page
      .getByRole("navigation", { name: "Main" })
      .boundingBox())!;
    expect(bar.x).toBeGreaterThanOrEqual(0);
    expect(bar.x + bar.width).toBeLessThanOrEqual(360);
    expect(bar.y + bar.height).toBeLessThanOrEqual(navigation.y);
    await expect(player.getByRole("slider", { name: "Seek" })).toBeHidden();

    await player.getByRole("button", { name: "Pause", exact: true }).tap();
    await expect
      .poll(() => calls("ControlPlayer"))
      .toStrictEqual([{ pause: true }]);

    await player.getByRole("button", { name: "Expand player" }).tap();
    const sheet = page.getByRole("dialog", { name: "Now playing" });
    await expect(sheet.getByRole("slider", { name: "Seek" })).toBeVisible();
    await expect(sheet.getByRole("slider", { name: "Volume" })).toBeVisible();
    const box = (await sheet.boundingBox())!;
    expect(box.width).toBeLessThanOrEqual(360);
    await sheet.getByRole("button", { name: "Previous track" }).tap();
    await expect
      .poll(() => calls("ControlPlayer").at(-1))
      .toStrictEqual({ previous: true });
    await sheet.getByRole("button", { name: "Close player" }).tap();
    await expect(sheet).toHaveCount(0);
  });

  test("opens with a swipe up and follows a swipe down from the header", async ({
    page,
  }) => {
    await page.emulateMedia({ reducedMotion: "no-preference" });
    const calls = await fixture(page);
    await page.goto("/history");
    const compact = page.getByRole("region", { name: "Spotify player" });
    const artwork = compact.getByRole("button", { name: "Open player" });
    const expand = compact.getByRole("button", { name: "Expand player" });
    await expect(artwork).toBeVisible();
    const cover = (await artwork.boundingBox())!;
    const touch = await touchInput(page);
    const x = cover.x + cover.width / 2;
    const y = cover.y + cover.height / 2;
    await touch("touchStart", { x, y });
    await touch("touchMove", { x, y: y - 100 });
    await touch("touchEnd");

    const sheet = page.getByRole("dialog", { name: "Now playing" });
    await expect(sheet).toBeVisible();
    await expect(sheet).toHaveCSS("animation-name", /player-sheet-in/);
    await expect.poll(async () => (await sheet.boundingBox())?.y).toBe(0);
    const header = (await sheet
      .getByRole("heading", { name: "Now playing" })
      .boundingBox())!;
    const start = { x: header.x + header.width / 2, y: header.y + 8 };
    for (const distance of [32, 96]) {
      await touch("touchStart", start);
      await touch("touchMove", { ...start, y: start.y + distance });
      await expect
        .poll(async () => (await sheet.boundingBox())?.y)
        .toBe(distance);
      await touch("touchEnd");
      if (distance === 32) {
        await expect.poll(async () => (await sheet.boundingBox())?.y).toBe(0);
      }
    }

    await expect(sheet).toHaveCount(0);
    await expect(expand).toBeFocused();
    expect(calls("ControlPlayer")).toHaveLength(0);
  });

  test("scrubs by touch and sends only the released position with reduced motion", async ({
    page,
  }) => {
    await page.emulateMedia({ reducedMotion: "reduce" });
    await page.clock.install();
    const calls = await fixture(page, {
      player: playerState({ playing: false }),
    });
    await page.goto("/history");
    await page.getByRole("button", { name: "Expand player" }).tap();
    const sheet = page.getByRole("dialog", { name: "Now playing" });
    await expect(sheet).toHaveCSS("animation-name", "none");
    const seek = sheet.getByRole("slider", { name: "Seek" });
    const track = (await sheet.locator(".player-slider").boundingBox())!;
    const at = (fraction: number) => ({
      x: track.x + track.width * fraction,
      y: track.y + track.height / 2,
    });
    const touch = await touchInput(page);
    await touch("touchStart", at(0.35));
    await touch("touchMove", at(0.5));
    await expect(seek).toHaveAttribute("aria-valuetext", /^1:4\d of 3:20$/);
    await touch("touchCancel");
    await expect(seek).toHaveAttribute("aria-valuetext", "1:01 of 3:20");
    await page.clock.runFor(450);
    expect(calls("ControlPlayer")).toHaveLength(0);

    await touch("touchStart", at(0.35));
    for (const fraction of [0.55, 0.75]) {
      await touch("touchMove", at(fraction));
    }
    await expect(seek).toHaveAttribute("aria-valuetext", /^2:[23]\d of 3:20$/);
    expect(calls("ControlPlayer")).toHaveLength(0);
    await touch("touchEnd");
    await expect.poll(() => calls("ControlPlayer").length).toBe(1);
    const position = calls("ControlPlayer")[0]?.seekPositionMs;
    expect(position).toBeGreaterThanOrEqual(145_000);
    expect(position).toBeLessThanOrEqual(155_000);
    await expect(sheet).toBeVisible();
  });

  test("scrolls the full player on a short screen without dismissing it", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 360, height: 320 });
    await page.emulateMedia({ reducedMotion: "reduce" });
    await fixture(page);
    await page.goto("/history");
    await page.getByRole("button", { name: "Expand player" }).tap();
    const sheet = page.getByRole("dialog", { name: "Now playing" });
    const cover = (await sheet.locator(".player-sheet-cover").boundingBox())!;
    expect(cover.height).toBeCloseTo(cover.width, 0);
    const touch = await touchInput(page);
    const x = cover.x + cover.width / 2;
    const y = cover.y + cover.height / 2;
    await touch("touchStart", { x, y });
    for (const distance of [40, 100]) {
      await touch("touchMove", { x, y: y - distance });
    }
    await touch("touchEnd");
    await expect
      .poll(() => sheet.evaluate((element) => element.scrollTop))
      .toBeGreaterThan(0);
  });

  test("adds a song to the queue from a long press", async ({ page }) => {
    const calls = await fixture(page, { player: null });
    await page.goto("/history");
    const first = page.locator("[data-listen-id='1']");
    await expect(first).toBeVisible();
    const box = (await first.boundingBox())!;
    const touch = await touchInput(page);
    await touch("touchStart", {
      x: box.x + box.width / 2,
      y: box.y + box.height / 2,
    });
    const queue = page.getByRole("menuitem", { name: "Add to queue" });
    await expect(queue).toBeVisible();
    await touch("touchEnd");
    await queue.tap();
    await expect(page.getByText("Added to your Spotify queue.")).toBeVisible();
    expect(calls("QueueTracks")).toStrictEqual([{ trackIds: [trackId(1)] }]);
  });
});
