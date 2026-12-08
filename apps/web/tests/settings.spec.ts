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
  };
  const settings = {
    allowRegistrations: true,
    allowAffinity: true,
    spotifyDailyBudget: 4500,
  };
  const calls: { method: string; input: Record<string, unknown> }[] = [];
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
  };
}

test("saves appearance, name and date preferences, and handles a rejected change", async ({
  page,
}) => {
  const { calls, rejectNextPreference } = await fakeAccount(page);
  await page.goto("/settings");
  await expect(page).toHaveURL(/\/settings\/account$/);
  await page.getByLabel("Display name").fill("Updated Listener");
  await page.getByRole("button", { name: "Save name" }).click();
  await expect(page.getByRole("status")).toHaveText("Display name saved.");
  await expect(
    page.getByRole("main").getByText("Updated Listener"),
  ).toBeVisible();

  await page.getByRole("button", { name: "Dark", exact: true }).click();
  await expect(page.locator("body")).toHaveClass(/dark-vars/);
  await expect(
    page.getByRole("button", { name: "Dark", exact: true }),
  ).toHaveAttribute("aria-pressed", "true");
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
  await date.selectOption("fi");
  await expect(page.getByRole("alert")).toHaveText(
    "Invalid fixture preference",
  );
  await expect(date).toHaveValue("default");
  await date.selectOption("fi");
  await expect(date).toHaveValue("fi");
  await page.getByRole("button", { name: "Duration" }).click();
  await expect(page.getByRole("button", { name: "Duration" })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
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
  for (const section of ["admin", "spotify-api"]) {
    await page.goto(`/settings/${section}`);
    await expect(page).toHaveURL(/\/settings\/account$/);
    await expect(page.getByRole("link", { name: "Admin" })).toHaveCount(0);
    await expect(page.getByRole("link", { name: "Spotify API" })).toHaveCount(
      0,
    );
  }
  expect(
    calls.filter(({ method }) =>
      ["GetAdminSettings", "ListUsers"].includes(method),
    ),
  ).toStrictEqual([]);
});

test("updates instance settings and confirms account actions on a phone", async ({
  page,
}) => {
  const { calls } = await fakeAccount(page, true);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/settings/admin");
  const registrations = page.getByRole("switch", {
    name: "Allow new registrations",
  });
  await expect(registrations).toBeChecked();
  await registrations.click();
  await expect(registrations).not.toBeChecked();
  const affinity = page.getByRole("switch", {
    name: "Allow account comparisons",
  });
  await affinity.click();
  await expect(affinity).not.toBeChecked();

  const row = page.getByRole("listitem").filter({ hasText: "Second Listener" });
  await row.getByRole("button", { name: "Make admin" }).click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Make admin" })
    .click();
  await expect(row.getByRole("button", { name: "Remove admin" })).toBeVisible();
  await row.getByRole("button", { name: "Delete account" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("button", { name: "Cancel" }).click();
  expect(calls.filter(({ method }) => method === "DeleteUser")).toHaveLength(0);
  await row.getByRole("button", { name: "Delete account" }).click();
  await dialog.getByRole("button", { name: "Delete permanently" }).click();
  await expect(dialog.getByRole("alert")).toHaveText(
    "Fixture deletion blocked",
  );
  await dialog.getByRole("button", { name: "Delete permanently" }).click();
  await expect(row).toHaveCount(0);

  await page.getByRole("link", { name: "Spotify API" }).click();
  const budget = page.getByRole("spinbutton", { name: "Requests per day" });
  await budget.fill("499");
  await expect(
    page.getByRole("button", { name: "Save budget" }),
  ).toBeDisabled();
  await budget.fill("6000");
  await page.getByRole("button", { name: "Save budget" }).click();
  await expect(page.getByText("Daily request budget saved.")).toBeVisible();
  expect(
    calls
      .filter(({ method }) => method === "UpdateAdminSettings")
      .map(({ input }) => input),
  ).toStrictEqual([
    { allowRegistrations: false },
    { allowAffinity: false },
    { spotifyDailyBudget: 6000 },
  ]);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    390,
  );
});

test("self-demotion removes admin navigation and cached admin access", async ({
  page,
}) => {
  const { calls } = await fakeAccount(page, true);
  await page.goto("/settings/admin");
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
  await expect(page).toHaveURL(/\/settings\/account$/);
  await expect(page.getByRole("link", { name: "Admin" })).toHaveCount(0);
  await page.goBack();
  await expect(
    page.getByRole("heading", { name: "Manage accounts" }),
  ).toHaveCount(0);
  expect(calls.filter(({ method }) => method === "ListUsers")).toHaveLength(1);
});
