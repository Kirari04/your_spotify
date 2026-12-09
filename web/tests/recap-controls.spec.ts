import { expect, test, type Page } from "@playwright/test";

const total = { listens: "24", durationMs: "3600000" };
const artist = {
  id: "artist-recap",
  name: "Fixture Artist",
  imageUrl: "/fixture-recap.svg",
  total,
};
const track = {
  id: "s".repeat(22),
  name: "Fixture Song",
  subtitle: artist.name,
  imageUrl: artist.imageUrl,
  total,
};
const overview = {
  total,
  days: [{ date: "2025-03-08", total }],
  timezone: "Europe/Helsinki",
  distinctTracks: "13",
  distinctArtists: "5",
};

async function installFixtures(page: Page) {
  const years: number[] = [];
  // Holds back the pictures until released, so a recap image stays in the
  // making.
  let gate: Promise<void> | undefined;
  function holdImages() {
    let release!: () => void;
    gate = new Promise((resolve) => (release = resolve));
    return () => {
      gate = undefined;
      release();
    };
  }
  await page.route("**/fixture-recap.svg", async (route) => {
    await gate;
    await route.fulfill({
      contentType: "image/svg+xml",
      body: '<svg xmlns="http://www.w3.org/2000/svg" width="112" height="112"><rect width="112" height="112" fill="#e9a27f"/></svg>',
    });
  });
  await page.route("**/api/**", (route) => {
    const method = new URL(route.request().url()).pathname.split("/").at(-1)!;
    const call = route.request().postDataJSON() ?? {};
    switch (method) {
      case "GetSession":
        return route.fulfill({
          json: {
            user: {
              id: "recap-owner",
              displayName: "Fixture Listener",
              timezone: "Europe/Helsinki",
              dateFormat: "en-US",
            },
          },
        });
      case "GetPreferences":
        return route.fulfill({
          json: { preferences: { theme: "follow", metric: "number" } },
        });
      case "GetRecap": {
        const year = call.year || 2026;
        years.push(year);
        return route.fulfill({
          json: {
            year,
            firstYear: 2023,
            currentYear: 2026,
            soFar: year === 2026,
            period: {
              start: `${year - 1}-12-31T22:00:00Z`,
              end:
                year === 2026
                  ? "2026-03-20T08:00:00Z"
                  : `${year}-12-31T22:00:00Z`,
            },
            current: overview,
            artists: [{ item: artist, rank: 1 }],
            tracks: [{ item: track, rank: 1 }],
            months: [{ date: `${year}-03-01`, total }],
          },
        });
      }
      default:
        return route.fulfill({
          status: 404,
          json: { code: "not_found", message: "Unstubbed RPC" },
        });
    }
  });
  return { years, holdImages };
}

async function expectYear(page: Page, year: number) {
  await expect(
    page.getByRole("heading", { name: `Recap ${year}`, exact: true }),
  ).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`[?&]year=${year}`));
}

