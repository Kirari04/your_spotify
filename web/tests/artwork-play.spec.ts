import { expect, test, type Page } from "@playwright/test";

const trackId = (index: number) => index.toString().padStart(22, "s");
const songs = [
  { id: trackId(1), name: "First Song", subtitle: "Artist A, Artist B" },
  { id: trackId(2), name: "Second Song", subtitle: "Artist C" },
  // Local files have no Spotify ID, so their artwork does not play.
  { id: "local-song", name: "Local Song", subtitle: "Artist D" },
].map((song) => ({
  ...song,
  imageUrl: "/fixture-artwork.svg",
  total: { listens: "3", durationMs: "540000" },
}));

async function fixture(page: Page) {
  const calls: { method: string; request: unknown; shared: boolean }[] = [];
  await page.route("**/fixture-artwork.svg", (route) =>
    route.fulfill({
      contentType: "image/svg+xml",
      body: '<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"><rect width="64" height="64" fill="#f4e7c5"/></svg>',
    }),
  );
  await page.route("**/api/**", async (route) => {
    const method = new URL(route.request().url()).pathname.split("/").at(-1)!;
    const headers = await route.request().allHeaders();
    calls.push({
      method,
      request: route.request().postDataJSON(),
      shared: Boolean(headers["x-yourspotify-share-token"]),
    });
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
      case "GetTop":
        return route.fulfill({ json: { items: songs } });
      case "SearchCatalog":
        return route.fulfill({ json: { tracks: songs } });
      case "PlayTracks":
        return route.fulfill({ json: {} });
      default:
        return route.fulfill({ status: 501, json: { code: "unimplemented" } });
    }
  });
  return (method: string) =>
    calls.filter((call) => call.method === method).map((call) => call.request);
}

async function overlayOpacity(page: Page, name: string) {
  return page
    .getByRole("button", { name })
    .locator(".playable-artwork-play")
    .evaluate((element) => getComputedStyle(element).opacity);
}

for (const colorScheme of ["light", "dark"] as const) {
  test(`top songs artwork plays the song on hover and click in ${colorScheme} mode`, async ({
    page,
  }) => {
    await page.emulateMedia({ colorScheme });
    const calls = await fixture(page);
    await page.goto("/top/songs");
    const ranking = page.getByRole("region", { name: "Songs", exact: true });
    const play = ranking.getByRole("button", {
      name: "Play First Song by Artist A, Artist B",
    });
    await expect(play).toBeVisible();
    // Only Spotify tracks offer playback.
    await expect(
      ranking.getByRole("button", { name: /^Play Local Song/ }),
    ).toHaveCount(0);
    // The row link keeps its name and contains no controls.
    await expect(
      ranking.getByRole("link", { name: /First Song/ }),
    ).toHaveAccessibleName(
      "First Song Artist A, Artist B 3 plays 9 minutes listened",
    );
    await expect(page.locator("a button, a a")).toHaveCount(0);

    const label = "Play Second Song by Artist C";
    await expect.poll(() => overlayOpacity(page, label)).toBe("0");
    await ranking.getByRole("link", { name: /Second Song/ }).hover();
    await expect.poll(() => overlayOpacity(page, label)).toBe("1");

    await page.mouse.move(0, 0);
    await expect.poll(() => overlayOpacity(page, label)).toBe("0");

    await play.click();
    await expect(page.getByText("Playback started in Spotify.")).toBeVisible();
    await expect(page).toHaveURL(/\/top\/songs$/);
    expect(calls("PlayTracks")).toStrictEqual([{ trackIds: [trackId(1)] }]);
  });
}

test("keyboard focus shows the play control before the row link", async ({
  page,
}) => {
  const calls = await fixture(page);
  await page.goto("/top/songs");
  const ranking = page.getByRole("region", { name: "Songs", exact: true });
  const label = "Play Second Song by Artist C";
  const play = ranking.getByRole("button", { name: label });
  // Each row reads play, row link, then the options menu.
  await ranking.getByRole("button", { name: "Options for First Song" }).focus();
  await page.keyboard.press("Tab");
  await expect(play).toBeFocused();
  await expect.poll(() => overlayOpacity(page, label)).toBe("1");
  await page.keyboard.press("Tab");
  await expect(
    ranking.getByRole("link", { name: /Second Song/ }),
  ).toBeFocused();
  await page.keyboard.press("Shift+Tab");
  await page.keyboard.press("Enter");
  await expect(page.getByText("Playback started in Spotify.")).toBeVisible();
  expect(calls("PlayTracks")).toStrictEqual([{ trackIds: [trackId(2)] }]);
});

test("search results play the track and close the search", async ({ page }) => {
  const calls = await fixture(page);
  await page.goto("/top/songs");
  await page.getByRole("button", { name: "Search", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "Search catalog" });
  await dialog
    .getByRole("textbox", { name: "Search tracks, artists, and albums" })
    .fill("Song");
  const play = dialog.getByRole("button", {
    name: "Play Second Song by Artist C",
  });
  await expect(play).toBeVisible();
  await expect(dialog.getByRole("link", { name: /Second Song/ })).toBeVisible();
  await expect(dialog.locator("a button")).toHaveCount(0);
  await play.click();
  await expect(dialog).toBeHidden();
  await expect(page.getByText("Playback started in Spotify.")).toBeVisible();
  await expect(page).toHaveURL(/\/top\/songs$/);
  expect(calls("PlayTracks")).toStrictEqual([{ trackIds: [trackId(2)] }]);
});

test("shared statistics show artwork without a play control", async ({
  page,
}) => {
  const calls = await fixture(page);
  await page.goto("/share/fixture-share/top/songs");
  const ranking = page.getByRole("region", { name: "Songs", exact: true });
  await expect(ranking.getByRole("link", { name: /First Song/ })).toBeVisible();
  await expect(ranking.locator("img").first()).toBeAttached();
  await expect(page.getByRole("button", { name: /^Play / })).toHaveCount(0);
  await expect(page.locator(".playable-artwork-play")).toHaveCount(0);
  expect(calls("PlayTracks")).toHaveLength(0);
});

test.describe("on a touch phone", () => {
  test.use({
    viewport: { width: 320, height: 720 },
    hasTouch: true,
    isMobile: true,
  });

  test("marks playable artwork and plays it with a tap in dark mode", async ({
    page,
  }) => {
    await page.emulateMedia({ colorScheme: "dark" });
    const calls = await fixture(page);
    await page.goto("/top/songs");
    const label = "Play Second Song by Artist C";
    const play = page.getByRole("button", { name: label });
    await expect(play).toBeVisible();
    // Without hover a badge stays visible so the tap target can be found.
    await expect.poll(() => overlayOpacity(page, label)).toBe("1");
    const box = await play.boundingBox();
    expect(box?.width).toBeGreaterThanOrEqual(24);
    expect(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= window.innerWidth,
      ),
    ).toBe(true);
    await play.tap();
    await expect(page.getByText("Playback started in Spotify.")).toBeVisible();
    await expect(page).toHaveURL(/\/top\/songs$/);
    expect(calls("PlayTracks")).toStrictEqual([{ trackIds: [trackId(2)] }]);
  });
});
