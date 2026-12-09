import { expect, test, type Page } from "@playwright/test";

test.use({ locale: "en-US", timezoneId: "Europe/Helsinki" });

// 9 December 2026, 12:00 in Helsinki.
const now = new Date("2026-12-09T10:00:00Z");

type Period = { start: string; end: string };

async function installFixture(page: Page) {
  const periods: Period[] = [];
  // A frozen Date.now() makes Vue skip outer listeners for events an inner
  // component already handled, so let the clock run from this moment.
  await page.clock.setSystemTime(now);
  await page.route("**/api/yourspotify.v1.*/**", async (route) => {
    const method = new URL(route.request().url()).pathname.split("/").at(-1);
    const request = route.request().postDataJSON() ?? {};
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
      case "GetPreferences":
        return route.fulfill({ json: { preferences: { metric: "number" } } });
      case "GetTop":
        if (request.period) periods.push(request.period);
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
  return periods;
}

const day = (page: Page, value: string) =>
  page.locator(`[data-value="${value}"]:not([data-outside-view])`);

test("picks a range across two months and applies it to the URL", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const periods = await installFixture(page);
  await page.goto("/top/songs?period=month");
  const trigger = page.getByRole("button", {
    name: "Choose dates: This month",
  });
  await trigger.click();

  const picker = page.getByRole("dialog", { name: "Choose dates" });
  await expect(picker).toBeVisible();
  await expect(picker.locator("table")).toHaveCount(2);
  await expect(picker).toContainText("November 2026");
  await expect(picker).toContainText("December 2026");
  // The current month is selected so far and today is marked.
  await expect(day(page, "2026-12-01")).toHaveAttribute(
    "data-selection-start",
    "true",
  );
  await expect(day(page, "2026-12-09")).toHaveAttribute(
    "data-selection-end",
    "true",
  );
  await expect(day(page, "2026-12-09")).toHaveAttribute("aria-current", "date");
  await expect(day(page, "2026-12-01")).toBeFocused();
  // No future days or months.
  await expect(day(page, "2026-12-10")).toHaveAttribute(
    "aria-disabled",
    "true",
  );
  await expect(
    picker.getByRole("button", { name: "Next month" }),
  ).toBeDisabled();
  await expect(
    picker.getByRole("button", { name: "This month" }),
  ).toHaveAttribute("aria-pressed", "true");
  await expect(
    picker.getByRole("button", { name: "Last month" }),
  ).toHaveAttribute("aria-pressed", "false");

  await day(page, "2026-11-03").click();
  await expect(picker).toContainText("Pick an end date");
  await expect(picker.getByRole("button", { name: "Apply" })).toBeDisabled();
  await day(page, "2026-11-20").hover();
  await expect(day(page, "2026-11-12")).toHaveAttribute("data-highlighted", "");
  await day(page, "2026-11-20").click();
  await expect(picker).toContainText("Nov 3 – Nov 20, 2026 · 18 days");
  await picker.getByRole("button", { name: "Apply" }).click();

  await expect(picker).toHaveCount(0);
  await expect(page).toHaveURL(/period=custom&from=2026-11-03&to=2026-11-20$/);
  await expect(
    page.getByRole("button", { name: "Choose dates: Nov 3 – Nov 20, 2026" }),
  ).toBeFocused();
  await expect
    .poll(() => periods.at(-1))
    .toStrictEqual({
      start: "2026-11-02T21:59:59.999Z",
      end: "2026-11-20T22:00:00Z",
    });
});

test("works from the keyboard and cancels with Escape", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await installFixture(page);
  await page.goto("/top/songs?period=custom&from=2026-10-05&to=2026-10-11");
  const trigger = page.getByRole("button", {
    name: "Choose dates: Oct 5 – Oct 11, 2026",
  });
  await trigger.focus();
  await page.keyboard.press("Enter");
  const picker = page.getByRole("dialog", { name: "Choose dates" });
  await expect(picker).toContainText("October 2026");
  await expect(day(page, "2026-10-05")).toBeFocused();

  await page.keyboard.press("ArrowRight");
  await expect(day(page, "2026-10-06")).toBeFocused();
  await page.keyboard.press("Enter");
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("PageDown");
  await expect(day(page, "2026-11-13")).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(picker).toContainText("Oct 6 – Nov 13, 2026 · 39 days");
  await page.keyboard.press("PageUp");
  await page.keyboard.press("PageUp");
  await expect(day(page, "2026-09-13")).toBeFocused();
  await expect(picker).toContainText("September 2026");

  await page.keyboard.press("Escape");
  await expect(picker).toHaveCount(0);
  await expect(trigger).toBeFocused();
  await expect(page).toHaveURL(/from=2026-10-05&to=2026-10-11$/);

  // Reopening starts from the applied period again, and an outside click
  // also cancels.
  await page.keyboard.press("Enter");
  await expect(picker).toContainText("Oct 5 – Oct 11, 2026 · 7 days");
  await page.getByRole("heading", { name: "Top songs" }).click();
  await expect(picker).toHaveCount(0);
  await expect(page).toHaveURL(/from=2026-10-05&to=2026-10-11$/);
});

