import { expect, test, type Page } from "@playwright/test";

const adminMethods = [
  "GetAdminSettings",
  "UpdateAdminSettings",
  "ListUsers",
  "SetUserAdmin",
  "DeleteUser",
  "GetInstanceStatus",
  "GetSpotifyUsage",
  "GetISRCStatus",
  "PreviewISRCMerge",
  "GetUpdateStatus",
];

async function fakeInstance(
  page: Page,
  admin = true,
  update: object = {
    enabled: true,
    latestVersion: "0.0.1",
    checkedAt: "2026-12-09T08:00:00Z",
  },
) {
  const calls: { method: string; input: Record<string, unknown> }[] = [];
  const settings = {
    allowRegistrations: true,
    allowAffinity: true,
    spotifyDailyBudget: 4500,
    spotifyHourlyBudget: 300,
  };
  const users = [
    { id: "1", displayName: "Fixture Admin", admin },
    {
      id: "2",
      displayName: "Second Listener",
      admin: false,
      tracking: {
        lastCheckedAt: "2026-12-09T08:00:00Z",
        interruptionCount: "2",
        recordedSince: "2026-11-01T00:00:00Z",
        interruptions: [
          {
            startedAt: "2026-12-08T08:00:00Z",
            endedAt: "2026-12-09T08:00:00Z",
            cause: "CAUSE_AUTHORIZATION",
          },
          {
            startedAt: "2026-11-02T08:00:00Z",
            endedAt: "2026-11-02T10:00:00Z",
            cause: "CAUSE_COLLECTION",
          },
        ],
      },
    },
    {
      id: "3",
      displayName: "Third Listener",
      admin: false,
      spotifyReauthRequired: true,
    },
  ];
  await page.route("**/api/yourspotify.v1.*/**", (route) => {
    const method =
      new URL(route.request().url()).pathname.split("/").at(-1) ?? "";
    const input = route.request().postDataJSON() ?? {};
    calls.push({ method, input });
    const reply = (json: object) => route.fulfill({ json });
    switch (method) {
      case "GetSession":
        return reply({ user: { ...users[0], timezone: "UTC" } });
      case "GetPreferences":
        return reply({ preferences: { theme: "follow" } });
      case "GetAdminSettings":
        return reply({ settings });
      case "UpdateAdminSettings":
        Object.assign(settings, input);
        return reply({ settings });
      case "ListUsers":
        return reply({ users });
      case "GetInstanceStatus":
        return reply({
          listens: "184233",
          imports: [
            { status: "failure", count: "1" },
            { status: "progress", count: "1" },
            { status: "queued", count: "2" },
            { status: "success", count: "9" },
          ],
          musicbrainzEnabled: true,
          artists: "5210",
          musicbrainzChecked: "4980",
          databaseBytes: "412345678",
        });
      case "GetISRCStatus":
        return reply({
          lookupAvailable: true,
          lookupState: "rate-limited",
          checked: "80",
          remaining: "12",
        });
      case "GetSpotifyUsage":
        return reply({
          lastDay: { requests: "1210" },
          budget: {
            dailyLimit: String(settings.spotifyDailyBudget),
            used: "1210",
            hourlyLimit: String(settings.spotifyHourlyBudget),
            hourlyUsed: "54",
          },
        });
      case "GetUpdateStatus":
        return reply(update);
      case "ListImports":
        return reply({ imports: [] });
      default:
        return reply({});
    }
  });
  return { calls };
}

const sections = [
  { path: "overview", heading: "Spotify requests" },
  { path: "users", heading: "Manage accounts" },
  { path: "spotify", heading: "Background request limits" },
  { path: "data", heading: "Merge duplicate songs" },
  { path: "features", heading: "Affinity" },
];

