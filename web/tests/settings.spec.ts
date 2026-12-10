import { expect, test, type Page } from "@playwright/test";

async function fakeAccount(
  page: Page,
  admin = false,
  tracking?: object,
  spotifyReauthRequired = false,
) {
  const account = {
    id: "1",
    displayName: "Fixture Listener",
    admin,
    spotifyReauthRequired,
  };
  const users = [
    account,
    { id: "2", displayName: "Second Listener", admin: false },
  ];
  const preferences = {
    theme: "follow",
    timezone: "",
    dateFormat: "default",
    weekStartsOn: 1,
    metric: "number",
    groupHistory: false,
  };
  const settings = {
    allowRegistrations: true,
    allowAffinity: true,
    spotifyDailyBudget: 4500,
    spotifyHourlyBudget: 300,
  };
  const calls: { method: string; input: Record<string, unknown> }[] = [];
  let held:
    | { method: string; started: () => void; wait: Promise<void> }
    | undefined;
  let authenticated = true;
  let shareToken = "";
  let rotations = 0;
  let rejectDelete = true;
  let rejectPreference = false;
  await page.route("**/api/yourspotify.v1.*/**", async (route) => {
    const method =
      new URL(route.request().url()).pathname.split("/").at(-1) ?? "";
    const input = route.request().postDataJSON();
    calls.push({ method, input });
    if (held?.method === method) {
      const { started, wait } = held;
      held = undefined;
      started();
      await wait;
    }
    switch (method) {
      case "GetSession":
        return route.fulfill({
          json: authenticated
            ? {
                user: {
                  ...account,
                  timezone: preferences.timezone || "UTC",
                  dateFormat: preferences.dateFormat,
                  weekStartsOn: preferences.weekStartsOn,
                },
              }
            : {},
        });
      case "Logout":
        authenticated = false;
        return route.fulfill({ json: {} });
      case "GetPreferences":
        return route.fulfill({
          json: {
            preferences,
            displayName: account.displayName,
            shareToken,
            tracking,
          },
        });
      case "UpdatePreferences":
        if (rejectPreference) {
          rejectPreference = false;
          return route.fulfill({
            status: 400,
            json: {
              code: "invalid_argument",
              message: "Invalid fixture preference",
            },
          });
        }
        Object.assign(preferences, input);
        return route.fulfill({ json: { preferences } });
      case "ChangeDisplayName":
        account.displayName = input.displayName;
        return route.fulfill({ json: { displayName: account.displayName } });
      case "ManageShareLink":
        shareToken =
          input.action === "ACTION_ROTATE" ? `fixture-${++rotations}` : "";
        return route.fulfill({ json: { shareToken } });
      case "GetAdminSettings":
        return route.fulfill({ json: { settings } });
      case "UpdateAdminSettings":
        Object.assign(settings, input);
        return route.fulfill({ json: { settings } });
      case "ListUsers":
        return route.fulfill({ json: { users } });
      case "SetUserAdmin": {
        const target = users.find(({ id }) => id === input.id);
        if (target) target.admin = input.admin;
        return route.fulfill({ json: {} });
      }
      case "DeleteUser": {
        if (rejectDelete) {
          rejectDelete = false;
          return route.fulfill({
            status: 412,
            json: {
              code: "failed_precondition",
              message: "Fixture deletion blocked",
            },
          });
        }
        const index = users.findIndex(({ id }) => id === input.id);
        if (index >= 0) users.splice(index, 1);
        return route.fulfill({ json: {} });
      }
      case "ListHistory":
        return route.fulfill({ json: { listens: [] } });
      case "ListBlacklistedArtists":
        return route.fulfill({ json: { artists: [] } });
      default:
        return route.fulfill({ status: 404 });
    }
  });
  return {
    calls,
    rejectNextPreference: () => {
      rejectPreference = true;
    },
    holdNext: (method: string) => {
      let markStarted!: () => void;
      let release!: () => void;
      const started = new Promise<void>((resolve) => (markStarted = resolve));
      const wait = new Promise<void>((resolve) => (release = resolve));
      held = { method, started: markStarted, wait };
      return { started, release };
    },
  };
}

