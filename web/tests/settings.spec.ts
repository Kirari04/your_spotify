import { expect, test, type Page } from "@playwright/test";

async function fakeAccount(page: Page, admin = false) {
  const account = { id: "1", displayName: "Fixture Listener", admin };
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
          json: { preferences, displayName: account.displayName, shareToken },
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