test("an admin finds the admin panel and deep links each section", async ({
  page,
}) => {
  await page.clock.setFixedTime(new Date("2026-12-10T12:00:00Z"));
  await fakeInstance(page);
  await page.goto("/history");
  const main = page.getByRole("navigation", { name: "Main" });
  await main.getByRole("link", { name: "Admin" }).click();
  await expect(page).toHaveURL(/\/admin\/overview$/);
  await expect(
    page.getByRole("heading", { name: "Admin", exact: true }),
  ).toBeVisible();
  await expect(main.getByRole("link", { name: "Admin" })).toHaveAttribute(
    "aria-current",
    "page",
  );

  const tabs = page.getByRole("navigation", { name: "Admin" });
  await expect(tabs.getByRole("link")).toHaveText([
    "Overview",
    "Users",
    "Spotify & limits",
    "Data & maintenance",
    "Features",
  ]);
  const overview = page.getByRole("main");
  await expect(overview.getByText("184,233")).toBeVisible();
  await expect(overview.getByText("393 MB")).toBeVisible();
  await expect(
    overview.getByText("3 queued or running · 1 failed"),
  ).toBeVisible();
  await expect(overview.getByText("Waiting for Spotify")).toBeVisible();
  await expect(
    overview.getByText("4,980 of 5,210 artists checked"),
  ).toBeVisible();
  await expect(overview.getByText("54 / 300")).toBeVisible();
  await expect(overview.getByText("Up to date")).toBeVisible();
  await expect(overview.getByRole("status")).toHaveCount(0);

  for (const { path, heading } of sections) {
    await page.goto(`/admin/${path}`);
    await expect(
      page.getByRole("heading", { name: heading, exact: true }),
    ).toBeVisible();
    await expect(tabs.locator("[aria-current='page']")).toHaveAttribute(
      "href",
      `/admin/${path}`,
    );
  }

  // The keyboard reaches each section link.
  await page.goto("/admin/overview");
  await tabs.getByRole("link", { name: "Users" }).focus();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/\/admin\/users$/);
  await expect(
    page.getByRole("switch", { name: "Allow new registrations" }),
  ).toBeVisible();
  const listener = page
    .getByRole("listitem")
    .filter({ hasText: "Second Listener" });
  await expect(listener).toContainText("2 interruptions recorded in total");
  await expect(
    listener.getByRole("img", { name: /Tracking timeline/ }),
  ).toBeVisible();
  await expect(listener).toContainText("No successful tracking check since");
  await expect(listener).toContainText("Interruption details (3)");

  await page.getByRole("button", { name: "Account", exact: true }).click();
  await page.getByRole("menuitem", { name: "Admin" }).click();
  await expect(page).toHaveURL(/\/admin\/overview$/);
  await page.getByRole("link", { name: "Open Features" }).click();
  await expect(page).toHaveURL(/\/admin\/features$/);
});

const newer = {
  enabled: true,
  latestVersion: "99.0.0",
  releaseUrl: "https://github.com/Kirari04/your_spotify/releases/tag/99.0.0",
  checkedAt: "2026-12-09T08:00:00Z",
};

for (const colorScheme of ["light", "dark"] as const) {
  test(`an admin learns about a newer release in ${colorScheme}`, async ({
    page,
  }) => {
    await page.emulateMedia({ colorScheme });
    await fakeInstance(page, true, newer);
    await page.goto("/history");

    const popup = page.getByRole("complementary", { name: "Update available" });
    await expect(popup).toContainText(
      "Version 99.0.0 is out. This instance runs",
    );
    await expect(
      popup.getByRole("link", { name: "How to update" }),
    ).toHaveAttribute(
      "href",
      "https://kirari04.github.io/your_spotify/backup.html#update-with-docker-compose",
    );
    const releaseNotes = popup.getByRole("link", { name: "Release notes" });
    await expect(releaseNotes).toHaveAttribute("href", newer.releaseUrl);
    await expect(releaseNotes).toHaveAttribute("target", "_blank");
    const box = await popup.boundingBox();
    const viewport = page.viewportSize();
    expect(box && viewport).toBeTruthy();
    expect(box!.x + box!.width).toBeGreaterThan(viewport!.width - 40);
    expect(box!.y + box!.height).toBeGreaterThan(viewport!.height - 40);

    // The keyboard dismisses it, and it stays away after a reload.
    await popup.getByRole("button", { name: "Remind me tomorrow" }).focus();
    await page.keyboard.press("Enter");
    await expect(popup).toHaveCount(0);
    await page.reload();
    await expect(page.getByRole("heading", { name: "History" })).toBeVisible();
    await expect(popup).toHaveCount(0);

    const main = page.getByRole("navigation", { name: "Main" });
    const admin = main.getByRole("link", {
      name: "Admin, version 99.0.0 available",
    });
    await expect(admin).toBeVisible();
    await admin.focus();
    await page.keyboard.press("Enter");
    await expect(page).toHaveURL(/\/admin\/overview$/);

    const overview = page.getByRole("main");
    await expect(overview.getByText("99.0.0 available")).toBeVisible();
    await expect(
      overview.getByText("Version 99.0.0 is available."),
    ).toBeVisible();
    const notes = overview.getByRole("link", { name: "See what's new" });
    await expect(notes).toHaveAttribute("href", newer.releaseUrl);
    await expect(notes).toHaveAttribute("target", "_blank");
  });
}