for (const colorScheme of ["light", "dark"] as const) {
  test(`account settings chart tracking interruptions after Spotify sign-in in ${colorScheme} mode`, async ({
    page,
  }) => {
    await page.clock.setFixedTime(new Date("2026-12-10T12:00:00Z"));
    await page.emulateMedia({ colorScheme });
    await fakeAccount(page, false, {
      lastCheckedAt: "2026-12-10T11:55:00Z",
      interruptionCount: "3",
      recordedSince: "2026-11-25T09:00:00Z",
      importRanges: [
        {
          firstPlayAt: "2026-12-01T04:00:00Z",
          lastPlayAt: "2026-12-01T06:00:00Z",
        },
        {
          firstPlayAt: "2026-12-08T15:00:00Z",
          lastPlayAt: "2026-12-09T12:00:00Z",
        },
      ],
      interruptions: [
        {
          startedAt: "2026-12-08T17:10:00Z",
          endedAt: "2026-12-09T08:30:00Z",
          cause: "CAUSE_AUTHORIZATION",
        },
        {
          startedAt: "2026-12-01T02:00:00Z",
          endedAt: "2026-12-01T04:30:00Z",
          cause: "CAUSE_COLLECTION",
        },
      ],
    });
    await page.goto("/settings/account");
    const connection = page.getByRole("region", { name: "Spotify connection" });
    await expect(connection).toContainText(
      "2 tracking interruptions in the last 30 days.",
    );
    await expect(connection).toContainText("3 interruptions recorded in total");
    await expect(connection).toContainText("Last successful check");
    const chart = connection.getByRole("img", { name: /Tracking timeline/ });
    await expect(chart).toHaveAccessibleName(/not recorded before/);
    await expect(chart.locator(".tracking-gap")).toHaveCount(2);
    await expect(chart.locator(".tracking-import")).toHaveCount(2);
    await expect(chart.locator(".tracking-gap-ongoing")).toHaveCount(0);
    await expect(chart.locator(".tracking-unrecorded")).toHaveCount(1);
    await expect(connection.locator("figcaption")).toContainText(
      "Not recorded",
    );
    await expect(connection.locator("figcaption")).not.toContainText("ongoing");
    await expect(connection.locator("figcaption")).toContainText(
      "Import range overlap",
    );
    const gap = chart.locator(".tracking-gap").last();
    expect(
      await gap.evaluate((node) => getComputedStyle(node).backgroundColor),
    ).not.toBe(
      await chart.evaluate((node) => getComputedStyle(node).backgroundColor),
    );

    const details = connection.getByText("Interruption details (2)");
    const list = connection.getByRole("listitem");
    await expect(list.first()).toBeHidden();
    await details.focus();
    await page.keyboard.press("Enter");
    await expect(list).toHaveCount(2);
    await expect(list.first()).toContainText(
      "Spotify authorization was rejected",
    );
    await expect(list.first()).toContainText("15 h 20 min");
    await expect(list.first()).toContainText(
      "Import file dates span this entire interruption.",
    );
    await expect(list.first().locator("time")).toHaveAttribute(
      "datetime",
      "2026-12-08T17:10:00.000Z",
    );
    await expect(list.last()).toContainText(
      "No completed check for an hour or more",
    );
    await expect(list.last()).toContainText(
      "Import file dates overlap part of this interruption.",
    );
    await expect(
      page.getByRole("dialog", { name: "Refresh your Spotify authorization" }),
    ).toHaveCount(0);
  });
}

