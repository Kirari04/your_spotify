import { expect, test, type Page } from "@playwright/test";

test.use({ locale: "en-US", timezoneId: "Europe/Helsinki" });

// 9 December 2026, 12:00 in Helsinki.
const now = new Date("2026-12-09T10:00:00Z");

type Period = { start: string; end: string };
type Call = { method: string; period?: Period; shareToken?: string };

// The ranges the app asks for, with the exclusive start a millisecond early.
const ranges = {
  "24h": { start: "2026-12-08T10:59:59.999Z", end: "2026-12-09T11:00:00Z" },
  "7d": { start: "2026-12-02T21:59:59.999Z", end: "2026-12-09T22:00:00Z" },
  "30d": { start: "2026-11-09T21:59:59.999Z", end: "2026-12-09T22:00:00Z" },
  "12m": { start: "2025-12-31T21:59:59.999Z", end: "2026-12-31T22:00:00Z" },
  previous30d: {
    start: "2026-10-10T20:59:59.999Z",
    end: "2026-11-09T22:00:00Z",
  },
  november: { start: "2026-10-31T21:59:59.999Z", end: "2026-11-30T22:00:00Z" },
};

async function installFixture(page: Page, { clock = true } = {}) {
  const calls: Call[] = [];
  // Only the clock moves, so timers and Vue's event handling keep working.
  // Dates in another time zone than the browser's need the real clock.
  if (clock) await page.clock.setSystemTime(now);
  await page.route("**/api/yourspotify.v1.*/**", async (route) => {
    const method = new URL(route.request().url()).pathname.split("/").at(-1)!;
    const headers = await route.request().allHeaders();
    const request = route.request().postDataJSON() ?? {};
    const shareToken = headers["x-yourspotify-share-token"];
    calls.push({ method, period: request.period, shareToken });
    if (shareToken && shareToken !== "fixture-share") {
      return route.fulfill({
        status: 401,
        json: { code: "unauthenticated", message: "Invalid share link" },
      });
    }
    switch (method) {
      case "GetSession":
        return route.fulfill({
          json: {
            user: {
              id: "self",
              displayName: "Fixture Listener",
              timezone: "Europe/Helsinki",
              dateFormat: "en-US",
              weekStartsOn: 1,
            },
          },
        });
      case "GetShareInfo":
        return route.fulfill({
          json: {
            timezone: "Europe/Helsinki",
            dateFormat: "en-US",
            weekStartsOn: 1,
          },
        });
      case "GetPreferences":
        return route.fulfill({
          json: { preferences: { metric: "number", statsPeriod: "30d" } },
        });
      case "GetOverview":
        return route.fulfill({
          json: {
            total: { listens: "3", durationMs: "600000" },
            days: [
              {
                date: "2026-12-08",
                total: { listens: "3", durationMs: "600000" },
              },
            ],
            heatmap: [
              {
                weekday: 2,
                hour: 18,
                total: { listens: "3", durationMs: "600000" },
              },
            ],
            distinctTracks: "1",
            distinctArtists: "1",
          },
        });
      case "GetTop":
        return route.fulfill({
          json: {
            items: [
              {
                id: "song",
                name: "Fixture Song",
                subtitle: "Fixture Artist",
                total: { listens: "3", durationMs: "600000" },
              },
            ],
          },
        });
      default:
        return route.fulfill({ json: {} });
    }
  });
  const periods = (method = "GetOverview") =>
    calls.filter((call) => call.method === method).map((call) => call.period);
  return { calls, periods };
}

const periodButton = (page: Page, name: string) =>
  page.getByRole("group", { name: "Period" }).getByRole("button", { name });

test("statistics open on the last 30 days and compare with the 30 before", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const { periods } = await installFixture(page);
  await page.goto("/overview");

  await expect(periodButton(page, "Last 30 days")).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await expect(
    page.getByRole("button", { name: "Choose dates: Last 30 days" }),
  ).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Next 30 days" }),
  ).toBeDisabled();
  await expect.poll(() => periods()).toContainEqual(ranges["30d"]);
  await expect.poll(() => periods()).toContainEqual(ranges.previous30d);
  await expect(page.getByText("vs previous period").first()).toBeVisible();
  // The live window keeps the URL clean until the visitor picks something.
  await expect(page).toHaveURL(/\/overview$/);
});

