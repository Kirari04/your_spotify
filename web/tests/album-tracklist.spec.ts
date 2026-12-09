import { expect, test, type Page } from "@playwright/test";

const trackId = (index: number) => index.toString().padStart(22, "t");
const tracks = [
  {
    id: trackId(1),
    name: "Opening Glow",
    disc: 1,
    number: 1,
    durationMs: "225000",
    recordingId: "song-1",
    artists: [{ name: "Aurora Lane" }, { name: "Mira Cole" }],
  },
  // Not in the local catalog, so the row opens Spotify.
  {
    id: trackId(2),
    name: "Unplayed Song",
    disc: 1,
    number: 2,
    durationMs: "312000",
    artists: [{ name: "Aurora Lane" }],
  },
  // Local files have no Spotify ID, so their number does not play.
  {
    id: "local-track",
    name: "Local Interlude",
    disc: 1,
    number: 3,
    durationMs: "64000",
    recordingId: "song-3",
    artists: [{ name: "Aurora Lane" }],
  },
  {
    id: trackId(4),
    name: "Bonus Daybreak",
    disc: 2,
    number: 1,
    durationMs: "198000",
    recordingId: "song-4",
    artists: [{ name: "Aurora Lane" }],
  },
];

async function fixture(page: Page) {
  const calls: { method: string; request: unknown }[] = [];
  await page.route("**/fixture-album.svg", (route) =>
    route.fulfill({
      contentType: "image/svg+xml",
      body: '<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"><rect width="64" height="64" fill="#2e5e4e"/></svg>',
    }),
  );
  await page.route("**/api/**", async (route) => {
    const method = new URL(route.request().url()).pathname.split("/").at(-1)!;
    calls.push({ method, request: route.request().postDataJSON() });
    const total = { listens: "12", durationMs: "2700000" };
    switch (method) {
      case "GetSession":
        return route.fulfill({
          json: {
            user: { id: "owner", displayName: "Listener", timezone: "UTC" },
          },
        });
      case "GetPreferences":
        return route.fulfill({ json: { preferences: {} } });
      case "GetShareInfo":
        return route.fulfill({ json: { timezone: "UTC" } });
      case "GetItem":
        return route.fulfill({
          json: {
            item: {
              id: "album-1",
              name: "Northern Lights",
              subtitle: "Aurora Lane",
              imageUrl: "/fixture-album.svg",
              total,
            },
            days: [{ date: "2026-10-08", total }],
            relatedTracks: [
              {
                id: "song-1",
                name: "Opening Glow",
                subtitle: "Aurora Lane, Mira Cole",
                imageUrl: "/fixture-album.svg",
                total,
              },
            ],
          },
        });
      case "GetAlbumTracklist":
        return route.fulfill({ json: { complete: true, tracks } });
      case "PlayTracks":
        return route.fulfill({ json: {} });
      default:
        return route.fulfill({ status: 501, json: { code: "unimplemented" } });
    }
  });
  return (method: string) =>
    calls.filter((call) => call.method === method).map((call) => call.request);
}

function opacity(page: Page, name: string, part: "value" | "play") {
  return page
    .getByRole("button", { name })
    .locator(`.playable-number-${part}`)
    .evaluate((element) => getComputedStyle(element).opacity);
}

test.use({ locale: "en-US", timezoneId: "UTC" });

for (const colorScheme of ["light", "dark"] as const) {
  test(`hovering a track swaps its number for play in ${colorScheme} mode`, async ({
    page,
  }) => {
    await page.emulateMedia({ colorScheme });
    const calls = await fixture(page);
    await page.goto("/album/album-1?period=all");
    const tracklist = page.getByRole("region", { name: "Album tracklist" });
    await expect(tracklist.getByRole("listitem")).toHaveCount(4);

    // Rows match the ranking rows on the same page.
    const ranking = page.getByRole("region", { name: "Most played songs" });
    const rankRow = await ranking.getByRole("listitem").first().boundingBox();
    const trackRow = await tracklist
      .getByRole("listitem")
      .first()
      .boundingBox();
    expect(trackRow?.height).toBe(rankRow?.height);

    // Row links keep their names and contain no controls.
    await expect(tracklist.locator("a button, a a")).toHaveCount(0);
    await expect(
      tracklist.getByRole("link", { name: /^Opening Glow/ }),
    ).toHaveAccessibleName(
      "Opening Glow Aurora Lane, Mira Cole 3 minutes 45 seconds",
    );
    await expect(
      tracklist.getByRole("link", { name: /^Unplayed Song/ }),
    ).toHaveAttribute("href", `https://open.spotify.com/track/${trackId(2)}`);
    await expect(
      tracklist.getByRole("link", { name: /^Bonus Daybreak/ }),
    ).toHaveAttribute("href", "/song/song-4?period=all");

    // Every Spotify track plays; the local file keeps a plain number.
    await expect(tracklist.getByRole("button", { name: /^Play / })).toHaveCount(
      3,
    );
    await expect(
      tracklist.getByRole("button", { name: /^Play Local Interlude/ }),
    ).toHaveCount(0);
    await expect(
      tracklist.getByRole("listitem").nth(2).locator(".stats-row-rank"),
    ).toHaveText("3");
    const discTwo = tracklist.getByRole("button", {
      name: "Play Bonus Daybreak by Aurora Lane",
    });
    await expect(discTwo).toHaveText("2.1");

    const label = "Play Unplayed Song by Aurora Lane";
    await page.mouse.move(0, 0);
    await expect.poll(() => opacity(page, label, "play")).toBe("0");
    await expect.poll(() => opacity(page, label, "value")).toBe("1");
    await tracklist.getByRole("link", { name: /^Unplayed Song/ }).hover();
    await expect.poll(() => opacity(page, label, "play")).toBe("1");
    await expect.poll(() => opacity(page, label, "value")).toBe("0");

    await tracklist
      .getByRole("button", {
        name: "Play Opening Glow by Aurora Lane, Mira Cole",
      })
      .click();
    await expect(page.getByText("Playback started in Spotify.")).toBeVisible();
    await expect(page).toHaveURL(/\/album\/album-1\?period=all$/);
    expect(calls("PlayTracks")).toStrictEqual([{ trackIds: [trackId(1)] }]);
  });
}

