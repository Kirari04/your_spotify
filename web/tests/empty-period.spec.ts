import { expect, test, type Page } from "@playwright/test";

// Monday 16 March 2026, 00:20 in Helsinki: just after midnight, when the
// day, the week and the last hour are all still empty.
const now = new Date("2026-03-15T22:20:00Z");

test.use({ locale: "en-US", timezoneId: "Europe/Helsinki" });

async function installEmptyHistory(page: Page) {
  await page.clock.setSystemTime(now);
  await page.route("**/api/yourspotify.v1.*/**", (route) => {
    const method = new URL(route.request().url()).pathname.split("/").at(-1)!;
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
        return route.fulfill({ json: { preferences: { metric: "number" } } });
      case "GetTop":
        return route.fulfill({ json: { items: [] } });
      default:
        // Every period answer is empty.
        return route.fulfill({ json: {} });
    }
  });
}

const emptyState = (page: Page) =>
  page.locator(".stats-empty", { has: page.getByRole("heading") });

test("overview keeps its page and offers wider and earlier windows", async ({
  page,
}) => {
  await installEmptyHistory(page);
  await page.goto("/overview?period=24h");
  await expect(
    page.getByRole("heading", { level: 1, name: "Overview" }),
  ).toBeVisible();
  // The strip still reads at zero.
  const strip = page.locator(".stats-strip");
  await expect(strip.getByText("Plays", { exact: true })).toBeVisible();
  await expect(strip.locator(".stats-stat-value").first()).toHaveText("0");
  const empty = emptyState(page);
  await expect(
    empty.getByRole("heading", {
      level: 2,
      name: "Nothing played in the last 24 hours",
    }),
  ).toBeVisible();
  await expect(empty).toContainText(
    "Plays show up here as soon as they are recorded.",
  );
  // Nothing is announced for a page that was opened empty.
  await expect(page.locator(".stats-empty-status")).toHaveText("");
  await expect(page.getByText("Nothing played in this period.")).toHaveCount(0);

  await empty.getByRole("button", { name: "Show the last 7 days" }).click();
  await expect(page).toHaveURL(/\/overview\?period=7d$/);
  await expect(
    page.getByRole("heading", { name: "Nothing played in the last 7 days" }),
  ).toBeVisible();
  // A change on the open page is announced once, politely.
  await expect(page.locator(".stats-empty-status")).toHaveText(
    "Nothing played in the last 7 days",
  );

  await page.goto("/overview?period=24h");
  await empty
    .getByRole("button", { name: "Show the previous 24 hours" })
    .click();
  await expect(page).toHaveURL(/\/overview\?period=24h&at=2026-03-15T00$/);
  await expect(
    page.getByRole("heading", {
      name: "No plays between Mar 14, 1:00 AM and Mar 15, 1:00 AM",
    }),
  ).toBeVisible();
});

test("overview names an empty calendar day and steps back by keyboard", async ({
  page,
}) => {
  await installEmptyHistory(page);
  await page.goto("/overview?period=day");
  const empty = emptyState(page);
  await expect(
    empty.getByRole("heading", { name: "Nothing played today yet" }),
  ).toBeVisible();
  const yesterday = empty.getByRole("button", { name: "Show yesterday" });
  await yesterday.focus();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/\/overview\?period=day&at=2026-03-15$/);
  await expect(
    page.getByRole("heading", { name: "Nothing played yesterday" }),
  ).toBeVisible();
});

test("habits keeps its strip and offers the last 24 hours after midnight", async ({
  page,
}) => {
  await installEmptyHistory(page);
  await page.goto("/habits?period=day");
  await expect(
    page.getByRole("heading", { level: 1, name: "Habits" }),
  ).toBeVisible();
  const strip = page.locator(".stats-strip");
  await expect(strip.getByText("Longest streak")).toBeVisible();
  await expect(strip.getByText("Active days")).toBeVisible();
  const empty = emptyState(page);
  await expect(
    empty.getByRole("heading", { level: 2, name: "Nothing played today yet" }),
  ).toBeVisible();
  await expect(empty.getByRole("button")).toHaveText([
    "Show the last 24 hours",
    "Show yesterday",
  ]);
  await empty.getByRole("button", { name: "Show the last 24 hours" }).click();
  await expect(page).toHaveURL(/\/habits\?period=24h$/);
  await expect(
    page.getByRole("heading", { name: "Nothing played in the last 24 hours" }),
  ).toBeVisible();
  await expect(empty.getByRole("button")).toHaveText([
    "Show the last 7 days",
    "Show the previous 24 hours",
  ]);
});

test("habits names a past month and widens to the year around it", async ({
  page,
}) => {
  await installEmptyHistory(page);
  await page.goto("/habits?period=month&at=2026-01-01");
  const empty = emptyState(page);
  await expect(
    empty.getByRole("heading", { name: "No plays in January 2026" }),
  ).toBeVisible();
  // A finished period is not "yet" to come.
  await expect(empty.locator("p")).toHaveCount(0);
  await empty.getByRole("button", { name: "Show December 2025" }).click();
  await expect(page).toHaveURL(/\/habits\?period=month&at=2025-12-01$/);
  await expect(
    page.getByRole("heading", { name: "No plays in December 2025" }),
  ).toBeVisible();
  await empty.getByRole("button", { name: "Show 2025" }).click();
  await expect(page).toHaveURL(/\/habits\?period=year&at=2025-12-01$/);
  await expect(
    page.getByRole("heading", { name: "No plays in 2025" }),
  ).toBeVisible();
});

test("a stepped-back window is named by its dates on a shared overview", async ({
  page,
}) => {
  await installEmptyHistory(page);
  await page.goto("/share/fixture-share?period=30d&at=2026-02-14");
  const empty = emptyState(page);
  await expect(
    empty.getByRole("heading", { name: "No plays between Jan 16 and Feb 14" }),
  ).toBeVisible();
  await empty
    .getByRole("button", { name: "Show the 12 months to Feb 2026" })
    .click();
  await expect(page).toHaveURL(
    /\/share\/fixture-share\?period=12m&at=2026-02-14$/,
  );
});

for (const scheme of ["light", "dark"] as const) {
  test(`the empty state fits a 320px touch screen in ${scheme}`, async ({
    browser,
  }) => {
    const context = await browser.newContext({
      viewport: { width: 320, height: 720 },
      hasTouch: true,
      isMobile: true,
      colorScheme: scheme,
      locale: "en-US",
      timezoneId: "Europe/Helsinki",
    });
    const page = await context.newPage();
    await installEmptyHistory(page);
    await page.goto("/habits?period=day");
    const empty = emptyState(page);
    await expect(
      empty.getByRole("heading", { name: "Nothing played today yet" }),
    ).toBeVisible();
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBeLessThanOrEqual(320);
    const button = empty.getByRole("button", { name: "Show yesterday" });
    const box = (await button.boundingBox())!;
    expect(box.height).toBeGreaterThanOrEqual(44);
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(320);
    // Readable text on the page background in either theme.
    const [color, background] = await empty
      .getByRole("heading")
      .evaluate((heading) => [
        getComputedStyle(heading).color,
        getComputedStyle(document.body).backgroundColor,
      ]);
    expect(color).not.toBe(background);
    await button.tap();
    await expect(page).toHaveURL(/\/habits\?period=day&at=2026-03-15$/);
    await context.close();
  });
}
