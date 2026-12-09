import { type BrowserContext, expect, type Page, test } from "@playwright/test";

// Every tab of a viewer shows the Spotify player, but only one tab reads it.

const trackId = (index: number) => index.toString().padStart(22, "a");

type State = Record<string, unknown>;

function playerState(name = "Fixture Song", overrides: State = {}): State {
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
      id: trackId(7),
      name,
      artists: [{ id: trackId(8), name: "Fixture Artist" }],
      albumName: "Fixture Album",
      durationMs: 200_000,
    },
    shuffle: false,
    repeat: "REPEAT_MODE_OFF",
    disallows: {},
    ...overrides,
  };
}

async function fixture(context: BrowserContext) {
  const calls: { method: string; request: State }[] = [];
  let state = playerState();
  let failing = false;
  const items = Array.from({ length: 3 }, (_, index) => ({
    id: trackId(index + 1),
    name: `Track ${index + 1}`,
    total: { listens: "3" },
  }));
  await context.route("**/api/**", async (route) => {
    const method = route.request().url().split("/").at(-1)!;
    const request = (route.request().postDataJSON() ?? {}) as State;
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
      case "GetPlayer":
        if (failing) {
          return route.fulfill({
            status: 503,
            json: { code: "unavailable", message: "Try again." },
          });
        }
        return route.fulfill({ json: { state } });
      case "ControlPlayer": {
        const device = state.device as State;
        if ("pause" in request) state = { ...state, playing: false };
        if ("resume" in request) state = { ...state, playing: true };
        if ("volumePercent" in request) {
          state = {
            ...state,
            device: { ...device, volumePercent: request.volumePercent },
          };
        }
        return route.fulfill({ json: {} });
      }
      default:
        return route.fulfill({ status: 501, json: { code: "unimplemented" } });
    }
  });
  return {
    reads: () => calls.filter((call) => call.method === "GetPlayer").length,
    commands: () =>
      calls
        .filter((call) => call.method === "ControlPlayer")
        .map((call) => call.request),
    play: (next: State) => {
      state = next;
    },
    fail: () => {
      failing = true;
    },
  };
}

const player = (page: Page) =>
  page.getByRole("region", { name: "Spotify player" });

// Two tabs of one browser: the first reads the player for both.
async function openTabs(context: BrowserContext) {
  const spotify = await fixture(context);
  const first = await context.newPage();
  await first.goto("/history");
  await expect(player(first).getByText("Fixture Song")).toBeVisible();
  const second = await context.newPage();
  await second.goto("/");
  await expect(player(second).getByText("Fixture Song")).toBeVisible();
  return { spotify, first, second };
}

async function hide(page: Page) {
  await page.evaluate(() => {
    Object.defineProperty(document, "visibilityState", {
      configurable: true,
      get: () => "hidden",
    });
    document.dispatchEvent(new Event("visibilitychange"));
  });
}

test("shows the playing track in every tab from one read", async ({
  context,
}) => {
  const { spotify, first, second } = await openTabs(context);
  for (const page of [first, second]) {
    await expect(player(page).getByText("Fixture Artist")).toBeVisible();
    await expect(player(page).getByText("Kitchen speaker")).toBeVisible();
    await expect(player(page).getByText(/^1:0\d$/)).toBeVisible();
    await expect(
      player(page).getByRole("button", { name: "Pause", exact: true }),
    ).toBeVisible();
  }
  // A third tab does not read either.
  const third = await context.newPage();
  await third.goto("/history");
  await expect(player(third).getByText("Fixture Song")).toBeVisible();
  await third.waitForTimeout(500);
  expect(spotify.reads()).toBe(1);
});

test("a new tab shows the player although Spotify fails to answer", async ({
  context,
}) => {
  const spotify = await fixture(context);
  const first = await context.newPage();
  await first.goto("/history");
  await expect(player(first).getByText("Fixture Song")).toBeVisible();
  // A read from the new tab would fail now, as reads did during the report.
  spotify.fail();
  const second = await context.newPage();
  await second.goto("/");
  await expect(player(second).getByText("Fixture Song")).toBeVisible();
  await expect(player(second).getByText("Kitchen speaker")).toBeVisible();
  expect(spotify.reads()).toBe(1);
});

test("a control in one tab updates the tab that reads", async ({ context }) => {
  const { spotify, first, second } = await openTabs(context);
  await player(second)
    .getByRole("button", { name: "Pause", exact: true })
    .click();
  expect(spotify.commands()).toStrictEqual([{ pause: true }]);
  for (const page of [first, second]) {
    await expect(
      player(page).getByRole("button", { name: "Play", exact: true }),
    ).toBeVisible();
  }
  // The reading tab checks the result once for both tabs.
  await expect.poll(spotify.reads).toBe(2);

  await player(second).getByRole("button", { name: "Mute" }).click();
  for (const page of [first, second]) {
    await expect(
      player(page).getByRole("slider", { name: "Volume" }),
    ).toHaveAttribute("aria-valuetext", "0%");
  }
  await expect.poll(spotify.reads).toBe(3);
  // Nothing reads again once the results are confirmed.
  await first.waitForTimeout(5_000);
  expect(spotify.reads()).toBe(3);
  await expect(
    player(first).getByRole("button", { name: "Play", exact: true }),
  ).toBeVisible();
});

test("another tab keeps the player current after the reading tab closes", async ({
  context,
}) => {
  const { spotify, first, second } = await openTabs(context);
  spotify.play(playerState("Second Song"));
  await first.close();
  await expect(player(second).getByText("Second Song")).toBeVisible();
  expect(spotify.reads()).toBe(2);

  // The remaining tab now answers controls with its own reads.
  await player(second)
    .getByRole("button", { name: "Pause", exact: true })
    .click();
  await expect(
    player(second).getByRole("button", { name: "Play", exact: true }),
  ).toBeVisible();
  await expect.poll(spotify.reads).toBe(3);
});

test("a visible tab reads for a hidden one and keeps it current", async ({
  context,
}) => {
  const { spotify, first, second } = await openTabs(context);
  spotify.play(playerState("Second Song"));
  await hide(first);
  // The visible tab takes over reading, and the hidden tab shows its reply.
  for (const page of [second, first]) {
    await expect(player(page).getByText("Second Song")).toBeVisible();
  }
  expect(spotify.reads()).toBe(2);
});
