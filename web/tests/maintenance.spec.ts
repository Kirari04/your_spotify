import { expect, test, type Page } from "@playwright/test";

async function mockMaintenance(page: Page, admin = true) {
  const calls: { method: string; input: Record<string, unknown> }[] = [];
  let lookupState = "not-started";
  let applying = false;
  let finished = false;
  const settings = { spotifyDailyBudget: 4500, spotifyHourlyBudget: 300 };
  let block = true;
  await page.route("**/api/yourspotify.v1.*/**", (route) => {
    const method =
      new URL(route.request().url()).pathname.split("/").at(-1) ?? "";
    const input = route.request().postDataJSON();
    calls.push({ method, input });
    const reply = (json: object) => route.fulfill({ json });
    switch (method) {
      case "GetSession":
        return reply({
          user: {
            id: "1",
            displayName: "Fixture Admin",
            admin,
            timezone: "UTC",
          },
        });
      case "GetPreferences":
        return reply({ preferences: { theme: "follow" } });
      case "GetAdminSettings":
        return reply({ settings });
      case "UpdateAdminSettings":
        Object.assign(settings, input);
        return reply({ settings });
      case "ListUsers":
        return reply({ users: [] });
      case "GetISRCStatus":
        return reply({
          lookupAvailable: true,
          lookupState,
          checked: "8",
          found: "6",
          missing: "2",
          remaining: "3",
          applying,
          tracksMerged: finished ? "1" : "0",
          listensRepointed: finished ? "1" : "0",
          ...(finished ? { applyCompletedAt: "2026-12-08T02:25:00Z" } : {}),
        });
      case "StartISRCLookup":
        lookupState = "running";
        return reply({});
      case "PauseISRCLookup":
        lookupState = "paused";
        return reply({});
      case "PreviewISRCMerge":
        if (finished) return reply({});
        if (input.afterIsrc) return reply({ isrcsToStore: "1" });
        return reply({
          nextIsrc: "USFIX1234567",
          tracksToMerge: "1",
          listensToRepoint: "1",
          groups: [
            {
              isrc: "USFIX1234567",
              secondaryCount: "1",
              listensToRepoint: "1",
              primary: {
                id: "first",
                name: "Fixture Song",
                artist: "Fixture Artist",
                album: "First Release",
                plays: "34",
              },
              secondaries: [
                {
                  id: "later",
                  name: "Fixture Song (Single Version)",
                  artist: "Fixture Artist",
                  album: "Fixture Compilation",
                  plays: "1",
                },
              ],
            },
          ],
        });
      case "ApplyISRCMerge":
        applying = true;
        return reply({});
      case "GetSpotifyUsage":
        return reply({
          hourly: [
            { start: "2026-12-08T01:00:00Z", requests: "21", rateLimited: "2" },
          ],
          daily: [
            { start: "2026-12-08T00:00:00Z", requests: "32", rateLimited: "2" },
          ],
          weekly: [
            { start: "2026-12-07T00:00:00Z", requests: "52", rateLimited: "2" },
          ],
          lastFullHour: { requests: "21" },
          lastDay: { requests: "32", rateLimited: "2" },
          lastWeek: { requests: "52", rateLimited: "2" },
          sources: [
            { source: "polling", requests: "48" },
            { source: "import", requests: "4" },
          ],
          ...(block
            ? { block: { kind: "ban", until: "2026-12-08T03:00:00Z" } }
            : {}),
          budget: {
            dailyLimit: String(settings.spotifyDailyBudget),
            used: "32",
            background: "4",
            hourlyLimit: String(settings.spotifyHourlyBudget),
            ...(settings.spotifyHourlyBudget <= 50
              ? {
                  hourlyUsed: "51",
                  pausedBy: "hourly",
                  resumesAt: "2026-12-08T02:40:00Z",
                }
              : { hourlyUsed: "21" }),
          },
          limits: [
            {
              id: "1",
              startedAt: "2026-12-08T01:05:00Z",
              kind: "retried",
              source: "polling",
              endpoint: "/v1/me/player/recently-played",
              count: "2",
              retryAfter: "30",
            },
          ],
        });
      default:
        return reply({});
    }
  });
  return {
    calls,
    clearBlock: () => {
      block = false;
    },
    finish: () => {
      applying = false;
      finished = true;
    },
  };
}