test("keyboard focus shows play in the number slot before the row link", async ({
  page,
}) => {
  const calls = await fixture(page);
  await page.goto("/album/album-1?period=all");
  const tracklist = page.getByRole("region", { name: "Album tracklist" });
  const label = "Play Unplayed Song by Aurora Lane";
  const play = tracklist.getByRole("button", { name: label });
  // Each row reads play, row link, then the options menu.
  await tracklist
    .getByRole("button", { name: "Options for Opening Glow" })
    .focus();
  await page.keyboard.press("Tab");
  await expect(play).toBeFocused();
  await expect.poll(() => opacity(page, label, "play")).toBe("1");
  await expect.poll(() => opacity(page, label, "value")).toBe("0");
  await page.keyboard.press("Tab");
  await expect(
    tracklist.getByRole("link", { name: /^Unplayed Song/ }),
  ).toBeFocused();
  await page.keyboard.press("Tab");
  await expect(
    tracklist.getByRole("button", { name: "Options for Unplayed Song" }),
  ).toBeFocused();
  await page.keyboard.press("Shift+Tab");
  await page.keyboard.press("Shift+Tab");
  await page.keyboard.press("Enter");
  await expect(page.getByText("Playback started in Spotify.")).toBeVisible();
  expect(calls("PlayTracks")).toStrictEqual([{ trackIds: [trackId(2)] }]);
});

test("a shared album shows track numbers without play controls", async ({
  page,
}) => {
  const calls = await fixture(page);
  await page.goto("/share/fixture-share/album/album-1?period=all");
  const tracklist = page.getByRole("region", { name: "Album tracklist" });
  await expect(tracklist.getByRole("listitem")).toHaveCount(4);
  await expect(
    tracklist.getByRole("link", { name: /^Opening Glow/ }),
  ).toBeVisible();
  await expect(
    tracklist.getByRole("listitem").first().locator(".stats-row-rank"),
  ).toHaveText("1");
  await expect(
    tracklist.getByRole("listitem").nth(3).locator(".stats-row-rank"),
  ).toHaveText("2.1");
  await expect(page.getByRole("button", { name: /^Play / })).toHaveCount(0);
  await expect(page.locator(".playable-number")).toHaveCount(0);
  await expect(tracklist.getByRole("button", { name: /^Options/ })).toHaveCount(
    0,
  );
  expect(calls("PlayTracks")).toHaveLength(0);
});

test.describe("on a touch phone", () => {
  test.use({
    viewport: { width: 320, height: 720 },
    hasTouch: true,
    isMobile: true,
  });

  test("keeps the number with a play badge and plays on tap in dark mode", async ({
    page,
  }) => {
    await page.emulateMedia({ colorScheme: "dark" });
    const calls = await fixture(page);
    await page.goto("/album/album-1?period=all");
    const tracklist = page.getByRole("region", { name: "Album tracklist" });
    const label = "Play Bonus Daybreak by Aurora Lane";
    const play = tracklist.getByRole("button", { name: label });
    await expect(play).toBeVisible();
    // Without hover the number and a badge both stay visible.
    await expect.poll(() => opacity(page, label, "play")).toBe("1");
    await expect.poll(() => opacity(page, label, "value")).toBe("1");
    const box = await play.boundingBox();
    expect(box?.width).toBeGreaterThanOrEqual(24);
    expect(box?.height).toBeGreaterThanOrEqual(24);
    expect(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= window.innerWidth,
      ),
    ).toBe(true);
    await play.tap();
    await expect(page.getByText("Playback started in Spotify.")).toBeVisible();
    await expect(page).toHaveURL(/\/album\/album-1\?period=all$/);
    expect(calls("PlayTracks")).toStrictEqual([{ trackIds: [trackId(4)] }]);
  });
});
