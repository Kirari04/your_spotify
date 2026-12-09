import { expect, test, type Locator, type Page } from "@playwright/test";

// Headless Chromium hides scrollbars by default. Menus and dialogs lock page
// scrolling, so a classic scrollbar is needed to see whether the page moves.
test.use({
  launchOptions: { ignoreDefaultArgs: ["--hide-scrollbars"] },
  viewport: { width: 1280, height: 720 },
});

const listens = Array.from({ length: 42 }, (_, index) => ({
  id: String(42 - index),
  trackId: String(index + 1).padStart(22, "a"),
  trackName: `Fixture Track ${index + 1}`,
  albumId: "album",
  albumName: "Fixture Album",
  artists: [{ id: "artist", name: "Fixture Artist" }],
  playedAt: new Date(Date.now() - (index + 1) * 60_000).toISOString(),
  durationMs: 200_000,
  removed: false,
}));

async function open(
  page: Page,
  path: string,
  colorScheme: "dark" | "light" = "light",
) {
  await page.route("**/api/**", (route) => {
    const method = route.request().url().split("/").at(-1);
    const request = route.request().postDataJSON() ?? {};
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
          json: { listens: listens.slice(0, request.pageSize) },
        });
      case "GetTop":
        return route.fulfill({
          json: {
            items: listens
              .slice(0, 12)
              .map((listen) => ({
                id: listen.trackId,
                name: listen.trackName,
                total: { listens: "3" },
              })),
          },
        });
      default:
        return route.fulfill({ status: 501, json: { code: "unimplemented" } });
    }
  });
  await page.emulateMedia({ colorScheme, reducedMotion: "reduce" });
  await page.goto(path);
}

// Rows and controls at the right edge of the page, compared before and while
// an overlay is open. Modal overlays hide the page from role queries, so the
// elements are held from before.
async function watchLayout(page: Page, ...elements: Locator[]) {
  for (const element of elements) await expect(element).toBeVisible();
  expect(
    await page.evaluate(
      () => window.innerWidth - document.documentElement.clientWidth,
    ),
  ).toBeGreaterThan(0);
  const handles = await Promise.all(
    elements.map((element) => element.elementHandle()),
  );
  const measure = () =>
    Promise.all(handles.map((handle) => handle!.boundingBox()));
  const before = await measure();
  return async () => expect(await measure()).toStrictEqual(before);
}

for (const colorScheme of ["dark", "light"] as const) {
  test(`history menus and dialogs keep the ${colorScheme} layout still`, async ({
    page,
  }) => {
    await open(page, "/history", colorScheme);
    const row = page.locator("[data-listen-id='40']");
    const unmoved = await watchLayout(
      page,
      row,
      page.getByRole("button", { name: /^Choose dates: / }),
    );
    const options = page.getByRole("button", {
      name: "Options for Fixture Track 3",
      exact: true,
    });
    const menu = page.getByRole("menu");

    await options.click();
    await expect(menu).toBeVisible();
    await unmoved();
    await page.keyboard.press("Escape");
    await expect(menu).toBeHidden();
    await expect(options).toBeFocused();

    await options.press("Enter");
    await expect(menu.getByRole("menuitem").first()).toBeFocused();
    await unmoved();
    await page.keyboard.press("Escape");
    await expect(options).toBeFocused();

    await row.click({ button: "right" });
    await expect(menu).toBeVisible();
    await unmoved();
    await page.keyboard.press("Escape");
    await expect(menu).toBeHidden();

    await page.keyboard.press("Control+k");
    await expect(page.getByRole("dialog")).toBeVisible();
    await unmoved();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog")).toBeHidden();
    await unmoved();
  });
}

test("the top songs track menu keeps the layout still", async ({ page }) => {
  await open(page, "/top/songs", "dark");
  const options = page.getByRole("button", {
    name: "Options for Fixture Track 3",
    exact: true,
  });
  const unmoved = await watchLayout(
    page,
    options,
    page.getByRole("button", {
      name: "Options for Fixture Track 12",
      exact: true,
    }),
  );
  await options.click();
  await expect(
    page.getByRole("menuitem", { name: "Play", exact: true }),
  ).toBeVisible();
  await unmoved();
  await page.mouse.click(700, 30);
  await expect(page.getByRole("menu")).toBeHidden();
  await expect(options).toBeFocused();
  await unmoved();
});

test("a narrow window without a kept gutter keeps the layout still", async ({
  page,
}) => {
  await page.setViewportSize({ width: 800, height: 720 });
  await open(page, "/history");
  const row = page.locator("[data-listen-id='40']");
  const unmoved = await watchLayout(
    page,
    row,
    page.getByRole("button", { name: /^Choose dates: / }),
  );
  await row.click({ button: "right" });
  await expect(page.getByRole("menu")).toBeVisible();
  await unmoved();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("menu")).toBeHidden();
  await unmoved();
});

test.describe("with touch", () => {
  test.use({ hasTouch: true });

  test("a tapped row menu keeps the layout still", async ({ page }) => {
    await open(page, "/history");
    const unmoved = await watchLayout(
      page,
      page.locator("[data-listen-id='40']"),
      page.getByRole("button", { name: /^Choose dates: / }),
    );
    await page
      .getByRole("button", { name: "Options for Fixture Track 3", exact: true })
      .tap();
    await expect(
      page.getByRole("menuitem", { name: "Remove listen" }),
    ).toBeVisible();
    await unmoved();
    await page.touchscreen.tap(700, 240);
    await expect(page.getByRole("menu")).toBeHidden();
    await unmoved();
  });
});
