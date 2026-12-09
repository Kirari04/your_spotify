import { create, toBinary } from "@bufbuild/protobuf";
import { expect, test, type Page } from "@playwright/test";

import {
  PlaylistAppendProgressSchema,
  PlaylistCreateOutcomeSchema,
} from "../src/gen/yourspotify/v1/playback_pb";

const trackId = (index: number) => index.toString().padStart(22, "a");
const playlist = { id: "p".repeat(22), name: "Fixture Mix", public: false };
type Request = {
  offset?: number;
  pageSize?: number;
  trackIds?: string[];
  playlistId?: string;
  name?: string;
  public?: boolean;
};

function interruptedAppend(addedCount: number, outcomeUncertain: boolean) {
  return {
    code: outcomeUncertain ? "unavailable" : "resource_exhausted",
    message: outcomeUncertain
      ? "Spotify could not confirm the request."
      : "Spotify is rate limiting requests.",
    details: [
      {
        type: PlaylistAppendProgressSchema.typeName,
        value: Buffer.from(
          toBinary(
            PlaylistAppendProgressSchema,
            create(PlaylistAppendProgressSchema, {
              addedCount,
              outcomeUncertain,
            }),
          ),
        ).toString("base64"),
      },
    ],
  };
}

async function fixture(
  page: Page,
  options: {
    tracks?: number;
    playFailure?: { status: number; code: string; message: string };
    appendFailure?: { request: number; confirmed: number; uncertain: boolean };
    createFailure?: { uncertain: boolean };
    dropAppendResponse?: boolean;
  } = {},
) {
  const calls: { method: string; request: Request }[] = [];
  let appends = 0;
  let creates = 0;
  const items = Array.from({ length: options.tracks ?? 3 }, (_, index) => ({
    id: trackId(index + 1),
    name: `Track ${index + 1}`,
    total: { listens: "3" },
  }));
  const listens = items.map((item, index) => ({
    id: String(index + 1),
    trackId: options.tracks || index !== 1 ? item.id : items[0].id,
    trackName: item.name,
    playedAt: new Date().toISOString(),
    durationMs: 180_000,
  }));
  await page.route("**/api/**", async (route) => {
    const method = route.request().url().split("/").at(-1)!;
    const request = route.request().postDataJSON() as Request;
    calls.push({ method, request });
    switch (method) {
      case "GetSession":
        return route.fulfill({
          json: {
            user: { id: "owner", displayName: "Listener", timezone: "UTC" },
          },
        });
      case "GetPreferences":
        return route.fulfill({ json: { preferences: {} } });
      case "ListHistory":
        return route.fulfill({
          json: {
            listens: request.pageSize === 1 ? listens.slice(0, 1) : listens,
          },
        });
      case "GetTop":
        return route.fulfill({ json: { items } });
      case "GetItem":
        return route.fulfill({ json: { item: items[0] } });
      case "PlayTracks":
        return route.fulfill(
          options.playFailure
            ? { status: options.playFailure.status, json: options.playFailure }
            : { json: {} },
        );
      case "ListPlaylists":
        return route.fulfill({
          json: request.offset ? { playlists: [playlist] } : { nextOffset: 50 },
        });
      case "CreatePlaylist":
        if (++creates === 1 && options.createFailure) {
          return route.fulfill({
            status: 503,
            json: {
              code: "unavailable",
              message: "Spotify could not create the playlist.",
              details: [
                {
                  type: PlaylistCreateOutcomeSchema.typeName,
                  value: Buffer.from(
                    toBinary(
                      PlaylistCreateOutcomeSchema,
                      create(PlaylistCreateOutcomeSchema, {
                        outcomeUncertain: options.createFailure.uncertain,
                      }),
                    ),
                  ).toString("base64"),
                },
              ],
            },
          });
        }
        return route.fulfill({ json: { playlist } });
      case "AddTracksToPlaylist": {
        appends++;
        if (options.dropAppendResponse) return route.abort();
        const failure = options.appendFailure;
        if (appends === failure?.request) {
          return route.fulfill({
            status: failure.uncertain ? 503 : 429,
            json: interruptedAppend(failure.confirmed, failure.uncertain),
          });
        }
        return route.fulfill({
          json: { addedCount: request.trackIds?.length },
        });
      }
      default:
        return route.fulfill({ status: 501, json: { code: "unimplemented" } });
    }
  });
  return (method: string) =>
    calls
      .filter((entry) => entry.method === method)
      .map((entry) => entry.request);
}

