import { expect, test, type Page } from "@playwright/test";

test.use({ locale: "en-US", timezoneId: "Europe/Helsinki" });

const now = new Date("2026-10-10T12:00:00Z");
const artist = { id: "artist", name: "Fixture Artist" };
const fixture = Array.from({ length: 42 }, (_, index) => ({
  id: String(42 - index),
  trackId: `track-${index}`,
  trackName: `Fixture Track ${index + 1}`,
  albumId: "album",
  albumName: "Fixture Album",
  coverUrl: "/fixture-cover.svg",
  artists: [artist],
  playedAt:
    index === 41
      ? "2026-10-10T00:00:00.000Z"
      : new Date(now.getTime() - (index + 1) * 60_000).toISOString(),
  durationMs: 200_000,
  removed: false,
}));

async function installFixture(
  page: Page,
  options: {
    authenticated?: boolean;
    failOnce?: boolean;
    failOlderPageOnce?: boolean;
    empty?: boolean;
    reauth?: boolean;
    dateFormat?: string;
    weekStartsOn?: number;
    spotifyBlockedUntil?: string;
    spotifyAuthorizedAt?: string;
    spotifyOauthAvailable?: boolean;
    userID?: string;
    waitForSession?: Promise<void>;
    waitForHistory?: Promise<void>;
  } = {},
) {
  let authenticated = options.authenticated ?? true;
  let failList = options.failOnce ?? false;
  let failOlderPage = options.failOlderPageOnce ?? false;
  let theme = "follow";
  const listens = options.empty ? [] : structuredClone(fixture);
  const updated: string[][] = [];
  // Keep the subclass prototype intact when date-fns constructs a TZDate.
  await page.addInitScript((time) => {
    window.Date = new Proxy(Date, {
      construct(target, args, newTarget) {
        return Reflect.construct(
          target,
          args.length ? args : [time],
          newTarget,
        );
      },
      get(target, key, receiver) {
        return key === "now" ? () => time : Reflect.get(target, key, receiver);
      },
    });
  }, now.getTime());
  await page.route("**/fixture-cover.svg", (route) =>
    route.fulfill({
      contentType: "image/svg+xml",
      body: '<svg xmlns="http://www.w3.org/2000/svg" width="112" height="112"><rect width="112" height="112" fill="#6a176e"/><circle cx="56" cy="56" r="36" fill="#ea9840"/></svg>',
    }),
  );
  await page.route("**/api/yourspotify.v1.*/**", async (route) => {
    const method = new URL(route.request().url()).pathname.split("/").at(-1);
    const request = route.request().postDataJSON();
    if (method === "GetSession") {
      await options.waitForSession;
      return route.fulfill({
        json: authenticated
          ? {
              user: {
                id: options.userID ?? "fixture",
                displayName: "Fixture Listener",
                timezone: "UTC",
                spotifyReauthRequired: options.reauth,
                dateFormat: options.dateFormat,
                weekStartsOn: options.weekStartsOn,
                spotifyBlockedUntil: options.spotifyBlockedUntil,
                spotifyAuthorizedAt: options.spotifyAuthorizedAt,
                spotifyOauthAvailable: options.spotifyOauthAvailable,
              },
            }
          : {},
      });
    }
    if (method === "Logout") {
      authenticated = false;
      return route.fulfill({ json: {} });
    }
    if (!authenticated) {
      return route.fulfill({
        status: 401,
        json: { code: "unauthenticated", message: "Session expired" },
      });
    }
    if (method === "GetPreferences") {
      return route.fulfill({
        json: { preferences: { theme }, displayName: "Fixture Listener" },
      });
    }
    if (method === "UpdatePreferences") {
      if (request.theme) theme = request.theme;
      return route.fulfill({ json: { preferences: { theme } } });
    }
    if (method === "ListHistory") {
      await options.waitForHistory;
      if (failOlderPage && request.pageToken) {
        failOlderPage = false;
        return route.fulfill({ status: 500, json: { code: "internal" } });
      }
      if (failList && request.pageSize !== 1) {
        failList = false;
        return route.fulfill({
          status: 500,
          json: { code: "internal", message: "Fixture failure" },
        });
      }
      const filtered = listens.filter(
        (listen) =>
          listen.removed === Boolean(request.removedOnly) &&
          (!request.start ||
            Date.parse(listen.playedAt) > Date.parse(request.start)) &&
          (!request.end ||
            Date.parse(listen.playedAt) < Date.parse(request.end)),
      );
      const cursor = request.pageToken
        ? filtered.findIndex((listen) => listen.id === request.pageToken) + 1
        : 0;
      const end = cursor + request.pageSize;
      return route.fulfill({
        json: {
          listens: filtered.slice(cursor, end),
          nextPageToken: end < filtered.length ? filtered[end - 1].id : "",
        },
      });
    }
    if (method === "RemoveListens" || method === "RestoreListens") {
      updated.push(request.listenIds);
      for (const listen of listens) {
        if (request.listenIds.includes(listen.id))
          listen.removed = method === "RemoveListens";
      }
      return route.fulfill({ json: {} });
    }
    return route.fulfill({ status: 404 });
  });
  return {
    updated,
    expire: () => {
      authenticated = false;
    },
    authenticate: () => {
      authenticated = true;
    },
  };
}