test("previews and confirms a merge, then reloads its persisted result", async ({
  page,
}) => {
  const { calls, finish } = await mockMaintenance(page);
  await page.goto("/admin/data");
  const panel = page.getByRole("region", { name: "Merge duplicate songs" });
  await panel.getByRole("button", { name: "Start", exact: true }).click();
  await panel.getByRole("button", { name: "Pause", exact: true }).click();
  await expect(panel.getByRole("button", { name: "Resume" })).toBeVisible();
  const group = panel.locator("details");
  const summary = group.locator("summary");
  await expect(
    summary.getByText("Fixture Song", { exact: true }),
  ).toBeVisible();
  await summary.press("Enter");
  await expect(group.getByText("1 listen to move")).toBeVisible();
  await expect(group.getByText("ISRC USFIX1234567")).toBeVisible();
  const kept = group.getByRole("listitem").filter({ hasText: "Keep version" });
  await expect(kept.getByText("Fixture Song", { exact: true })).toBeVisible();
  await expect(
    kept.getByText("Fixture Artist · Album: First Release"),
  ).toBeVisible();
  const merged = group
    .getByRole("listitem")
    .filter({ hasText: "Merge version" });
  await expect(merged.getByText("Fixture Song (Single Version)")).toBeVisible();
  await expect(
    merged.getByText("Fixture Artist · Album: Fixture Compilation"),
  ).toBeVisible();
  await expect(merged.getByText("1 listen", { exact: true })).toBeVisible();
  await panel.getByRole("button", { name: "Next page" }).click();
  await expect(panel.getByText("Fixture Song")).toHaveCount(0);
  await panel.getByRole("button", { name: "Previous page" }).click();
  await expect(
    summary.getByText("Fixture Song", { exact: true }),
  ).toBeVisible();

  const merge = panel.getByRole("button", { name: "Merge", exact: true });
  await merge.click();
  const dialog = page.getByRole("dialog", { name: "Merge duplicate songs?" });
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(merge).toBeFocused();
  expect(
    calls.filter(({ method }) => method === "ApplyISRCMerge"),
  ).toHaveLength(0);

  await merge.click();
  await dialog.getByRole("button", { name: "Merge songs" }).click();
  await expect(panel.getByText(/Merging in the background/)).toBeVisible();
  expect(
    calls.find(({ method }) => method === "ApplyISRCMerge")?.input,
  ).toStrictEqual({ confirmed: true });
  finish();
  await page.reload();
  await expect(
    panel.getByText(/Last merge.*1 version merged, 1 listen moved/),
  ).toBeVisible();
  await expect(panel.getByText(/No duplicate versions/)).toBeVisible();
});

test("shows request periods, sources, budget and persisted rate-limit details", async ({
  page,
}) => {
  await mockMaintenance(page);
  await page.setViewportSize({ width: 390, height: 840 });
  await page.goto("/admin/spotify");
  await expect(
    page.getByRole("heading", { name: "Blocked by Spotify" }),
  ).toBeVisible();
  await expect(
    page.getByText("History imports", { exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "13 weeks" }).click();
  await page.getByText("Show request counts").click();
  await expect(
    page.getByRole("table").getByRole("cell", { name: "52" }),
  ).toBeVisible();
  await page.getByText("Short rate limit", { exact: true }).click();
  await expect(page.getByText("Retry-After", { exact: true })).toBeVisible();
  await expect(page.getByText(/21 \/ 300/)).toBeVisible();
  await page.getByLabel("Requests per day").fill("5000");
  await page.getByRole("button", { name: "Save limits" }).click();
  await expect(page.getByText(/32 \/ 5,000/)).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    390,
  );
});

test("tells a local pause apart from a Spotify block", async ({ page }) => {
  const { clearBlock } = await mockMaintenance(page);
  clearBlock();
  await page.goto("/admin/spotify");
  // The fixture has recent short rate limits but no block.
  await expect(page.getByRole("heading", { name: "Watch" })).toBeVisible();
  await page.getByLabel("Requests per rolling hour").fill("50");
  await page.getByRole("button", { name: "Save limits" }).click();
  await expect(
    page.getByRole("heading", { name: "Background work paused" }),
  ).toBeVisible();
  await expect(
    page.getByText(
      /Spotify is not blocking requests, and polling and sign-in continue/,
    ),
  ).toBeVisible();
  await expect(page.getByText(/The hourly limit is reached/)).toBeVisible();
});

test("never requests maintenance data on a member's admin route", async ({
  page,
}) => {
  const { calls } = await mockMaintenance(page, false);
  for (const path of ["/admin/spotify", "/admin/data", "/admin/overview"]) {
    await page.goto(path);
    await expect(
      page.getByRole("heading", { name: "Admins only" }),
    ).toBeVisible();
  }
  await expect(
    page.getByRole("link", { name: "Spotify & limits" }),
  ).toHaveCount(0);
  expect(
    calls.filter(({ method }) =>
      [
        "GetISRCStatus",
        "PreviewISRCMerge",
        "GetSpotifyUsage",
        "GetInstanceStatus",
      ].includes(method),
    ),
  ).toHaveLength(0);
});
