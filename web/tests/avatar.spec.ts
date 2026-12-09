import { expect, test, type Locator, type Page } from "@playwright/test";

const picture = "https://i.scdn.co/image/ab6775700000ee85-fixture";
const avatar = `<svg xmlns="http://www.w3.org/2000/svg" width="300" height="300"><rect width="300" height="300" fill="#c2577a"/><circle cx="150" cy="120" r="56" fill="#fde7d4"/></svg>`;

async function fakeAccount(
  page: Page,
  {
    imageUrl = picture,
    image = "ok",
    reauth = false,
  }: { imageUrl?: string; image?: "ok" | "missing"; reauth?: boolean } = {},
) {
  const preferences = {
    theme: "light",
    timezone: "",
    dateFormat: "default",
    weekStartsOn: 1,
    metric: "number",
    groupHistory: false,
  };
  const calls: { method: string; input: Record<string, unknown> }[] = [];
  const pictures: string[] = [];
  let authenticated = true;
  await page.addInitScript(() => {
    if (!sessionStorage.getItem("avatar-spec-started")) {
      sessionStorage.setItem("avatar-spec-started", "1");
      localStorage.setItem("yourspotify-theme", "light");
    }
  });
  await page.route("https://i.scdn.co/**", (route) => {
    pictures.push(route.request().url());
    return image === "ok"
      ? route.fulfill({ contentType: "image/svg+xml", body: avatar })
      : route.fulfill({ status: 404, body: "" });
  });
  await page.route("**/api/**", async (route) => {
    const method =
      new URL(route.request().url()).pathname.split("/").at(-1) ?? "";
    const input = route.request().postDataJSON() ?? {};
    calls.push({ method, input });
    switch (method) {
      case "GetSession":
        return route.fulfill({
          json: authenticated
            ? {
                user: {
                  id: "1",
                  displayName: "Lelilolzh",
                  admin: false,
                  timezone: "UTC",
                  dateFormat: "default",
                  weekStartsOn: 1,
                  spotifyReauthRequired: reauth,
                  imageUrl,
                },
              }
            : {},
        });
      case "Logout":
        authenticated = false;
        return route.fulfill({ json: {} });
      case "GetPreferences":
        return route.fulfill({
          json: { preferences, displayName: "Lelilolzh", shareToken: "" },
        });
      case "UpdatePreferences":
        Object.assign(preferences, input);
        return route.fulfill({ json: { preferences } });
      default:
        return route.fulfill({ json: {} });
    }
  });
  return { calls, pictures };
}

const sidebarAvatar = (page: Page) =>
  page.locator(".sidebar .account .account-avatar");
const heroCover = (page: Page) => page.locator(".page-hero .cover-frame");

async function expectLoaded(image: Locator) {
  await expect(image).toBeVisible();
  await expect
    .poll(() =>
      image.evaluate(
        (element: HTMLImageElement) => element.complete && element.naturalWidth,
      ),
    )
    .toBeGreaterThan(0);
}

test("shows the Spotify picture in the sidebar and on Settings", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const { pictures } = await fakeAccount(page);
  await page.goto("/settings/account");

  const sidebar = sidebarAvatar(page);
  await expectLoaded(sidebar.locator("img"));
  await expect(sidebar).toHaveAttribute("data-loaded", "");
  await expect(sidebar.getByText("L", { exact: true })).toBeHidden();
  await expect(sidebar.locator("img")).toHaveAttribute(
    "referrerpolicy",
    "no-referrer",
  );
  const box = (await sidebar.boundingBox())!;
  expect([box.width, box.height]).toStrictEqual([26, 26]);

  const hero = heroCover(page);
  await expectLoaded(hero.locator("img.loaded"));
  await expect(hero).toHaveCSS("border-radius", "50%");
  expect(new Set(pictures)).toStrictEqual(new Set([picture]));
});

test("falls back to the initial when the picture does not load", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const { pictures } = await fakeAccount(page, { image: "missing" });
  await page.goto("/settings/account");

  const sidebar = sidebarAvatar(page);
  await expect.poll(() => pictures.length).toBeGreaterThan(0);
  // The failed picture is removed instead of showing a broken image.
  await expect(sidebar.locator("img")).toHaveCount(0);
  await expect(sidebar).not.toHaveAttribute("data-loaded");
  await expect(sidebar.getByText("L", { exact: true })).toBeVisible();
  const box = (await sidebar.boundingBox())!;
  expect([box.width, box.height]).toStrictEqual([26, 26]);

  const hero = heroCover(page);
  await expect(hero.locator("img")).toHaveCount(0);
  await expect(hero.getByText("L", { exact: true })).toBeVisible();

  await page.getByRole("button", { name: "Account" }).click();
  const menu = page.getByRole("menu");
  await expect(menu.locator(".account-avatar img")).toHaveCount(0);
  await expect(menu.locator(".account-avatar")).toHaveText("L");
});

test("shows the initial without requesting a picture when there is none", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const { pictures } = await fakeAccount(page, { imageUrl: "", reauth: true });
  await page.goto("/settings/account");
  const sidebar = sidebarAvatar(page);
  await expect(sidebar).toHaveText("L");
  await expect(sidebar.locator("img")).toHaveCount(0);
  await expect(heroCover(page).locator("img")).toHaveCount(0);

  await page.getByRole("button", { name: "Account" }).click();
  await expect(page.getByRole("menu")).toContainText("Spotify sign-in needed");
  expect(pictures).toStrictEqual([]);
});