test("keeps the previous page visible while a route loads", async ({
  page,
}) => {
  let releaseRoute!: () => void;
  const waitForRoute = new Promise<void>((resolve) => {
    releaseRoute = resolve;
  });
  await installFixture(page);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.route("**/src/statistics/OverviewPage.vue", async (route) => {
    await waitForRoute;
    await route.continue();
  });
  try {
    await page.goto("/history");
    const history = page.getByRole("heading", { name: "History" });
    await expect(history).toBeVisible();
    await page.getByRole("link", { name: "Overview" }).click();
    await expect(page.getByText("Opening page…")).toBeAttached();
    await expect(history).toBeVisible();
  } finally {
    releaseRoute();
  }
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await expect(page.getByText("Opening page…")).toHaveCount(0);
});

test("retries a failed route load in a fresh document", async ({ page }) => {
  await installFixture(page);
  await page.route(
    "**/src/statistics/OverviewPage.vue",
    (route) => route.abort(),
    { times: 1 },
  );
  await page.goto("/history");
  await page.getByRole("link", { name: "Overview" }).click();
  const alert = page.getByRole("alert").filter({ hasText: "Could not open" });
  await expect(alert).toBeVisible();
  await expect(page.getByRole("heading", { name: "History" })).toBeVisible();
  await alert.getByRole("button", { name: "Try again" }).click();
  await expect(page).toHaveURL(/\/overview$/);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
});

for (const colorScheme of ["dark", "light"] as const) {
  test(`reserves history geometry on a slow ${colorScheme} first load`, async ({
    page,
  }) => {
    let releaseSession!: () => void;
    let releaseHistory!: () => void;
    const waitForSession = new Promise<void>((resolve) => {
      releaseSession = resolve;
    });
    const waitForHistory = new Promise<void>((resolve) => {
      releaseHistory = resolve;
    });
    await installFixture(page, { waitForSession, waitForHistory });
    await page.emulateMedia({ colorScheme, reducedMotion: "reduce" });
    await page.setViewportSize(
      colorScheme === "dark"
        ? { width: 1440, height: 900 }
        : { width: 390, height: 844 },
    );
    const grid = page.getByRole("grid", { name: "Listens" });
    let pendingTop: number | undefined;
    try {
      await page.goto("/history");
      await expect(page.getByText("Loading your session…")).toBeVisible();
      await expect(page.locator(".wordmark .brand-mark")).toBeVisible();
      releaseSession();
      await expect(grid).toHaveAttribute("aria-busy", "true");
      const skeleton = grid.locator(".skeleton").first();
      await expect(skeleton).toBeVisible();
      await expect(skeleton).toHaveCSS("animation-name", "none");
      pendingTop = (await grid.boundingBox())?.y;
    } finally {
      releaseSession();
      releaseHistory();
    }
    await expect(page.locator("[data-listen-id='42']")).toBeVisible();
    await expect(grid).toHaveAttribute("aria-busy", "false");
    expect((await grid.boundingBox())?.y).toBe(pendingTop);
  });
}