test("the buttons choose each window, with names for assistive technology", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const { periods } = await installFixture(page);
  await page.goto("/overview");
  const group = page.getByRole("group", { name: "Period" });
  await expect(group.getByRole("button")).toHaveText([
    "24h",
    "7d",
    "30d",
    "12m",
    "All time",
  ]);

  for (const [name, span] of [
    ["Last 7 days", "7d"],
    ["Last 24 hours", "24h"],
    ["Last 12 months", "12m"],
  ] as const) {
    await periodButton(page, name).click();
    await expect(page).toHaveURL(new RegExp(`period=${span}$`));
    await expect(periodButton(page, name)).toHaveAttribute(
      "aria-pressed",
      "true",
    );
    await expect(
      page.getByRole("button", { name: `Choose dates: ${name}` }),
    ).toBeVisible();
    await expect.poll(() => periods()).toContainEqual(ranges[span]);
  }

  // The keyboard reaches and presses them like any other button.
  await periodButton(page, "Last 7 days").focus();
  await page.keyboard.press("Tab");
  await expect(periodButton(page, "Last 30 days")).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/period=30d$/);

  await periodButton(page, "All time").click();
  await expect(page).toHaveURL(/period=all$/);
  await expect(
    page.getByRole("button", { name: "Choose dates: All time" }),
  ).toBeVisible();
  await expect(page.getByRole("button", { name: /^Previous/ })).toHaveCount(0);
  await expect.poll(() => periods().at(-1)).toBeUndefined();
});

test("the arrows step a window by its length and come back to now", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const { periods } = await installFixture(page);
  await page.goto("/overview?period=30d");

  await page.getByRole("button", { name: "Previous 30 days" }).click();
  await expect(page).toHaveURL(/period=30d&at=2026-11-09$/);
  const stepped = page.getByRole("button", {
    name: "Choose dates: Oct 11 – Nov 9",
  });
  await expect(stepped).toBeVisible();
  await expect.poll(() => periods()).toContainEqual(ranges.previous30d);
  // The window stays the 30-day one, just earlier.
  await expect(periodButton(page, "Last 30 days")).toHaveAttribute(
    "aria-pressed",
    "true",
  );

  const next = page.getByRole("button", { name: "Next 30 days" });
  await expect(next).toBeEnabled();
  await next.focus();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/period=30d$/);
  await expect(
    page.getByRole("button", { name: "Choose dates: Last 30 days" }),
  ).toBeVisible();
  await expect(next).toBeDisabled();

  // A stepped link opens on the same dates, and the button returns to now.
  await page.goto("/overview?period=7d&at=2026-11-30");
  await expect(
    page.getByRole("button", { name: "Choose dates: Nov 24 – Nov 30" }),
  ).toBeVisible();
  await periodButton(page, "Last 7 days").click();
  await expect(page).toHaveURL(/period=7d$/);
  await expect(
    page.getByRole("button", { name: "Choose dates: Last 7 days" }),
  ).toBeVisible();
});

test("older calendar links keep their calendar period and arrows", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const { periods } = await installFixture(page);
  await page.goto("/overview?period=month&at=2026-11-05");

  await expect(
    page.getByRole("button", { name: "Choose dates: November" }),
  ).toBeVisible();
  await expect.poll(() => periods()).toContainEqual(ranges.november);
  await expect(
    page
      .getByRole("group", { name: "Period" })
      .getByRole("button", { pressed: true }),
  ).toHaveCount(0);
  await page.getByRole("button", { name: "Next month" }).click();
  await expect(page).toHaveURL(/period=month&at=2026-12-01$/);
  await expect(
    page.getByRole("button", { name: "Choose dates: This month" }),
  ).toBeVisible();
  await expect(page.getByRole("button", { name: "Next month" })).toBeDisabled();
});