test("typed dates move the calendar and apply with Enter", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await installFixture(page);
  await page.goto("/top/songs?period=week");
  await page.getByRole("button", { name: "Choose dates: This week" }).click();
  const picker = page.getByRole("dialog", { name: "Choose dates" });
  const segment = (field: "From" | "To", part: string) =>
    picker
      .getByRole("group", { name: field, exact: true })
      .getByRole("spinbutton", { name: part });
  await segment("From", "month").click();
  await page.keyboard.type("02142025");
  await expect(picker).toContainText("Feb 14, 2025 – Dec 9, 2026");
  await segment("To", "month").click();
  await page.keyboard.type("03012025");
  await expect(picker).toContainText("Feb 14 – Mar 1, 2025 · 16 days");
  await expect(picker).toContainText("February 2025");
  await expect(picker).toContainText("March 2025");
  await expect(day(page, "2025-02-20")).toHaveAttribute(
    "data-selected",
    "true",
  );

  // An end before the start cannot be applied.
  await segment("To", "year").click();
  await page.keyboard.type("2024");
  await expect(picker).toContainText("Pick an end date on or after the start");
  await expect(picker.getByRole("button", { name: "Apply" })).toBeDisabled();
  await segment("To", "year").click();
  await page.keyboard.type("2025");
  await page.keyboard.press("Enter");
  await expect(picker).toHaveCount(0);
  await expect(page).toHaveURL(/period=custom&from=2025-02-14&to=2025-03-01$/);
});

test("shortcuts apply at once and show which one is active", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await installFixture(page);
  await page.goto("/top/songs?period=day");
  const open = () =>
    page.getByRole("button", { name: /^Choose dates: / }).click();
  const picker = page.getByRole("dialog", { name: "Choose dates" });

  await open();
  // The period buttons already offer the last 7 and 30 days.
  await expect(
    picker.getByRole("button", { name: "Last 30 days" }),
  ).toHaveCount(0);
  await picker.getByRole("button", { name: "Last 90 days" }).click();
  await expect(picker).toHaveCount(0);
  await expect(page).toHaveURL(/period=custom&from=2026-09-11&to=2026-12-09$/);

  await open();
  await expect(
    picker.getByRole("button", { name: "Last 90 days" }),
  ).toHaveAttribute("aria-pressed", "true");
  await picker.getByRole("button", { name: "Last month" }).click();
  // The previous month stays a month, so the arrows keep stepping.
  await expect(page).toHaveURL(/period=month&at=2026-11-01$/);
  await expect(
    page.getByRole("button", { name: "Choose dates: November" }),
  ).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Previous month" }),
  ).toBeVisible();
});

test.describe("on a 320px phone", () => {
  test.use({
    hasTouch: true,
    isMobile: true,
    viewport: { width: 320, height: 640 },
  });

  for (const colorScheme of ["light", "dark"] as const) {
    test(`shows one month that fits and responds to taps in ${colorScheme} mode`, async ({
      page,
    }) => {
      await page.emulateMedia({ colorScheme, reducedMotion: "reduce" });
      await installFixture(page);
      await page.goto("/top/songs?period=month");
      await page.getByRole("button", { name: /^Choose dates: / }).tap();
      const picker = page.getByRole("dialog", { name: "Choose dates" });
      await expect(picker.locator("table")).toHaveCount(1);
      await expect(picker).toContainText("December 2026");
      const box = (await picker.boundingBox())!;
      expect(box.x).toBeGreaterThanOrEqual(0);
      expect(box.x + box.width).toBeLessThanOrEqual(320);
      expect(
        await page.evaluate(() => document.documentElement.scrollWidth),
      ).toBeLessThanOrEqual(320);
      const cell = (await day(page, "2026-12-02").boundingBox())!;
      expect(cell.width).toBeGreaterThanOrEqual(36);

      await picker.getByRole("button", { name: "Previous month" }).tap();
      await expect(picker).toContainText("November 2026");
      await day(page, "2026-11-28").tap();
      await day(page, "2026-11-02").tap();
      await expect(picker).toContainText("Nov 2 – Nov 28, 2026 · 27 days");
      // The selected caps read clearly against the band in both themes.
      const cap = day(page, "2026-11-02");
      const [color, background] = await cap.evaluate((node) => {
        const style = getComputedStyle(node);
        return [style.color, style.backgroundColor];
      });
      expect(color).not.toBe(background);
      await picker.getByRole("button", { name: "Apply" }).tap();
      await expect(page).toHaveURL(/from=2026-11-02&to=2026-11-28$/);
    });
  }
});