test("loads more history on scroll, removes a keyboard selection and undoes it", async ({
  page,
}) => {
  const { updated } = await installFixture(page);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("/history");
  await expect(page.getByRole("heading", { name: "History" })).toBeVisible();
  await expect(
    page.getByRole("columnheader", { name: "Album name" }),
  ).toBeVisible();
  const first = page.locator("[data-listen-id='42']");
  const second = page.locator("[data-listen-id='41']");
  const third = page.locator("[data-listen-id='40']");
  await expect(first).toContainText("3m 20s");
  await expect(
    page.getByText("Last played 11:59 AM · Fixture Artist"),
  ).toBeVisible();
  await expect(page.getByRole("grid")).toHaveCount(1);
  const grid = page.getByRole("grid");
  await expect(grid.locator('[tabindex="0"]')).toHaveCount(1);
  await expect(first).toHaveAttribute("tabindex", "0");

  const last = page.locator("[data-listen-id='1']");
  await expect(last).toHaveCount(0);
  await page.locator("[data-listen-id='3']").scrollIntoViewIfNeeded();
  await expect(last).toBeVisible();
  await first.focus();
  await first.press("Space");
  await first.press("ArrowDown");
  await expect(second).toBeFocused();
  await expect(second).toHaveAttribute("tabindex", "0");
  await expect(first).toHaveAttribute("tabindex", "-1");
  await second.press("F2");
  const track = second.getByRole("link", {
    name: "Fixture Track 2",
    exact: true,
  });
  await expect(track).toBeFocused();
  await track.press("Tab");
  const artistLink = second.getByRole("link", { name: "Fixture Artist" });
  await expect(artistLink).toBeFocused();
  await artistLink.press("Escape");
  await expect(second).toBeFocused();
  await expect(track).toHaveAttribute("tabindex", "-1");
  await second.press("Shift+Space");
  await first.click({ button: "right" });
  await page
    .getByRole("menuitem", { name: "Remove 2 listens" })
    .press("Escape");
  await expect(first).toBeFocused();
  await first.press("ArrowDown");
  await second.press("Shift+F10");
  await page.getByRole("menuitem", { name: "Remove 2 listens" }).click();
  await expect(first).toHaveCount(0);
  await expect(second).toHaveCount(0);
  await expect(third).toBeFocused();
  expect(updated).toStrictEqual([["42", "41"]]);
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(first).toBeVisible();
  await expect(first).toBeFocused();
  expect(updated).toStrictEqual([
    ["42", "41"],
    ["42", "41"],
  ]);
  const dismiss = page.getByRole("button", { name: "Dismiss message" });
  await dismiss.press("Escape");
  await expect(dismiss).toHaveCount(0);
  await expect(first).toBeFocused();
});

test("history keeps loaded listens visible when retrying an older page", async ({
  page,
}) => {
  await installFixture(page, { failOlderPageOnce: true });
  await page.goto("/history");
  await page.locator("[data-listen-id='3']").scrollIntoViewIfNeeded();
  await expect(page.getByRole("alert")).toHaveText(
    "Could not load more listens.",
  );
  await expect(page.locator("[data-listen-id='42']")).toBeVisible();
  await page.getByRole("button", { name: "Try again" }).click();
  await expect(page.locator("[data-listen-id='1']")).toBeVisible();
});