test.describe("narrow touch layout", () => {
  test.use({ viewport: { width: 320, height: 640 }, hasTouch: true });

  test("an ongoing interruption runs to now and its details open with a tap", async ({
    page,
  }) => {
    await page.clock.setFixedTime(new Date("2026-12-10T12:00:00Z"));
    await fakeAccount(page, false, {
      lastCheckedAt: "2026-12-09T20:00:00Z",
      interruptionCount: "1",
      recordedSince: "2026-10-01T00:00:00Z",
      interruptions: [
        { startedAt: "2026-12-09T20:00:00Z", cause: "CAUSE_AUTHORIZATION" },
      ],
    });
    await page.goto("/settings/account");
    const connection = page.getByRole("region", { name: "Spotify connection" });
    await expect(connection).toContainText("Tracking interrupted since");
    await expect(connection).toContainText(
      "Waiting for the first successful check after Spotify sign-in.",
    );
    const chart = connection.getByRole("img", { name: /Tracking timeline/ });
    await expect(chart).not.toHaveAccessibleName(/not recorded/);
    const ongoing = chart.locator(".tracking-gap-ongoing");
    await expect(ongoing).toHaveCount(1);
    const [track, bar] = await Promise.all([
      chart.boundingBox(),
      ongoing.boundingBox(),
    ]);
    expect(
      Math.abs(bar!.x + bar!.width - (track!.x + track!.width)),
    ).toBeLessThan(1);
    expect(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= window.innerWidth,
      ),
    ).toBe(true);
    await connection.getByText("Interruption details (1)").tap();
    await expect(connection.getByRole("listitem")).toContainText("Ongoing");
    await expect(connection.getByRole("listitem")).toContainText(
      "Waiting for a check after sign-in",
    );
    await expect(connection.getByRole("listitem")).toContainText("16 h");
  });
});

test("account settings explain an account without a recorded check", async ({
  page,
}) => {
  await fakeAccount(page);
  await page.goto("/settings/account");
  const connection = page.getByRole("region", { name: "Spotify connection" });
  await expect(connection).toContainText(
    "No successful tracking check recorded yet.",
  );
  await expect(connection.getByRole("img")).toHaveCount(0);
});

test("settings show an overdue check and refresh the chart when collection recovers", async ({
  page,
}) => {
  await page.clock.install({ time: new Date("2026-12-10T12:00:00Z") });
  const tracking = {
    lastCheckedAt: "2026-12-10T10:00:00Z",
    recordedSince: "2026-11-25T09:00:00Z",
  };
  await fakeAccount(page, false, tracking);
  await page.goto("/settings/account");
  const connection = page.getByRole("region", { name: "Spotify connection" });
  const chart = connection.getByRole("img", { name: /Tracking timeline/ });
  await expect(chart).toHaveAccessibleName(
    /No successful tracking check since/,
  );
  await expect(chart.locator(".tracking-gap-ongoing")).toHaveCount(1);
  await expect(connection).toContainText("0 interruptions recorded in total");

  tracking.lastCheckedAt = "2026-12-10T12:00:30Z";
  await page.clock.fastForward(61_000);
  await expect(chart.locator(".tracking-gap-ongoing")).toHaveCount(0);
});

test("settings show a reconnect requirement without inventing a tracking start", async ({
  page,
}) => {
  await fakeAccount(page, false, undefined, true);
  await page.goto("/settings/account");
  const connection = page.getByRole("region", { name: "Spotify connection" });
  await expect(connection).toContainText("The interruption start is unknown.");
  await expect(
    connection.getByRole("img", { name: /Tracking timeline/ }),
  ).toHaveCount(0);
});