test("plays the history selection in selection order with unique track IDs", async ({
  page,
}) => {
  const calls = await fixture(page);
  await page.goto("/history");
  const third = page.locator("[data-listen-id='3']");
  await third.press("Space");
  await page.locator("[data-listen-id='2']").press("Control+Space");
  const first = page.locator("[data-listen-id='1']");
  await first.press("Control+Space");
  await first.press("Shift+F10");
  await page.getByRole("menuitem", { name: "Play", exact: true }).click();
  await expect(page.getByText("Playback started in Spotify.")).toBeVisible();
  expect(calls("PlayTracks")).toStrictEqual([
    { trackIds: [trackId(3), trackId(1)] },
  ]);
});

test("plays the clicked cover without navigating away", async ({ page }) => {
  const calls = await fixture(page);
  await page.goto("/history");
  await page.getByRole("button", { name: "Play Track 1", exact: true }).click();
  await expect(page.getByText("Playback started in Spotify.")).toBeVisible();
  await expect(page).toHaveURL(/\/history$/);
  expect(calls("PlayTracks")).toStrictEqual([{ trackIds: [trackId(1)] }]);
});

test("offers an explicit retry after a playlist was never sent", async ({
  page,
}) => {
  const calls = await fixture(page, { createFailure: { uncertain: false } });
  await page.goto("/top/songs");
  await page
    .getByRole("button", { name: "Create playlist", exact: true })
    .click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Playlist name").fill("Fixture retry");
  const submit = dialog.getByRole("button", {
    name: "Create playlist and add tracks",
  });
  await submit.click();
  await expect(dialog.getByRole("alert")).toBeVisible();
  await expect(submit).toBeEnabled();
  expect(calls("CreatePlaylist")).toHaveLength(1);
  expect(calls("AddTracksToPlaylist")).toHaveLength(0);
  await submit.click();
  await expect(
    dialog.getByText("Added 3 tracks to Fixture Mix."),
  ).toBeVisible();
  expect(calls("CreatePlaylist")).toHaveLength(2);
  expect(calls("AddTracksToPlaylist")).toHaveLength(1);
});

test("creates a ranked playlist only after confirming the name and count", async ({
  page,
}) => {
  const calls = await fixture(page);
  await page.goto("/top/songs");
  const trigger = page.getByRole("button", {
    name: "Create playlist",
    exact: true,
  });
  await trigger.click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("heading")).toBeFocused();
  await expect(
    dialog.getByRole("button", { name: "Create playlist and add tracks" }),
  ).toBeDisabled();
  await dialog.getByLabel("Playlist name").fill("  Night drive  ");
  await dialog.getByLabel("Number of top songs").fill("2");
  await dialog.getByLabel("Public playlist").uncheck();
  expect(calls("CreatePlaylist")).toHaveLength(0);
  expect(calls("AddTracksToPlaylist")).toHaveLength(0);
  await dialog
    .getByRole("button", { name: "Create playlist and add tracks" })
    .click();
  await expect(
    dialog.getByText("Added 2 tracks to Fixture Mix."),
  ).toBeVisible();
  expect(calls("CreatePlaylist")).toStrictEqual([
    { name: "Night drive", public: false },
  ]);
  expect(calls("AddTracksToPlaylist")).toStrictEqual([
    { playlistId: playlist.id, trackIds: [trackId(1), trackId(2)] },
  ]);
  await page.keyboard.press("Escape");
  await expect(dialog).toHaveCount(0);
  await expect(trigger).toBeFocused();
});

test("loads past empty owned pages and explicitly resumes after the global confirmed prefix", async ({
  page,
}) => {
  const calls = await fixture(page, {
    tracks: 603,
    appendFailure: { request: 2, confirmed: 100, uncertain: false },
  });
  await page.goto("/history");
  await page.locator("[data-listen-id='1']").press("Space");
  const last = page.locator("[data-listen-id='603']");
  await last.press("Shift+Space");
  await last.press("Shift+F10");
  await page.getByRole("menuitem", { name: "Add to playlist" }).click();
  const dialog = page.getByRole("dialog");
  const picker = dialog.getByLabel("Your playlists");
  await picker.selectOption(playlist.id);
  expect(calls("ListPlaylists")).toStrictEqual([{}, { offset: 50 }]);
  await expect(dialog.getByText("Missing a private playlist?")).toBeVisible();
  await dialog.getByRole("button", { name: "Add 603 tracks" }).click();
  await expect(
    dialog.getByText("Spotify confirmed 600 tracks of 603 added."),
  ).toBeVisible();
  expect(
    calls("AddTracksToPlaylist").map(({ trackIds }) => trackIds!.length),
  ).toStrictEqual([500, 103]);
  await dialog.getByRole("button", { name: "Add remaining 3 tracks" }).click();
  await expect(
    dialog.getByText("Added 603 tracks to Fixture Mix."),
  ).toBeVisible();
  expect(
    calls("AddTracksToPlaylist").map(({ trackIds }) => trackIds),
  ).toStrictEqual([
    Array.from({ length: 500 }, (_, index) => trackId(index + 1)),
    Array.from({ length: 103 }, (_, index) => trackId(index + 501)),
    [trackId(601), trackId(602), trackId(603)],
  ]);
});