test("period controls filter the list while keeping the all-time hero and support retry", async ({
  page,
}) => {
  await installFixture(page, { failOnce: true });
  // A link to a calendar day, as older versions made them.
  await page.goto("/history?period=day");
  await expect(page.getByRole("alert")).toHaveText(
    "Could not load the listens.Try again",
  );
  await page.getByRole("button", { name: "Try again" }).click();
  await expect(page.locator("[data-listen-id='42']")).toBeVisible();
  await page.getByRole("button", { name: "Previous day" }).click();
  await expect(
    page.getByRole("heading", { name: "Nothing played yesterday" }),
  ).toBeVisible();
  await expect(
    page.getByText("Last played 11:59 AM · Fixture Artist"),
  ).toBeVisible();
  await page.getByRole("checkbox", { name: "Only this period" }).uncheck();
  await expect(page.locator("[data-listen-id='42']")).toBeVisible();
  await page.getByRole("button", { name: "Choose dates: Yesterday" }).click();
  const dialog = page.getByRole("dialog", { name: "Choose dates" });
  await dialog
    .getByRole("button", { name: "Thursday, October 8, 2026" })
    .click();
  await dialog
    .getByRole("button", { name: "Saturday, October 10, 2026" })
    .click();
  await dialog.getByRole("button", { name: "Apply" }).click();
  await expect(page).toHaveURL(/period=custom&from=2026-10-08&to=2026-10-10/);
  await expect(dialog).toHaveCount(0);
});

test("phone navigation supports theme, removed listens and logout", async ({
  page,
}) => {
  const { updated } = await installFixture(page);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/history");
  await expect(
    page.getByRole("columnheader", { name: "Duration" }),
  ).toHaveCount(0);
  const menu = page.getByRole("button", { name: "More", exact: true });
  const sheet = page.getByRole("dialog", { name: "More" });
  await menu.click();
  await expect(
    sheet.getByRole("navigation", { name: "More pages" }).getByRole("heading"),
  ).toHaveText(["Listening", "Insights", "Collaborative"]);
  await expect(sheet.getByRole("link", { name: "History" })).toHaveAttribute(
    "aria-current",
    "page",
  );
  // The last action clears the phone bar and the home indicator.
  const logout = sheet.getByRole("button", { name: "Log out" });
  await logout.scrollIntoViewIfNeeded();
  expect((await logout.boundingBox())!.y + 48).toBeLessThanOrEqual(844);
  await sheet.getByRole("radio", { name: "Light" }).click();
  await expect(page.locator("body")).toHaveClass("light-vars");
  await expect(sheet.getByRole("radio", { name: "Light" })).toHaveAttribute(
    "aria-checked",
    "true",
  );
  await page.keyboard.press("Escape");
  await expect(sheet).toHaveCount(0);
  await expect(menu).toBeFocused();
  await expect
    .poll(() => page.evaluate(() => document.documentElement.scrollWidth))
    .toBe(390);

  await menu.click();
  await sheet.getByRole("link", { name: "History", exact: true }).click();
  await expect(sheet).toHaveCount(0);
  await expect(menu).toBeFocused();

  const first = page.locator("[data-listen-id='42']");
  await first.click({ button: "right" });
  await page
    .getByRole("menuitem", { name: "Remove listen", exact: true })
    .click();
  await expect(first).toHaveCount(0);

  await menu.click();
  await sheet.getByRole("link", { name: "Removed listens" }).click();
  await expect(sheet).toHaveCount(0);
  await expect(
    page.getByRole("heading", { name: "Removed listens" }),
  ).toBeVisible();
  await expect(first).toBeVisible();
  await first.focus();
  await first.press("ContextMenu");
  await page.getByRole("menuitem", { name: "Restore listen" }).click();
  await expect(first).toHaveCount(0);
  expect(updated).toStrictEqual([["42"], ["42"]]);
  await page.getByRole("link", { name: "Back to Listens" }).click();
  await expect(first).toBeVisible();

  await menu.click();
  await sheet.getByRole("button", { name: "Log out" }).click();
  await expect(page).toHaveURL(/\/login$/);
  await expect(
    page.getByRole("link", { name: "Log in with Spotify" }),
  ).toHaveAttribute("href", "/oauth/spotify");
  await expect(page.getByRole("grid")).toHaveCount(0);
});