for (const colorScheme of ["light", "dark"] as const) {
  test(`recap year and share controls work from the keyboard in ${colorScheme} theme`, async ({
    page,
  }) => {
    const { years } = await installFixtures(page);
    await page.emulateMedia({ colorScheme, reducedMotion: "reduce" });
    await page.goto("/recap");
    await expect(page.locator("body")).toHaveClass(
      colorScheme === "dark" ? /dark-vars/ : /light-vars/,
    );
    const controls = page.getByRole("group", { name: "Recap year" });
    const previous = controls.getByRole("button", { name: "Previous year" });
    const next = controls.getByRole("button", { name: "Next year" });
    const trigger = controls.getByRole("button", { name: "Choose year: 2026" });
    const share = page
      .locator(".page-bar")
      .getByRole("button", { name: "Share recap image" });
    await expect(trigger).toBeVisible();
    await expect(next).toBeDisabled();

    // The controls share one height and sit level with the page title.
    const title = page.getByRole("heading", {
      name: "Recap 2026",
      exact: true,
    });
    const [titleBox, groupBox, shareBox] = await Promise.all([
      title.boundingBox(),
      controls.boundingBox(),
      share.boundingBox(),
    ]);
    expect(groupBox!.height).toBe(shareBox!.height);
    expect(
      Math.abs(
        groupBox!.y +
          groupBox!.height / 2 -
          (titleBox!.y + titleBox!.height / 2),
      ),
    ).toBeLessThanOrEqual(2);

    await previous.focus();
    await page.keyboard.press("Enter");
    await expectYear(page, 2025);
    await expect(next).toBeEnabled();

    await page.keyboard.press("Tab");
    await expect(
      controls.getByRole("button", { name: "Choose year: 2025" }),
    ).toBeFocused();
    await page.keyboard.press("Enter");
    const menu = page.getByRole("menu");
    await expect(menu).toBeVisible();
    await expect(menu.getByRole("menuitemradio")).toHaveText([
      "2026",
      "2025",
      "2024",
      "2023",
    ]);
    await expect(
      menu.getByRole("menuitemradio", { name: "2025" }),
    ).toHaveAttribute("aria-checked", "true");
    await page.keyboard.press("Escape");
    await expect(menu).toBeHidden();
    await expect(
      controls.getByRole("button", { name: "Choose year: 2025" }),
    ).toBeFocused();

    await page.keyboard.press("Enter");
    await expect(menu).toBeVisible();
    await page.keyboard.press("End");
    await expect(
      menu.getByRole("menuitemradio", { name: "2023" }),
    ).toBeFocused();
    await page.keyboard.press("Enter");
    await expectYear(page, 2023);
    await expect(menu).toBeHidden();
    await expect(previous).toBeDisabled();

    await next.focus();
    await page.keyboard.press("Space");
    await expectYear(page, 2024);
    expect(years).toEqual([2026, 2025, 2023, 2024]);

    await share.focus();
    await expect(share).toBeFocused();
  });
}

test("recap controls fit one row at 320px and respond to touch", async ({
  browser,
}) => {
  const context = await browser.newContext({
    viewport: { width: 320, height: 640 },
    hasTouch: true,
    isMobile: true,
  });
  const page = await context.newPage();
  const { holdImages } = await installFixtures(page);
  await page.addInitScript(() => {
    Object.defineProperty(navigator, "canShare", { value: () => false });
  });
  for (const colorScheme of ["light", "dark"] as const) {
    await page.emulateMedia({ colorScheme, reducedMotion: "reduce" });
    await page.goto("/recap?year=2025");
    const controls = page.getByRole("group", { name: "Recap year" });
    const share = page
      .locator(".page-bar")
      .getByRole("button", { name: "Share recap image" });
    await expect(share).toHaveText("Share", { useInnerText: true });
    const [groupBox, shareBox] = await Promise.all([
      controls.boundingBox(),
      share.boundingBox(),
    ]);
    expect(groupBox!.y).toBe(shareBox!.y);
    expect(groupBox!.height).toBeGreaterThanOrEqual(34);
    expect(shareBox!.x + shareBox!.width).toBeLessThanOrEqual(320 - 16);
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBeLessThanOrEqual(320);

    // The controls stay at the top while the page scrolls.
    await page.evaluate(() => window.scrollTo(0, 600));
    await expect
      .poll(async () => (await controls.boundingBox())!.y)
      .toBeLessThan(groupBox!.y);
    expect((await controls.boundingBox())!.y).toBeGreaterThanOrEqual(0);
    await page.evaluate(() => window.scrollTo(0, 0));
  }

  await page
    .getByRole("group", { name: "Recap year" })
    .getByRole("button", { name: "Choose year: 2025" })
    .tap();
  await page.getByRole("menuitemradio", { name: "2024" }).tap();
  await expectYear(page, 2024);
  await page.getByRole("button", { name: "Next year" }).tap();
  await expectYear(page, 2025);

  // The button shows that the image is being made until it is ready.
  const release = holdImages();
  const download = page.waitForEvent("download");
  await page
    .locator(".page-bar")
    .getByRole("button", { name: "Share recap image" })
    .tap();
  const busy = page
    .locator(".page-bar")
    .getByRole("button", { name: "Creating recap image…" });
  await expect(busy).toHaveAttribute("aria-busy", "true");
  await expect(busy).toHaveAttribute("aria-disabled", "true");
  await expect(busy).toHaveText("Creating…", { useInnerText: true });
  release();
  expect((await download).suggestedFilename()).toBe("your-spotify-2025.png");
  await expect(
    page
      .locator(".page-bar")
      .getByRole("button", { name: "Share recap image" }),
  ).toHaveAttribute("aria-busy", "false");
  await context.close();
});