test("saves appearance, name and date preferences, and handles a rejected change", async ({
  page,
}) => {
  const { calls, holdNext, rejectNextPreference } = await fakeAccount(page);
  await page.goto("/settings");
  await expect(page).toHaveURL(/\/settings\/account$/);
  const name = page.getByRole("textbox", { name: "Display name" });
  await name.fill("A");
  await expect(name).toHaveAttribute("aria-invalid", "true");
  await expect(name).toHaveAccessibleDescription("Use 2 to 64 characters.");
  await name.fill("Updated Listener");
  await expect(name).not.toHaveAttribute("aria-invalid", "true");
  const rename = holdNext("ChangeDisplayName");
  await name.press("Enter");
  await rename.started;
  await expect(name).toBeFocused();
  await expect(name).toHaveAttribute("readonly", "");
  rename.release();
  await expect(page.getByRole("status")).toHaveText("Display name saved.");
  await expect(name).toBeFocused();
  await expect(
    page.getByRole("main").getByText("Updated Listener"),
  ).toBeVisible();

  const dark = page.getByRole("button", { name: "Dark", exact: true });
  const theme = holdNext("UpdatePreferences");
  await dark.press("Space");
  await theme.started;
  await expect(dark).toBeFocused();
  await expect(dark).toBeDisabled();
  await dark.press("Space");
  theme.release();
  await expect(page.locator("body")).toHaveClass(/dark-vars/);
  await expect(dark).toHaveAttribute("aria-pressed", "true");
  await expect(dark).toBeFocused();
  await page.reload();
  await expect(
    page.getByRole("button", { name: "Dark", exact: true }),
  ).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByLabel("Display name")).toHaveValue("Updated Listener");

  await page.getByRole("link", { name: "Statistics", exact: true }).click();
  const zone = page.getByRole("combobox", { name: "Time zone", exact: true });
  await zone.selectOption("Europe/Helsinki");
  await expect(zone).toHaveValue("Europe/Helsinki");
  const week = page.getByRole("combobox", { name: "First day of the week" });
  await week.selectOption("0");
  await expect(week).toHaveValue("0");
  const date = page.getByRole("combobox", { name: "Date format" });
  rejectNextPreference();
  const dateSave = holdNext("UpdatePreferences");
  await date.focus();
  await date.selectOption("fi");
  await dateSave.started;
  await expect(date).toBeFocused();
  await expect(date).toBeDisabled();
  await date.press("ArrowDown");
  await expect(date).toHaveValue("default");
  dateSave.release();
  await expect(page.getByRole("alert")).toHaveText(
    "Invalid fixture preference",
  );
  await expect(date).toHaveValue("default");
  await expect(date).toBeFocused();
  await expect(date).toHaveAttribute("aria-invalid", "true");
  await expect(date).toHaveAccessibleDescription("Invalid fixture preference");
  await expect(week).toHaveAccessibleDescription("");
  await date.selectOption("fi");
  await expect(date).toHaveValue("fi");
  await expect(date).toBeFocused();
  await expect(date).not.toHaveAttribute("aria-invalid", "true");
  const duration = page.getByRole("button", { name: "Duration" });
  const metric = holdNext("UpdatePreferences");
  await duration.press("Space");
  await metric.started;
  await expect(duration).toBeFocused();
  await expect(duration).toBeDisabled();
  metric.release();
  await expect(duration).toHaveAttribute("aria-pressed", "true");
  await expect(duration).toBeFocused();
  expect(
    calls
      .filter(({ method }) => method === "UpdatePreferences")
      .map(({ input }) => input),
  ).toStrictEqual([
    { theme: "dark" },
    { timezone: "Europe/Helsinki" },
    { weekStartsOn: 0 },
    { dateFormat: "fi" },
    { dateFormat: "fi" },
    { metric: "duration" },
  ]);
  expect(
    calls.filter(({ method }) => method === "GetSession").length,
  ).toBeGreaterThan(2);
});

test("creates, replaces and revokes a share link with confirmation", async ({
  page,
}) => {
  await fakeAccount(page);
  await page.goto("/settings/account");
  await page.getByRole("button", { name: "Create share link" }).click();
  await expect(page.getByLabel("Public URL")).toHaveValue(
    /\/share\/fixture-1$/,
  );
  await page.context().grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.getByRole("button", { name: "Copy link" }).click();
  await expect(page.getByRole("status")).toHaveText("Link copied.");
  expect(await page.evaluate(() => navigator.clipboard.readText())).toMatch(
    /\/share\/fixture-1$/,
  );
  await page.getByRole("button", { name: "Replace link" }).click();
  let dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("button", { name: "Cancel" })).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(dialog).toHaveCount(0);
  await expect(
    page.getByRole("button", { name: "Replace link" }),
  ).toBeFocused();
  await expect(page.getByLabel("Public URL")).toHaveValue(
    /\/share\/fixture-1$/,
  );

  await page.getByRole("button", { name: "Replace link" }).click();
  dialog = page.getByRole("dialog");
  await dialog.getByRole("button", { name: "Replace link" }).click();
  await expect(page.getByLabel("Public URL")).toHaveValue(
    /\/share\/fixture-2$/,
  );
  await page.getByRole("button", { name: "Revoke link" }).click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Revoke link" })
    .click();
  await expect(page.getByLabel("Public URL")).toHaveCount(0);
  await expect(page.getByText("Share link revoked.")).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Create share link" }),
  ).toBeFocused();
});