test("redirects unauthenticated visitors on a direct History URL", async ({
  page,
}) => {
  const { authenticate } = await installFixture(page, { authenticated: false });
  const destination = "/history?period=week&at=2026-10-10";
  await page.goto(destination);
  await expect(page).toHaveURL(/\/login$/);
  await expect(
    page.getByRole("heading", { name: "Your Spotify" }),
  ).toBeVisible();
  await expect(page.locator(".wordmark .brand-mark")).toBeVisible();
  await expect(page.locator('link[rel="icon"]')).toHaveAttribute(
    "href",
    "/logo.svg",
  );
  await page.route("**/oauth/spotify", (route) => {
    authenticate();
    return route.fulfill({ status: 303, headers: { location: "/" } });
  });
  await page.getByRole("link", { name: "Log in with Spotify" }).click();
  await expect(page).toHaveURL(destination);
  await expect(page.getByRole("grid")).toBeVisible();
});

test("shows the registration error from the Spotify callback", async ({
  page,
}) => {
  await installFixture(page, { authenticated: false });
  await page.goto("/registrations-disabled");
  await expect(
    page.getByRole("heading", { name: "Registrations are closed" }),
  ).toBeVisible();
  await expect(
    page.getByRole("link", { name: "Log in with Spotify" }),
  ).toBeVisible();
});

test("puts the reauthorization strip under the hero and returns to the current period after retry", async ({
  page,
}) => {
  await installFixture(page, { reauth: true });
  const destination = "/history?period=all";
  await page.goto(destination);
  const strip = page.locator(".page-hero + [role='status']");
  await expect(strip).toContainText("Spotify needs you to log in again");
  let firstAttempt = true;
  await page.route("**/oauth/spotify", (route) => {
    const location = firstAttempt ? "/login?error=login_failed" : "/";
    firstAttempt = false;
    return route.fulfill({ status: 303, headers: { location } });
  });
  await strip.getByRole("link", { name: "Log in again" }).click();
  await expect(page.getByRole("alert")).toContainText(
    "Logging in with Spotify failed.",
  );
  await page.getByRole("link", { name: "Log in with Spotify" }).click();
  await expect(page).toHaveURL(destination);
  await expect(page.getByRole("grid")).toBeVisible();
});

test("uses History for an unsafe saved OAuth destination", async ({ page }) => {
  await installFixture(page);
  await page.addInitScript(() =>
    sessionStorage.setItem("yourspotify-return", "//example.com/history"),
  );
  await page.goto("/");
  await expect(page).toHaveURL("/history");
  await expect(page.getByRole("grid")).toBeVisible();
});

test("applies the session's date, week, and Spotify block settings", async ({
  page,
}) => {
  await installFixture(page, {
    dateFormat: "en-GB",
    weekStartsOn: 0,
    spotifyBlockedUntil: "2026-10-12T12:00:00Z",
  });
  const listRequest = page.waitForRequest(
    (request) =>
      request.url().endsWith("/ListHistory") &&
      request.postDataJSON().pageSize === 40,
  );
  await page.goto("/history?period=week");
  expect((await listRequest).postDataJSON().start).toBe(
    "2026-10-03T23:59:59.999Z",
  );
  await expect(
    page.getByText("Last played 11:59 · Fixture Artist"),
  ).toBeVisible();
  await expect(page.locator(".page-hero + [role='status']")).toContainText(
    "Spotify is blocking requests until 12 Oct 2026, 12:00.",
  );
});

test("clears history when a request discovers an expired session", async ({
  page,
}) => {
  const { expire } = await installFixture(page);
  await page.goto("/history");
  await expect(page.locator("[data-listen-id='42']")).toBeVisible();
  expire();
  await page.getByRole("button", { name: "Previous 30 days" }).click();
  await expect(page).toHaveURL(/\/login$/);
  await expect(page.getByRole("grid")).toHaveCount(0);
});

test("shows an empty history and uses the tablet rail", async ({ page }) => {
  await installFixture(page, { empty: true });
  await page.setViewportSize({ width: 1000, height: 800 });
  await page.goto("/history?period=all");
  await expect(
    page.getByText("Nothing played yet", { exact: true }),
  ).toBeVisible();
  await expect(page.getByText(/^Nothing played yet[.]?$/)).toHaveCount(1);
  await expect(
    page.getByRole("columnheader", { name: "Album name" }),
  ).toHaveCount(0);
  await expect(
    page.getByRole("columnheader", { name: "Duration" }),
  ).toBeVisible();
  await expect(page.getByRole("link", { name: "History" })).toHaveAttribute(
    "aria-current",
    "page",
  );
});