test("account menu lists the account, its pages, the theme and log out", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const { calls } = await fakeAccount(page);
  await page.goto("/settings/account");
  const trigger = page.getByRole("button", { name: "Account" });
  await expect(trigger).toContainText("Lelilolzh");

  // Keyboard: open, walk to the theme control, move along it and choose.
  await trigger.focus();
  await page.keyboard.press("Enter");
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(menu.locator(".account-menu-name")).toHaveText("Lelilolzh");
  await expect(menu).toContainText("Signed in with Spotify");
  await expectLoaded(menu.locator(".account-avatar img"));
  await expect(menu.getByRole("menuitem")).toHaveText([
    "Settings",
    "Removed listens",
    "Log out",
  ]);
  const themes = menu.getByRole("group", { name: "Theme" });
  await expect(themes.getByRole("menuitemradio")).toHaveText([
    "System",
    "Light",
    "Dark",
  ]);
  await expect(
    themes.getByRole("menuitemradio", { name: "Light" }),
  ).toHaveAttribute("aria-checked", "true");
  // Log out comes last, after a divider.
  await expect(
    menu.locator("[role=menuitem], [role=separator]").last(),
  ).toHaveText("Log out");

  await expect(menu.getByRole("menuitem", { name: "Settings" })).toBeFocused();
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("ArrowDown");
  const system = themes.getByRole("menuitemradio", { name: "System" });
  const dark = themes.getByRole("menuitemradio", { name: "Dark" });
  await expect(system).toBeFocused();
  await page.keyboard.press("ArrowRight");
  await page.keyboard.press("ArrowRight");
  await expect(dark).toBeFocused();
  await page.keyboard.press("ArrowRight");
  await expect(dark).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(page.locator("body")).toHaveClass(/dark-vars/);
  // The menu stays open so the choice can be compared.
  await expect(dark).toHaveAttribute("aria-checked", "true");
  await expect(dark).toBeFocused();
  await page.keyboard.press("ArrowLeft");
  await expect(
    themes.getByRole("menuitemradio", { name: "Light" }),
  ).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(menu).toHaveCount(0);
  await expect(trigger).toBeFocused();
  expect(
    calls
      .filter(({ method }) => method === "UpdatePreferences")
      .map(({ input }) => input),
  ).toStrictEqual([{ theme: "dark" }]);

  // The pages open from the menu.
  await trigger.click();
  await page.getByRole("menuitem", { name: "Removed listens" }).click();
  await expect(page).toHaveURL(/\/history\?removed=1/);

  await trigger.click();
  await page.getByRole("menuitem", { name: "Log out" }).click();
  await expect(page).toHaveURL(/\/login$/);
  expect(calls.some(({ method }) => method === "Logout")).toBe(true);
});

test.describe("touch", () => {
  test.use({ hasTouch: true });

  test("account menu works by touch beside the narrow sidebar", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1000, height: 800 });
    const { calls } = await fakeAccount(page);
    await page.goto("/settings/account");
    const trigger = page.getByRole("button", { name: "Account" });
    await expect(trigger.locator(".username")).toBeHidden();
    await trigger.tap();
    const menu = page.getByRole("menu");
    await expect(menu).toBeVisible();
    // Beside the 64px rail rather than over it.
    const rail = (await page.locator(".sidebar").boundingBox())!;
    const box = (await menu.boundingBox())!;
    expect(box.x).toBeGreaterThanOrEqual(rail.x + rail.width);
    expect(box.y + box.height).toBeLessThanOrEqual(800);
    await expect(menu.locator(".account-menu-name")).toHaveText("Lelilolzh");

    await menu.getByRole("menuitemradio", { name: "Dark" }).tap();
    await expect(page.locator("body")).toHaveClass(/dark-vars/);
    await menu.getByRole("menuitemradio", { name: "System" }).tap();
    await expect(
      menu.getByRole("menuitemradio", { name: "System" }),
    ).toHaveAttribute("aria-checked", "true");
    expect(
      calls
        .filter(({ method }) => method === "UpdatePreferences")
        .map(({ input }) => input),
    ).toStrictEqual([{ theme: "dark" }, { theme: "follow" }]);

    await menu.getByRole("menuitem", { name: "Settings" }).tap();
    await expect(menu).toHaveCount(0);
    await expect(page).toHaveURL(/\/settings\/account$/);
  });

  test("phone sheet shows the same account header and theme control", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await fakeAccount(page);
    await page.goto("/settings/account");
    await page.getByRole("button", { name: "More", exact: true }).tap();
    const sheet = page.getByRole("dialog", { name: "More" });
    const account = sheet.getByRole("region", { name: "Lelilolzh" });
    await expect(account).toContainText("Signed in with Spotify");
    await expectLoaded(account.locator(".account-avatar img"));
    const themes = sheet.getByRole("radiogroup", { name: "Theme" });
    await expect(themes.getByRole("radio")).toHaveText([
      "System",
      "Light",
      "Dark",
    ]);
    await themes.getByRole("radio", { name: "Dark" }).tap();
    await expect(page.locator("body")).toHaveClass(/dark-vars/);
    await expect(themes.getByRole("radio", { name: "Dark" })).toHaveAttribute(
      "aria-checked",
      "true",
    );
    await page.keyboard.press("ArrowLeft");
    await expect(themes.getByRole("radio", { name: "Light" })).toBeFocused();
    await sheet.getByRole("button", { name: "Log out" }).tap();
    await expect(page).toHaveURL(/\/login$/);
  });
});