test("refreshes cached history after a date preference changes", async ({
  page,
}) => {
  const { calls } = await fakeAccount(page);
  const removed = page.getByRole("link", { name: "View removed listens" });
  const historyRequests = () =>
    calls.filter(
      ({ method, input }) => method === "ListHistory" && input.removedOnly,
    );

  await page.goto("/settings/statistics");
  await removed.click();
  await expect.poll(() => historyRequests().length).toBe(1);

  await page.goBack();
  const date = page.getByRole("combobox", { name: "Date format" });
  await date.selectOption("fi");
  await expect(date).toHaveValue("fi");
  await removed.click();
  await expect.poll(() => historyRequests().length).toBe(2);
});

test("guards the admin routes before making an admin request", async ({
  page,
}) => {
  const { calls } = await fakeAccount(page);
  await page.goto("/settings/account");
  await expect(page.getByRole("link", { name: "Admin" })).toHaveCount(0);
  for (const path of ["/settings/admin", "/settings/spotify-api", "/admin"]) {
    await page.goto(path);
    await expect(page).toHaveURL(/\/admin\/(overview|spotify)$/);
    await expect(
      page.getByRole("heading", { name: "Admins only" }),
    ).toBeVisible();
    await expect(page.getByRole("link", { name: "Admin" })).toHaveCount(0);
  }
  expect(
    calls.filter(({ method }) =>
      [
        "GetAdminSettings",
        "ListUsers",
        "GetInstanceStatus",
        "GetSpotifyUsage",
      ].includes(method),
    ),
  ).toStrictEqual([]);
});

test("updates instance settings and confirms account actions on a phone", async ({
  page,
}) => {
  const { calls, holdNext } = await fakeAccount(page, true);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/admin/users");
  const registrations = page.getByRole("switch", {
    name: "Allow new registrations",
  });
  await expect(registrations).toBeChecked();
  const flag = holdNext("UpdateAdminSettings");
  await registrations.press("Space");
  await flag.started;
  await expect(registrations).toBeFocused();
  await expect(registrations).toBeDisabled();
  await registrations.press("Space");
  flag.release();
  await expect(registrations).not.toBeChecked();
  await expect(registrations).toBeFocused();

  const row = page.getByRole("listitem").filter({ hasText: "Second Listener" });
  await row
    .getByRole("button", {
      name: "Make admin for Second Listener (ID 2)",
      exact: true,
    })
    .click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Make admin" })
    .click();
  await expect(row.getByRole("button", { name: "Remove admin" })).toBeVisible();
  const deleteAccount = row.getByRole("button", {
    name: "Delete account for Second Listener (ID 2)",
    exact: true,
  });
  await expect(
    page.getByRole("button", {
      name: "Delete account for Fixture Listener (ID 1)",
      exact: true,
    }),
  ).toBeVisible();
  await deleteAccount.click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("button", { name: "Cancel" }).click();
  expect(calls.filter(({ method }) => method === "DeleteUser")).toHaveLength(0);
  await expect(deleteAccount).toBeFocused();
  await deleteAccount.click();
  const deletion = holdNext("DeleteUser");
  await dialog.getByRole("button", { name: "Delete permanently" }).click();
  await deletion.started;
  await expect(dialog.getByRole("button", { name: "Saving…" })).toBeFocused();
  deletion.release();
  await expect(dialog.getByRole("alert")).toHaveText(
    "Fixture deletion blocked",
  );
  await expect(
    dialog.getByRole("button", { name: "Delete permanently" }),
  ).toBeFocused();
  await dialog.getByRole("button", { name: "Delete permanently" }).click();
  await expect(row).toHaveCount(0);
  await expect(
    page.getByRole("heading", { name: "Manage accounts" }),
  ).toBeFocused();

  await page.getByRole("link", { name: "Features", exact: true }).click();
  await expect(page).toHaveURL(/\/admin\/features$/);
  await expect(
    page.getByRole("switch", { name: "Allow new registrations" }),
  ).not.toBeChecked();
  const affinity = page.getByRole("switch", {
    name: "Allow account comparisons",
  });
  await affinity.click();
  await expect(affinity).not.toBeChecked();

  await page.getByRole("link", { name: "Spotify & limits" }).click();
  const budget = page.getByRole("spinbutton", { name: "Requests per day" });
  const hourly = page.getByRole("spinbutton", {
    name: "Requests per rolling hour",
  });
  const saveLimits = page.getByRole("button", { name: "Save limits" });
  await expect(hourly).toHaveValue("300");
  await budget.fill("499");
  await expect(budget).toHaveAttribute("aria-invalid", "true");
  await expect(budget).toHaveAccessibleDescription(
    /Default 4,500\. Enter a whole number between 500 and 4,294,967,295\.$/,
  );
  await expect(saveLimits).toBeDisabled();
  await budget.fill("6000");
  await hourly.fill("49");
  await expect(hourly).toHaveAccessibleDescription(
    /Enter a whole number between 50 and 4,294,967,295\.$/,
  );
  await expect(saveLimits).toBeDisabled();
  await hourly.fill("600");
  await saveLimits.click();
  await expect(page.getByText("Request limits saved.")).toBeVisible();
  await expect(saveLimits).toBeFocused();
  expect(
    calls
      .filter(({ method }) => method === "UpdateAdminSettings")
      .map(({ input }) => input),
  ).toStrictEqual([
    { allowRegistrations: false },
    { allowAffinity: false },
    { spotifyHourlyBudget: 600, spotifyDailyBudget: 6000 },
  ]);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    390,
  );
});