for (const [layout, width] of [
  ["desktop", 1440],
  ["rail", 1000],
  ["phone", 390],
] as const) {
  for (const colorScheme of ["dark", "light"] as const) {
    test(`applies brand, hero and row styles on ${layout} in ${colorScheme} mode`, async ({
      page,
    }) => {
      await installFixture(page);
      await page.emulateMedia({ colorScheme, reducedMotion: "reduce" });
      await page.setViewportSize({ width, height: 900 });
      await page.goto("/history");

      const brand = page
        .getByRole("link", {
          name: layout === "phone" ? "Overview" : "Your Spotify",
          exact: true,
        })
        .locator(".brand-mark");
      await expect(brand).toBeVisible();
      await expect(brand).toHaveCSS(
        "--logo-main",
        colorScheme === "dark" ? "#b7a7ff" : "#513cb3",
      );

      const hero = page.locator(".page-hero");
      const expected =
        colorScheme === "dark" ? "rgb(255, 255, 255)" : "rgb(27, 26, 30)";
      await expect(hero).toHaveCSS("color", expected);
      await expect(hero.getByRole("heading", { name: "History" })).toHaveCSS(
        "color",
        expected,
      );
      await expect(
        hero.getByRole("link", { name: "Fixture Track 1" }),
      ).toHaveCSS("color", expected);
      await expect(
        hero.getByRole("button", { name: "Choose dates: Last 30 days" }),
      ).toHaveCSS("color", expected);
      const lastPlayed = hero.getByText(/^Last played /);
      const metaColor =
        colorScheme === "dark" ? "1 1 1" : "0.105882 0.101961 0.117647";
      await expect(lastPlayed).toHaveCSS(
        "color",
        `color(srgb ${metaColor} / 0.88)`,
      );

      const row = page.locator("[data-listen-id='42']");
      await expect(row).toHaveCSS("min-height", "52px");
      await expect(row).toHaveCSS("font-size", "16px");
      await expect(row).toHaveCSS("border-bottom-style", "solid");
      await expect(row).toHaveCSS("border-bottom-width", "1px");
      await expect(row).toHaveCSS("border-bottom-color", /\/ 0\.7\)$/);
      await expect(row).toHaveCSS("user-select", "none");
      await expect(row).toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
      await row.hover();
      await expect(row).toHaveCSS("background-color", /\/ 0\.06\)$/);
      await row.press("Space");
      await expect(row).toHaveAttribute("aria-selected", "true");
      await expect(row).toHaveCSS("background-color", /\/ 0\.12\)$/);
      await row.press("Escape");
      await expect(row).toHaveAttribute("aria-selected", "false");
      await expect(row).toBeFocused();
      const options = row.getByRole("button", {
        name: "Options for Fixture Track 1",
      });
      if (layout === "phone") await expect(options).toBeHidden();
      else await expect(options).toBeVisible();
    });
  }
}

test.describe("touch history", () => {
  test.use({
    hasTouch: true,
    isMobile: true,
    viewport: { width: 390, height: 844 },
  });

  for (const colorScheme of ["dark", "light"] as const) {
    test(`loads more history near the end of the phone list in ${colorScheme} mode`, async ({
      page,
    }) => {
      await installFixture(page);
      await page.emulateMedia({ colorScheme });
      await page.goto("/history");

      const last = page.locator("[data-listen-id='1']");
      await expect(last).toHaveCount(0);
      await page.locator("[data-listen-id='3']").scrollIntoViewIfNeeded();
      await expect(last).toBeVisible();
    });
  }

  test("opens the row menu on a long press", async ({ page }) => {
    await installFixture(page);
    await page.goto("/history");
    const first = page.locator("[data-listen-id='42']");
    await expect(first).toBeVisible();
    const box = (await first.boundingBox())!;
    const touch = await page.context().newCDPSession(page);
    await touch.send("Input.dispatchTouchEvent", {
      type: "touchStart",
      touchPoints: [{ x: box.x + box.width / 2, y: box.y + box.height / 2 }],
    });
    await expect(
      page.getByRole("menuitem", { name: "Remove listen" }),
    ).toBeVisible();
    await touch.send("Input.dispatchTouchEvent", {
      type: "touchEnd",
      touchPoints: [],
    });
    await page.getByRole("menuitem", { name: "Remove listen" }).click();
    await expect(first).toHaveCount(0);
  });
});

