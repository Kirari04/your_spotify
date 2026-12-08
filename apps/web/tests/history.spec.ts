import { expect, test, type Page } from "@playwright/test";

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
    empty?: boolean;
  } = {},
) {
  let authenticated = options.authenticated ?? true;
  let failList = options.failOnce ?? false;
  const listens = options.empty ? [] : structuredClone(fixture);
  const updated: string[][] = [];
  await page.clock.setFixedTime(now);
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
      return route.fulfill({
        json: authenticated
          ? {
              user: {
                id: "fixture",
                displayName: "Fixture Listener",
                timezone: "UTC",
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
    if (method === "ListHistory") {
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
  };
}

test("loads the desktop list, fetches a second page, removes a keyboard selection and undoes it", async ({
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
  await expect(first).toContainText("3m 20s");
  await expect(
    page.getByText("Last played 11:59 AM · Fixture Artist"),
  ).toBeVisible();
  await expect(page.getByRole("grid")).toHaveCount(1);

  await page
    .getByRole("button", { name: "Load more" })
    .scrollIntoViewIfNeeded();
  await expect(page.locator("[data-listen-id='1']")).toBeVisible();
  await first.focus();
  await first.press("Space");
  await first.press("ArrowDown");
  await expect(second).toBeFocused();
  await second.press("Shift+Space");
  await second.press("Shift+F10");
  await page.getByRole("menuitem", { name: "Remove 2 listens" }).click();
  await expect(first).toHaveCount(0);
  await expect(second).toHaveCount(0);
  expect(updated).toStrictEqual([["42", "41"]]);
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(first).toBeVisible();
  expect(updated).toStrictEqual([
    ["42", "41"],
    ["42", "41"],
  ]);
});

test("period controls filter the list while keeping the all-time hero and support retry", async ({
  page,
}) => {
  await installFixture(page, { failOnce: true });
  await page.goto("/history");
  await expect(page.getByRole("alert")).toHaveText(
    "Could not load the listens.Try again",
  );
  await page.getByRole("button", { name: "Try again" }).click();
  await expect(page.locator("[data-listen-id='42']")).toBeVisible();
  await page.getByRole("button", { name: "Previous day" }).click();
  await expect(page.getByText("No listens in this period.")).toBeVisible();
  await expect(
    page.getByText("Last played 11:59 AM · Fixture Artist"),
  ).toBeVisible();
  await page.getByRole("checkbox", { name: "Only this period" }).uncheck();
  await expect(page.locator("[data-listen-id='42']")).toBeVisible();
  await page.getByRole("button", { name: "Choose dates: Yesterday" }).click();
  const dialog = page.getByRole("dialog", { name: "Choose dates" });
  await dialog.getByLabel("To").fill("2026-10-10");
  await dialog.getByRole("button", { name: "Apply" }).click();
  await expect(page).toHaveURL(/period=custom/);
  await expect(dialog).toHaveCount(0);
});

test("phone navigation supports theme, removed listens and logout", async ({
  page,
}) => {
  const { updated } = await installFixture(page);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/history?period=all");
  await expect(
    page.getByRole("columnheader", { name: "Duration" }),
  ).toHaveCount(0);
  const menu = page.getByRole("button", { name: "More", exact: true });
  await menu.click();
  await page.getByRole("menuitemradio", { name: "Light mode" }).click();
  await expect(page.locator("body")).toHaveClass("light-vars");
  await expect
    .poll(() => page.evaluate(() => document.documentElement.scrollWidth))
    .toBe(390);

  const first = page.locator("[data-listen-id='42']");
  await first.click({ button: "right" });
  await page
    .getByRole("menuitem", { name: "Remove listen", exact: true })
    .click();
  await expect(first).toHaveCount(0);

  await menu.click();
  await page.getByRole("menuitem", { name: "Removed listens" }).click();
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
  await page.getByRole("menuitem", { name: "Log out" }).click();
  await expect(page).toHaveURL(/\/login$/);
  await expect(
    page.getByRole("link", { name: "Log in with Spotify" }),
  ).toHaveAttribute("href", "/oauth/spotify");
  await expect(page.getByRole("grid")).toHaveCount(0);
});

test("redirects unauthenticated visitors on a direct History URL", async ({
  page,
}) => {
  await installFixture(page, { authenticated: false });
  await page.goto("/history?period=all");
  await expect(page).toHaveURL(/\/login$/);
  await expect(
    page.getByRole("heading", { name: "Your Spotify" }),
  ).toBeVisible();
});

test("clears history when a request discovers an expired session", async ({
  page,
}) => {
  const { expire } = await installFixture(page);
  await page.goto("/history");
  await expect(page.locator("[data-listen-id='42']")).toBeVisible();
  expire();
  await page.getByRole("button", { name: "Previous day" }).click();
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

test.describe("touch history", () => {
  test.use({
    hasTouch: true,
    isMobile: true,
    viewport: { width: 390, height: 844 },
  });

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
