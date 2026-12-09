import { expect, test, type Page } from "@playwright/test";

const total = { listens: "24", durationMs: "3600000" };
const artist = {
  id: "artist-fixture",
  name: "Fixture Artist",
  imageUrl: "/fixture-bar.svg",
  total,
};
const song = {
  id: "song-fixture",
  name: "Fixture Song",
  subtitle: "Fixture Artist",
  imageUrl: "/fixture-bar.svg",
  total,
};

// Replies hold until released, so a test can keep one request pending.
function gate() {
  let open!: () => void;
  const opened = new Promise<void>((resolve) => {
    open = resolve;
  });
  return { opened, open };
}

async function installFixture(
  page: Page,
  hold: { player?: Promise<void>; overview?: Promise<void> } = {},
) {
  const calls: string[] = [];
  await page.route("**/fixture-bar.svg", (route) =>
    route.fulfill({
      contentType: "image/svg+xml",
      body: '<svg xmlns="http://www.w3.org/2000/svg" width="8" height="8"><rect width="8" height="8" fill="#6a176e"/></svg>',
    }),
  );
  await page.route("**/api/yourspotify.v1.*/**", async (route) => {
    const method = new URL(route.request().url()).pathname.split("/").at(-1)!;
    calls.push(method);
    switch (method) {
      case "GetSession":
        return route.fulfill({
          json: {
            user: {
              id: "self",
              displayName: "Fixture Listener",
              timezone: "UTC",
              dateFormat: "en-US",
              spotifyOauthAvailable: true,
            },
          },
        });
      case "GetPreferences":
        return route.fulfill({
          json: { preferences: { metric: "number", statsPeriod: "month" } },
        });
      case "GetOverview":
        await hold.overview;
        return route.fulfill({
          json: {
            total,
            days: [],
            distinctTracks: "8",
            distinctArtists: "5",
            distinctAlbums: "6",
            heatmap: [],
            timezone: "UTC",
          },
        });
      case "GetTop": {
        const { kind } = route.request().postDataJSON() as { kind?: string };
        return route.fulfill({
          json: { items: [kind === "CATALOG_KIND_ARTIST" ? artist : song] },
        });
      }
      case "GetPlayer":
        // Spotify can take many seconds to answer, or not answer at all.
        await hold.player;
        return route.fulfill({ json: {} });
      default:
        return route.fulfill({ status: 404 });
    }
  });
  return calls;
}

// Counts every time the bar appears, so a short flash is not missed.
async function watchBar(page: Page) {
  await page.addInitScript(() => {
    const seen = { count: 0, shown: false };
    Object.assign(window, { barSeen: seen });
    new MutationObserver(() => {
      const shown = Boolean(document.querySelector(".top-progress"));
      if (shown && !seen.shown) seen.count++;
      seen.shown = shown;
    }).observe(document, { childList: true, subtree: true });
  });
  return () =>
    page.evaluate(
      () => (window as unknown as { barSeen: { count: number } }).barSeen.count,
    );
}

test.use({ locale: "en-US", timezoneId: "UTC" });

for (const scheme of ["light", "dark"] as const) {
  test(`reloading Overview ends the bar once its data is in (${scheme})`, async ({
    page,
  }) => {
    await page.emulateMedia({ colorScheme: scheme });
    const player = gate();
    const calls = await installFixture(page, { player: player.opened });
    try {
      await page.goto("/overview");
      await expect(
        page.getByRole("link", { name: "Your top artist: Fixture Artist" }),
      ).toBeVisible();
      await page.reload();
      await expect(
        page.getByRole("link", { name: "Your top artist: Fixture Artist" }),
      ).toBeVisible();
      await expect(page.getByText("Plays", { exact: true })).toBeVisible();
      // The player read is still waiting, but nobody waits on it to read the page.
      expect(calls.filter((method) => method === "GetPlayer")).not.toHaveLength(
        0,
      );
      await expect(page.locator(".top-progress")).toHaveCount(0, {
        timeout: 1_500,
      });
      await page.waitForTimeout(500);
      await expect(page.locator(".top-progress")).toHaveCount(0);
    } finally {
      player.open();
    }
  });
}

test("a slow Overview shows the bar until its data arrives", async ({
  page,
}) => {
  const overview = gate();
  await installFixture(page, { overview: overview.opened });
  const barSeen = await watchBar(page);
  try {
    await page.goto("/overview");
    await expect(page.locator(".top-progress")).toBeAttached();
    await expect(page.locator(".top-progress")).toHaveAttribute(
      "aria-hidden",
      "true",
    );
  } finally {
    overview.open();
  }
  await expect(page.getByText("Plays", { exact: true })).toBeVisible();
  await expect(page.locator(".top-progress")).toHaveCount(0);
  expect(await barSeen()).toBe(1);
});

test("a fast reload does not flash the bar", async ({ page }) => {
  await installFixture(page);
  const barSeen = await watchBar(page);
  await page.goto("/overview");
  await expect(
    page.getByRole("link", { name: "Your top artist: Fixture Artist" }),
  ).toBeVisible();
  await page.reload();
  await expect(
    page.getByRole("link", { name: "Your top artist: Fixture Artist" }),
  ).toBeVisible();
  await page.waitForTimeout(500);
  expect(await barSeen()).toBe(0);
});