for (const dropped of [false, true]) {
  test(`requires inspection after an uncertain ${dropped ? "transport failure" : "append response"}`, async ({
    page,
  }) => {
    const calls = await fixture(
      page,
      dropped
        ? { dropAppendResponse: true }
        : { appendFailure: { request: 1, confirmed: 0, uncertain: true } },
    );
    await page.goto("/top/songs");
    const trigger = page.getByRole("button", {
      name: "Options for Track 1",
      exact: true,
    });
    await trigger.press("Enter");
    await page
      .getByRole("menuitem", { name: "Add to playlist" })
      .press("Enter");
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Your playlists").selectOption(playlist.id);
    await dialog.getByRole("button", { name: "Add 1 track" }).click();
    await expect(
      dialog.getByText("Inspect the playlist in Spotify", { exact: false }),
    ).toBeVisible();
    await expect(
      dialog.getByRole("link", { name: "Open playlist in Spotify" }),
    ).toBeVisible();
    await expect(dialog.getByRole("button", { name: /Add|Retry/ })).toHaveCount(
      0,
    );
    expect(calls("AddTracksToPlaylist")).toHaveLength(1);
    await page.keyboard.press("Escape");
    await expect(trigger).toBeFocused();
  });
}

test("shows the device error on song details without retrying playback", async ({
  page,
}) => {
  const calls = await fixture(page, {
    playFailure: {
      status: 400,
      code: "failed_precondition",
      message: "Open Spotify and start playing on a device, then try again.",
    },
  });
  await page.goto(`/song/${trackId(1)}`);
  await page.getByRole("button", { name: "Options for Track 1" }).click();
  await page.getByRole("menuitem", { name: "Play", exact: true }).click();
  await expect(page.getByRole("alert")).toContainText(
    "start playing on a device",
  );
  expect(calls("PlayTracks")).toHaveLength(1);
});

test("keeps the dashboard session when Spotify needs reauthorization", async ({
  page,
}) => {
  const calls = await fixture(page, {
    playFailure: {
      status: 401,
      code: "unauthenticated",
      message: "Reconnect your Spotify account to continue.",
    },
  });
  await page.route("**/oauth/spotify", (route) =>
    route.fulfill({ status: 302, headers: { location: "/" } }),
  );
  await page.goto("/top/songs?period=all&metric=duration");
  await page.getByRole("button", { name: "Options for Track 1" }).click();
  await page.getByRole("menuitem", { name: "Play", exact: true }).click();
  const reconnect = page
    .getByRole("alert")
    .getByRole("link", { name: "Reconnect Spotify" });
  await expect(reconnect).toHaveAttribute("href", "/oauth/spotify");
  await expect.poll(() => calls("GetSession").length).toBe(2);
  await expect(page.getByRole("heading", { name: "Top songs" })).toBeVisible();
  expect(calls("PlayTracks")).toHaveLength(1);
  await reconnect.click();
  await expect(page).toHaveURL(/\/top\/songs\?period=all&metric=duration$/);
  await expect(page.getByRole("heading", { name: "Top songs" })).toBeVisible();
});

test.describe("touch playback", () => {
  test.use({
    hasTouch: true,
    isMobile: true,
    viewport: { width: 360, height: 720 },
  });

  test("opens the history playlist dialog from a long press", async ({
    page,
  }) => {
    const calls = await fixture(page);
    await page.goto("/history");
    const first = page.locator("[data-listen-id='1']");
    await expect(first).toBeVisible();
    const box = (await first.boundingBox())!;
    const touch = await page.context().newCDPSession(page);
    await touch.send("Input.dispatchTouchEvent", {
      type: "touchStart",
      touchPoints: [{ x: box.x + box.width / 2, y: box.y + box.height / 2 }],
    });
    const add = page.getByRole("menuitem", { name: "Add to playlist" });
    await expect(add).toBeVisible();
    await touch.send("Input.dispatchTouchEvent", {
      type: "touchEnd",
      touchPoints: [],
    });
    await add.tap();
    const dialog = page.getByRole("dialog");
    await expect(dialog.getByRole("heading")).toBeFocused();
    const bounds = (await dialog.boundingBox())!;
    expect(bounds.x).toBeGreaterThanOrEqual(0);
    expect(bounds.x + bounds.width).toBeLessThanOrEqual(360);
    await dialog.getByLabel("Your playlists").selectOption(playlist.id);
    await dialog.getByRole("button", { name: "Add 1 track" }).tap();
    await expect(
      dialog.getByText("Added 1 track to Fixture Mix."),
    ).toBeVisible();
    expect(calls("AddTracksToPlaylist")).toHaveLength(1);
  });
});