test("warns two weeks before Spotify expiry and returns to the selected period after reconnecting", async ({
  page,
}) => {
  const options = {
    spotifyOauthAvailable: true,
    spotifyAuthorizedAt: "2026-04-28T12:00:00Z",
  };
  await installFixture(page, options);
  const destination = "/history?period=month&at=2026-10-10";
  const warning = page.getByText("Your Spotify connection may expire", {
    exact: false,
  });
  const dialog = page.getByRole("dialog", {
    name: "Refresh your Spotify authorization",
  });

  await page.goto("/settings/account");
  await expect(
    page.getByRole("region", { name: "Spotify connection" }),
  ).toContainText("October 25, 2026");
  await page.goto(destination);
  await expect(page.getByRole("grid")).toBeVisible();
  await expect(warning).toHaveCount(0);

  options.spotifyAuthorizedAt = "2026-04-27T12:00:00Z";
  await page.reload();
  await expect(warning).toContainText("October 24, 2026");
  await expect(page.getByRole("grid")).toBeVisible();
  await expect(dialog).toHaveCount(0);
  await page.route("**/oauth/spotify", (route) => {
    options.spotifyAuthorizedAt = now.toISOString();
    return route.fulfill({ status: 303, headers: { location: "/" } });
  });
  await page
    .getByRole("link", { name: "Reconnect Spotify to keep collecting listens" })
    .click();
  await expect(page).toHaveURL(destination);
  await expect(page.getByRole("grid")).toBeVisible();
  await expect(warning).toHaveCount(0);
});

test("only a confirmed Spotify rejection opens a dialog and its dismissal stays with the account and grant", async ({
  page,
}) => {
  const options = {
    userID: "original",
    spotifyOauthAvailable: true,
    spotifyAuthorizedAt: "2026-04-12T12:00:00Z",
    reauth: false,
  };
  await installFixture(page, options);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/history");
  const dialog = page.getByRole("dialog", {
    name: "Refresh your Spotify authorization",
  });
  const warning = page.getByText("Your Spotify connection may have expired.");
  await expect(warning).toBeVisible();
  await expect(dialog).toHaveCount(0);

  options.reauth = true;
  await page.reload();
  await expect(dialog).toContainText("resume collecting your plays");
  await expect(warning).toHaveCount(0);
  await page.keyboard.press("Escape");
  await expect(dialog).toHaveCount(0);
  await expect(page.locator("main")).toBeFocused();
  await page.reload();
  await expect(page.getByRole("grid")).toBeVisible();
  await expect(dialog).toHaveCount(0);

  options.spotifyAuthorizedAt = "2026-04-13T12:00:00Z";
  await page.reload();
  await expect(dialog).toBeVisible();
  await dialog.getByRole("button", { name: "Remind me later" }).click();
  await expect(dialog).toHaveCount(0);

  options.userID = "another";
  await page.reload();
  await expect(dialog).toBeVisible();
});

test("shows no expiry warning when Spotify sign-in is unavailable or the authorization date is unknown", async ({
  page,
}) => {
  const options = {
    spotifyOauthAvailable: false,
    spotifyAuthorizedAt: "2026-04-12T12:00:00Z" as string | undefined,
  };
  await installFixture(page, options);
  await page.goto("/history");
  await expect(page.getByRole("grid")).toBeVisible();
  const warning = page.getByRole("link", {
    name: "Reconnect Spotify to keep collecting listens",
  });
  await expect(warning).toHaveCount(0);

  options.spotifyOauthAvailable = true;
  options.spotifyAuthorizedAt = undefined;
  await page.reload();
  await expect(page.getByRole("grid")).toBeVisible();
  await expect(warning).toHaveCount(0);
});