test.describe("shared statistics", () => {
  // The visitor is elsewhere, and the windows follow the owner's days. The
  // fake clock would replace the Date that zoned dates build on, so these
  // tests use the real one with windows that ended before it.
  test.use({ timezoneId: "America/Los_Angeles" });

  test("a shared link opens on its window and keeps the share in the URL", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    const { calls, periods } = await installFixture(page, { clock: false });
    await page.goto("/share/fixture-share?period=7d&at=2026-11-30");

    await expect(periodButton(page, "Last 7 days")).toHaveAttribute(
      "aria-pressed",
      "true",
    );
    await expect(
      page.getByRole("button", { name: "Choose dates: Nov 24 – Nov 30" }),
    ).toBeVisible();
    // Helsinki midnights, not Los Angeles ones.
    await expect
      .poll(() => periods())
      .toContainEqual({
        start: "2026-11-23T21:59:59.999Z",
        end: "2026-11-30T22:00:00Z",
      });
    await page.getByRole("button", { name: "Previous 7 days" }).click();
    await expect(page).toHaveURL(
      /\/share\/fixture-share\?period=7d&at=2026-11-23$/,
    );
    await expect
      .poll(() => periods())
      .toContainEqual({
        start: "2026-11-16T21:59:59.999Z",
        end: "2026-11-23T22:00:00Z",
      });
    await periodButton(page, "Last 24 hours").click();
    await expect(page).toHaveURL(/\/share\/fixture-share\?period=24h$/);
    await expect(
      page.getByRole("button", { name: "Choose dates: Last 24 hours" }),
    ).toBeVisible();
    expect(
      calls.every(({ shareToken }) => shareToken === "fixture-share"),
    ).toBe(true);
  });

  test("a shared link without a period opens on the last 30 days", async ({
    page,
  }) => {
    const { periods } = await installFixture(page, { clock: false });
    await page.goto("/share/fixture-share");
    await expect(periodButton(page, "Last 30 days")).toHaveAttribute(
      "aria-pressed",
      "true",
    );
    await expect(page).toHaveURL(/\/share\/fixture-share$/);
    await expect.poll(() => periods().length).toBeGreaterThan(0);
    const { start, end } = periods()[0]!;
    // Thirty whole Helsinki days ending tonight, whatever today is.
    expect(start).toMatch(/T2[01]:59:59\.999Z$/);
    expect(end).toMatch(/T2[12]:00:00Z$/);
    const days = (Date.parse(end) - Date.parse(start)) / 86_400_000;
    expect(Math.round(days)).toBe(30);
    expect(Date.parse(end)).toBeGreaterThan(Date.now());
    expect(Date.parse(end) - Date.now()).toBeLessThanOrEqual(86_400_000);
  });
});

test.describe("on a phone", () => {
  test.use({ hasTouch: true, isMobile: true });

  for (const colorScheme of ["light", "dark"] as const) {
    test(`the buttons fit at 320px and answer taps in ${colorScheme} mode`, async ({
      page,
    }) => {
      await page.emulateMedia({ colorScheme });
      await page.setViewportSize({ width: 320, height: 700 });
      await installFixture(page);
      await page.goto("/overview");

      const group = page.getByRole("group", { name: "Period" });
      await expect(group).toBeVisible();
      for (const button of await group.getByRole("button").all()) {
        await expect(button).toBeInViewport({ ratio: 1 });
        const box = (await button.boundingBox())!;
        expect(box.height).toBeGreaterThanOrEqual(32);
      }
      const pressed = group.getByRole("button", { pressed: true });
      const colors = await pressed.evaluate((element) => {
        const style = getComputedStyle(element);
        return [style.color, style.backgroundColor];
      });
      expect(colors[0]).not.toBe(colors[1]);

      await periodButton(page, "Last 7 days").tap();
      await expect(page).toHaveURL(/period=7d$/);
      await page.getByRole("button", { name: "Previous 7 days" }).tap();
      await expect(page).toHaveURL(/period=7d&at=2026-12-02$/);
      await page.getByRole("button", { name: "Next 7 days" }).tap();
      await expect(page).toHaveURL(/period=7d$/);
      expect(
        await page.locator("body").evaluate((body) => body.scrollWidth),
      ).toBeLessThanOrEqual(320);
    });
  }
});