test("self-demotion removes admin navigation and cached admin access", async ({
  page,
}) => {
  const { calls } = await fakeAccount(page, true);
  await page.goto("/admin/users");
  await expect(
    page
      .getByRole("navigation", { name: "Main" })
      .getByRole("link", { name: "Admin" }),
  ).toBeVisible();
  const other = page
    .getByRole("listitem")
    .filter({ hasText: "Second Listener" });
  await other.getByRole("button", { name: "Make admin" }).click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Make admin" })
    .click();
  await expect(
    other.getByRole("button", { name: "Remove admin" }),
  ).toBeVisible();

  const own = page
    .getByRole("listitem")
    .filter({ hasText: "Fixture Listener" });
  await own.getByRole("button", { name: "Remove admin" }).click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Remove admin" })
    .click();
  await expect(
    page.getByRole("heading", { name: "Admins only" }),
  ).toBeVisible();
  await expect(page.getByRole("link", { name: "Admin" })).toHaveCount(0);
  await expect(
    page.getByRole("heading", { name: "Manage accounts" }),
  ).toHaveCount(0);
  await page.getByRole("link", { name: "Open your settings" }).click();
  await expect(page).toHaveURL(/\/settings\/account$/);
  expect(calls.filter(({ method }) => method === "ListUsers")).toHaveLength(1);
});

test("statistics display preferences can be changed and survive reload", async ({
  page,
}) => {
  const { calls } = await fakeAccount(page);
  await page.goto("/settings/statistics");
  await page.getByLabel("Default statistics period").selectOption("7d");
  await expect(page.getByLabel("Default statistics period")).toHaveValue("7d");
  await page.getByLabel("Items in summary rankings").selectOption("12");
  await expect(page.getByLabel("Items in summary rankings")).toHaveValue("12");
  const grouped = page.getByRole("switch", { name: "Group history by day" });
  await grouped.click();
  await expect(grouped).toHaveAttribute("aria-checked", "true");
  await page.reload();
  await expect(page.getByLabel("Default statistics period")).toHaveValue("7d");
  await expect(page.getByLabel("Items in summary rankings")).toHaveValue("12");
  await expect(grouped).toHaveAttribute("aria-checked", "true");
  expect(
    calls
      .filter(({ method }) => method === "UpdatePreferences")
      .map(({ input }) => input),
  ).toEqual([{ statsPeriod: "7d" }, { topItems: 12 }, { groupHistory: true }]);
});