test("the update popup returns for the next release and closes with Escape", async ({
  page,
}) => {
  await fakeInstance(page, true, newer);
  await page.goto("/history");
  const popup = page.getByRole("complementary", { name: "Update available" });
  await popup.getByRole("link", { name: "Release notes" }).focus();
  await page.keyboard.press("Escape");
  await expect(popup).toHaveCount(0);

  await fakeInstance(page, true, { ...newer, latestVersion: "99.1.0" });
  await page.reload();
  await expect(popup).toContainText("Version 99.1.0 is out.");
});

test("the update check states when it is off or failing", async ({ page }) => {
  await fakeInstance(page, true, { enabled: false });
  await page.goto("/admin/overview");
  await expect(page.getByText("Update check off")).toBeVisible();
  await expect(
    page.getByRole("complementary", { name: "Update available" }),
  ).toHaveCount(0);
  await expect(
    page
      .getByRole("navigation", { name: "Main" })
      .getByRole("link", { name: "Admin", exact: true }),
  ).toBeVisible();

  await fakeInstance(page, true, {
    enabled: true,
    failedAt: "2026-12-09T08:00:00Z",
  });
  await page.reload();
  await expect(page.getByText("Could not check for updates")).toBeVisible();
});

test("a member sees no admin navigation and cannot open the panel", async ({
  page,
}) => {
  const { calls } = await fakeInstance(page, false);
  await page.goto("/history");
  await expect(page.getByRole("link", { name: "Admin" })).toHaveCount(0);
  await page.getByRole("button", { name: "Account", exact: true }).click();
  await expect(page.getByRole("menuitem", { name: "Settings" })).toBeVisible();
  await expect(page.getByRole("menuitem", { name: "Admin" })).toHaveCount(0);
  await page.keyboard.press("Escape");

  for (const { path } of sections) {
    await page.goto(`/admin/${path}`);
    await expect(
      page.getByRole("heading", { name: "Admins only" }),
    ).toBeVisible();
    await expect(page.getByRole("navigation", { name: "Admin" })).toHaveCount(
      0,
    );
  }
  await page.goto("/admin");
  await expect(page).toHaveURL(/\/admin\/overview$/);
  await page.getByRole("link", { name: "Open your settings" }).click();
  await expect(page).toHaveURL(/\/settings\/account$/);
  await expect(
    page.getByRole("navigation", { name: "Settings" }).getByRole("link"),
  ).toHaveText(["Account", "Statistics", "Imports"]);
  expect(calls.filter(({ method }) => adminMethods.includes(method))).toEqual(
    [],
  );
});

test("shared statistics and signed-out visitors get no admin access", async ({
  page,
}) => {
  const calls: string[] = [];
  await page.route("**/api/yourspotify.v1.*/**", (route) => {
    const method =
      new URL(route.request().url()).pathname.split("/").at(-1) ?? "";
    calls.push(method);
    if (method === "GetShareInfo")
      return route.fulfill({ json: { timezone: "UTC" } });
    // Nobody is signed in.
    return route.fulfill({ json: {} });
  });
  await page.goto("/share/fixture-share");
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await expect(page.getByRole("link", { name: "Admin" })).toHaveCount(0);
  await page.goto("/admin/users");
  await expect(page).toHaveURL(/\/login$/);
  expect(calls.filter((method) => adminMethods.includes(method))).toEqual([]);
});

test("old Settings links open the new admin sections", async ({ page }) => {
  await fakeInstance(page);
  for (const [from, to] of [
    ["/settings/admin", "/admin/overview"],
    ["/settings/admin#accounts", "/admin/users"],
    ["/settings/admin#allowRegistrations", "/admin/features"],
    ["/settings/admin#merge-duplicates", "/admin/data"],
    ["/settings/spotify-api", "/admin/spotify"],
    ["/settings/spotify-api#request-limits", "/admin/spotify"],
    ["/settings?tab=spotify-api", "/admin/spotify"],
    ["/settings/account#merge-duplicates", "/admin/data"],
    ["/settings", "/settings/account"],
    ["/settings/imports", "/settings/imports"],
  ]) {
    await page.goto(from);
    await expect(page).toHaveURL(new RegExp(`${to.replace("?", "\\?")}$`));
  }
  await page.goto("/settings/spotify-api");
  await expect(
    page.getByRole("heading", { name: "Background request limits" }),
  ).toBeVisible();
});

test("settings keep only the viewer's own sections", async ({ page }) => {
  await fakeInstance(page);
  await page.goto("/settings/account");
  const tabs = page.getByRole("navigation", { name: "Settings" });
  await expect(tabs.getByRole("link")).toHaveText([
    "Account",
    "Statistics",
    "Imports",
  ]);
  for (const name of ["Registrations", "Affinity", "Manage accounts"])
    await expect(page.getByRole("heading", { name })).toHaveCount(0);
  await page.getByRole("main").getByRole("link", { name: "Admin" }).click();
  await expect(page).toHaveURL(/\/admin\/overview$/);
});

test.describe("phone", () => {
  test.use({ hasTouch: true });

  for (const colorScheme of ["light", "dark"] as const) {
    test(`reaches every admin section from the More sheet in ${colorScheme}`, async ({
      page,
    }) => {
      await page.emulateMedia({ colorScheme, reducedMotion: "reduce" });
      await page.setViewportSize({ width: 320, height: 640 });
      await fakeInstance(page, true, newer);
      await page.goto("/history");
      await expect(page.locator("body")).toHaveClass(
        colorScheme === "dark" ? /dark-vars/ : /light-vars/,
      );
      await page.getByRole("button", { name: "More", exact: true }).tap();
      const sheet = page.getByRole("dialog", { name: "More" });
      await sheet
        .getByRole("link", { name: "Admin, version 99.0.0 available" })
        .tap();
      await expect(sheet).toHaveCount(0);
      await expect(page).toHaveURL(/\/admin\/overview$/);
      await expect(
        page.getByRole("button", { name: "More", exact: true }),
      ).toHaveClass(/active/);
      await expect(
        page.getByText("Version 99.0.0 is available."),
      ).toBeVisible();
      const popup = page.getByRole("complementary", {
        name: "Update available",
      });
      await expect(popup).toBeVisible();
      expect(
        await page.evaluate(() => document.documentElement.scrollWidth),
      ).toBe(320);
      await popup.getByRole("button", { name: "Remind me tomorrow" }).tap();
      await expect(popup).toHaveCount(0);

      const tabs = page.getByRole("navigation", { name: "Admin" });
      for (const { path, heading } of sections.slice(1)) {
        const link = tabs.locator(`a[href="/admin/${path}"]`);
        await link.tap();
        await expect(page).toHaveURL(new RegExp(`/admin/${path}$`));
        await expect(
          page.getByRole("heading", { name: heading, exact: true }),
        ).toBeVisible();
        // The current section scrolls into view in the sideways strip.
        await expect(link).toBeInViewport();
        expect(
          await page.evaluate(() => document.documentElement.scrollWidth),
        ).toBe(320);
      }
    });
  }
});
