import { expect, test, type Page } from "@playwright/test";

test.use({ locale: "en-US", timezoneId: "UTC" });
test.beforeEach(async ({ page }) => {
  await page.clock.setFixedTime(new Date("2026-12-10T12:00:00Z"));
});

type Call = { method: string; input: Record<string, unknown> };
type Onboarding = {
  gettingStartedPending?: boolean;
  statsHintPending?: boolean;
  historyReadyPending?: boolean;
  historyReady?: {
    addedPlays: string;
    oldestPlay?: string;
    finishedAt?: string;
  };
};
const finishedAt = "2026-12-10T11:30:00Z";

const listen = {
  id: "1",
  trackId: "song",
  trackName: "First Song",
  albumId: "album",
  albumName: "First Album",
  artists: [{ id: "artist", name: "First Artist" }],
  playedAt: "2026-12-10T11:00:00Z",
  durationMs: 180000,
};

// A signed-in account with the given onboarding progress.
async function fakeAccount(
  page: Page,
  options: {
    onboarding: Onboarding;
    localUsername?: string;
    localLoginFails?: boolean;
    listens?: (typeof listen)[];
    imports?: Record<string, unknown>[];
  },
) {
  const calls: Call[] = [];
  const onboarding = { ...options.onboarding };
  const local = { fails: options.localLoginFails ?? false };
  let localUsername = options.localUsername ?? "";
  await page.route("**/api/yourspotify.v1.*/**", (route) => {
    const method =
      new URL(route.request().url()).pathname.split("/").at(-1) ?? "";
    const input = route.request().postDataJSON() ?? {};
    calls.push({ method, input });
    const reply = (json: object) => route.fulfill({ json });
    switch (method) {
      case "GetSession":
        return reply({
          user: {
            id: "7",
            displayName: "New Listener",
            timezone: "UTC",
            spotifyOauthAvailable: true,
            spotifyAuthorizedAt: "2026-12-10T11:00:00Z",
          },
        });
      case "GetOnboarding":
        return reply({ onboarding });
      case "FinishOnboardingStep": {
        const step = String(input.step);
        if (step === "ONBOARDING_STEP_GETTING_STARTED")
          onboarding.gettingStartedPending = false;
        if (step === "ONBOARDING_STEP_STATS_HINT")
          onboarding.statsHintPending = false;
        if (step === "ONBOARDING_STEP_HISTORY_READY")
          onboarding.historyReadyPending = false;
        return reply({ onboarding });
      }
      case "GetLocalLogin":
        if (local.fails)
          return route.fulfill({ status: 500, json: { code: "internal" } });
        return reply(
          localUsername
            ? { username: localUsername }
            : { suggestedUsername: "new.listener" },
        );
      case "SetLocalLogin":
        localUsername = String(input.username || localUsername);
        return reply({ username: localUsername });
      case "ListHistory":
        return reply({ listens: options.listens ?? [] });
      case "GetPreferences":
        return reply({ preferences: { theme: "follow" } });
      case "ListImports":
        return reply({ imports: options.imports ?? [] });
      default:
        return reply({});
    }
  });
  const finished = () =>
    calls
      .filter(({ method }) => method === "FinishOnboardingStep")
      .map(({ input }) => input.step);
  return { calls, finished, onboarding, local };
}

for (const colorScheme of ["light", "dark"] as const) {
  test(`a new account sets up password sign-in and goes to imports in ${colorScheme}`, async ({
    page,
  }) => {
    await page.emulateMedia({ colorScheme });
    await page.setViewportSize({ width: 1280, height: 800 });
    const { calls, finished } = await fakeAccount(page, {
      onboarding: { gettingStartedPending: true, statsHintPending: true },
    });
    await page.goto("/history");

    const dialog = page.getByRole("dialog", {
      name: "Welcome to Your Spotify",
    });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByRole("heading")).toBeFocused();
    await expect(dialog.getByText("Step 1 of 2")).toBeVisible();
    const username = dialog.getByLabel("Username");
    await expect(username).toHaveValue("new.listener");
    await expect(username).toHaveAttribute("autocomplete", "username");

    // Keyboard only: a mismatch is explained before anything is saved.
    await dialog
      .getByLabel("Password", { exact: true })
      .fill("a long password");
    await dialog.getByLabel("Repeat the password").fill("another password");
    await dialog.getByLabel("Repeat the password").press("Enter");
    await expect(dialog.getByText("The passwords do not match.")).toBeVisible();
    expect(calls.some(({ method }) => method === "SetLocalLogin")).toBe(false);
    await dialog.getByLabel("Repeat the password").fill("a long password");
    await dialog.getByLabel("Repeat the password").press("Enter");

    const next = page.getByRole("dialog", { name: "Your listening, recorded" });
    await expect(next).toBeVisible();
    await expect(next.getByText("Step 2 of 2")).toBeVisible();
    await expect(next.getByRole("status")).toHaveText(
      "Password sign-in is on for new.listener.",
    );
    expect(
      calls.find(({ method }) => method === "SetLocalLogin")?.input,
    ).toEqual({ username: "new.listener", password: "a long password" });
    await expect(next.getByRole("heading")).toBeFocused();

    await next.getByRole("link", { name: "Import past listens" }).click();
    await expect(page).toHaveURL(/\/settings\/imports$/);
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect.poll(finished).toEqual(["ONBOARDING_STEP_GETTING_STARTED"]);

    // Back on History, the flow is done and the empty state offers imports.
    await page
      .getByRole("navigation", { name: "Main" })
      .getByRole("link", { name: "History" })
      .click();
    await expect(
      page.getByText("Nothing played yet. Your Spotify records new plays"),
    ).toBeVisible();
    await expect(
      page
        .locator(".first-plays")
        .getByRole("link", { name: "Import past listens" }),
    ).toHaveAttribute("href", "/settings/imports");
    await expect(page.getByRole("dialog")).toHaveCount(0);
    expect(finished()).toEqual(["ONBOARDING_STEP_GETTING_STARTED"]);
  });
}

test("getting started waits for History and closes for good when dismissed", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const { finished } = await fakeAccount(page, {
    onboarding: { gettingStartedPending: true, statsHintPending: true },
  });
  // A deep link to another page is not interrupted.
  await page.goto("/overview");
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await expect(page.getByRole("dialog")).toHaveCount(0);

  await page
    .getByRole("navigation", { name: "Main" })
    .getByRole("link", { name: "History" })
    .click();
  await expect(
    page.getByRole("dialog", { name: "Welcome to Your Spotify" }),
  ).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect.poll(finished).toEqual(["ONBOARDING_STEP_GETTING_STARTED"]);
  await page.reload();
  await expect(page.getByRole("heading", { name: "History" })).toBeVisible();
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("getting started works with touch on a phone", async ({ browser }) => {
  const context = await browser.newContext({
    viewport: { width: 390, height: 844 },
    hasTouch: true,
    isMobile: true,
    locale: "en-US",
    timezoneId: "UTC",
  });
  const page = await context.newPage();
  const { calls, finished } = await fakeAccount(page, {
    onboarding: { gettingStartedPending: true, statsHintPending: true },
  });
  await page.goto("/history");
  const dialog = page.getByRole("dialog", { name: "Welcome to Your Spotify" });
  await dialog.getByRole("button", { name: "Set up later" }).tap();
  const next = page.getByRole("dialog", { name: "Your listening, recorded" });
  await expect(next).toBeInViewport();
  await next.getByRole("button", { name: "Keep listening" }).tap();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect.poll(finished).toEqual(["ONBOARDING_STEP_GETTING_STARTED"]);
  expect(calls.some(({ method }) => method === "SetLocalLogin")).toBe(false);
  await context.close();
});

for (const colorScheme of ["light", "dark"] as const) {
  test(`the first import welcome opens Overview at all time with a short tour in ${colorScheme}`, async ({
    page,
  }) => {
    await page.emulateMedia({ colorScheme });
    await page.setViewportSize({ width: 1280, height: 800 });
    const { calls, finished } = await fakeAccount(page, {
      onboarding: {
        historyReadyPending: true,
        historyReady: {
          addedPlays: "12345",
          oldestPlay: "2016-03-01T10:00:00Z",
          finishedAt,
        },
      },
      listens: [listen],
    });
    await page.goto("/history");
    const dialog = page.getByRole("dialog", {
      name: "Your Spotify history is ready",
    });
    await expect(dialog).toContainText(
      "Your import added 12,345 plays, going back to 2016.",
    );
    await expect(dialog.getByRole("heading")).toBeFocused();
    await dialog.getByRole("button", { name: "Explore my stats" }).click();
    await expect(page).toHaveURL(/\/overview\?period=all$/);
    await expect.poll(finished).toEqual(["ONBOARDING_STEP_HISTORY_READY"]);

    const tour = page.getByRole("dialog", { name: "Choose a period" });
    await expect(tour).toBeVisible();
    await expect(tour.getByRole("heading")).toBeFocused();
    await expect(page.locator(".page-hero [data-tour='period']")).toHaveClass(
      /tour-target/,
    );
    await expect(
      page.getByRole("button", { name: "All time", pressed: true }),
    ).toBeVisible();

    // Keyboard: move to Next and continue.
    await page.keyboard.press("Tab");
    await expect(tour.getByRole("button", { name: "Next" })).toBeFocused();
    await page.keyboard.press("Enter");
    const charts = page.getByRole("dialog", { name: "See your charts" });
    await expect(charts).toBeVisible();
    await expect(
      page
        .getByRole("navigation", { name: "Main" })
        .getByRole("link", { name: "Songs" }),
    ).toHaveClass(/tour-target/);
    await expect(
      charts.getByRole("link", { name: "Open Charts" }),
    ).toHaveAttribute("href", "/top/songs?period=all");
    await charts.getByRole("button", { name: "Done" }).click();
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect(page.locator(".tour-target")).toHaveCount(0);
    expect(
      calls.filter(({ method }) => method === "FinishOnboardingStep"),
    ).toHaveLength(1);
  });
}

test("the welcome waits on pages people opened on purpose", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await fakeAccount(page, {
    onboarding: {
      historyReadyPending: true,
      historyReady: { addedPlays: "1", finishedAt },
    },
    listens: [listen],
  });
  await page.goto("/top/songs");
  await expect(page.getByRole("heading", { name: "Top songs" })).toBeVisible();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await page
    .getByRole("navigation", { name: "Main" })
    .getByRole("link", { name: "Overview" })
    .click();
  await expect(
    page.getByRole("dialog", { name: "Your Spotify history is ready" }),
  ).toContainText("Your import added 1 play.");
});

test("replays keep automatic progress and existing sign-in details", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const { calls, finished } = await fakeAccount(page, {
    onboarding: {
      gettingStartedPending: true,
      historyReady: { addedPlays: "40", oldestPlay: "2019-05-01T00:00:00Z" },
    },
    localUsername: "listener",
    listens: [listen],
  });
  await page.goto("/settings/account");
  const panel = page.getByRole("region", { name: "Welcome screens" });
  const replay = panel.getByRole("button", { name: "Replay getting started" });
  await replay.click();
  // The replay opens in place, with wording that fits any sign-in method.
  const dialog = page.getByRole("dialog", { name: "Welcome to Your Spotify" });
  await expect(dialog).toBeVisible();
  await expect(page).toHaveURL(/\/settings\/account$/);
  await expect(dialog).not.toContainText("signed in with Spotify");
  await expect(dialog).toContainText("later in Settings → Account");
  await expect(dialog.getByRole("status")).toHaveText(
    "Password sign-in is already on for listener. You can change it in Settings → Account.",
  );
  await expect(dialog.getByLabel("Password", { exact: true })).toHaveCount(0);
  await dialog.getByRole("button", { name: "Continue" }).click();
  await page
    .getByRole("dialog", { name: "Your listening, recorded" })
    .getByRole("button", { name: "Keep listening" })
    .click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page).toHaveURL(/\/settings\/account$/);
  await expect(replay).toBeFocused();

  // Without an import time, the welcome describes the imported history.
  await panel
    .getByRole("button", { name: "Replay listening history tour" })
    .click();
  const welcome = page.getByRole("dialog", {
    name: "Your Spotify history is ready",
  });
  await expect(welcome).toContainText(
    "Your imported history has 40 plays, going back to 2019.",
  );
  await welcome.getByRole("button", { name: "Not now" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(
    panel.getByRole("button", { name: "Replay listening history tour" }),
  ).toBeFocused();

  expect(finished()).toEqual([]);
  expect(calls.some(({ method }) => method === "SetLocalLogin")).toBe(false);

  // The automatic flow is still due on History.
  await page
    .getByRole("navigation", { name: "Main" })
    .getByRole("link", { name: "History" })
    .click();
  await expect(
    page.getByRole("dialog", { name: "Welcome to Your Spotify" }),
  ).toContainText("You signed in with Spotify.");
});

test("getting started offers a retry when sign-in details cannot load", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const { calls, finished, local } = await fakeAccount(page, {
    onboarding: { gettingStartedPending: true, statsHintPending: true },
    localUsername: "listener",
    localLoginFails: true,
  });
  await page.goto("/history");
  const dialog = page.getByRole("dialog", { name: "Welcome to Your Spotify" });
  await expect(dialog.getByRole("alert")).toHaveText(
    "Could not check password sign-in.",
  );
  await expect(dialog.getByLabel("Username")).toHaveCount(0);
  local.fails = false;
  await dialog.getByRole("button", { name: "Try again" }).click();
  await expect(dialog.getByRole("status")).toContainText(
    "Password sign-in is already on for listener.",
  );

  // Continuing without the details skips the form.
  local.fails = true;
  await page.reload();
  await page
    .getByRole("dialog", { name: "Welcome to Your Spotify" })
    .getByRole("button", { name: "Continue" })
    .click();
  await expect(
    page.getByRole("dialog", { name: "Your listening, recorded" }),
  ).toBeVisible();
  expect(calls.some(({ method }) => method === "SetLocalLogin")).toBe(false);
  expect(finished()).toEqual([]);
});

test("a prompt left by navigating away returns on the next visit", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const { finished } = await fakeAccount(page, {
    onboarding: { gettingStartedPending: true, statsHintPending: true },
  });
  await page.goto("/overview");
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  const history = page
    .getByRole("navigation", { name: "Main" })
    .getByRole("link", { name: "History" });
  await history.click();
  const dialog = page.getByRole("dialog", { name: "Welcome to Your Spotify" });
  await expect(dialog).toBeVisible();
  await page.goBack();
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await history.click();
  await expect(dialog).toBeVisible();
  expect(finished()).toEqual([]);
});

test("an import that finishes on the Imports page opens the welcome there", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const job = {
    id: "1",
    status: "progress",
    format: "privacy",
    position: "4",
    total: "12",
    createdAt: "2026-12-10T11:00:00Z",
  };
  const { finished, onboarding } = await fakeAccount(page, {
    onboarding: { gettingStartedPending: true, statsHintPending: true },
    imports: [job],
  });
  // People who went straight to Imports are not interrupted by getting started.
  await page.goto("/settings/imports");
  await expect(page.getByLabel("Spotify JSON files")).toBeVisible();
  await expect(page.getByRole("dialog")).toHaveCount(0);

  Object.assign(job, { status: "success", position: "12" });
  Object.assign(onboarding, {
    historyReadyPending: true,
    historyReady: {
      addedPlays: "12",
      oldestPlay: "2018-01-01T00:00:00Z",
      finishedAt,
    },
  });
  const welcome = page.getByRole("dialog", {
    name: "Your Spotify history is ready",
  });
  await expect(welcome).toContainText(
    "Your import added 12 plays, going back to 2018.",
    { timeout: 10_000 },
  );
  await welcome.getByRole("button", { name: "Not now" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect.poll(finished).toEqual(["ONBOARDING_STEP_HISTORY_READY"]);

  // Getting started still waits for History.
  await page
    .getByRole("navigation", { name: "Main" })
    .getByRole("link", { name: "History" })
    .click();
  await expect(
    page.getByRole("dialog", { name: "Welcome to Your Spotify" }),
  ).toBeVisible();
});

test("before a qualifying import, Settings links to imports instead of the tour", async ({
  page,
}) => {
  await fakeAccount(page, { onboarding: {} });
  await page.goto("/settings/account");
  const panel = page.getByRole("region", { name: "Welcome screens" });
  await expect(
    panel.getByRole("button", { name: "Replay listening history tour" }),
  ).toHaveCount(0);
  await panel.getByRole("link", { name: "Import past listens" }).click();
  await expect(page).toHaveURL(/\/settings\/imports$/);
});

test("accounts that never import get a light pointer to their stats", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const { finished } = await fakeAccount(page, {
    onboarding: { statsHintPending: true },
    listens: [listen],
  });
  await page.goto("/history");
  const hint = page.getByRole("complementary", { name: "Your stats" });
  await expect(hint).toContainText("Your first plays are in.");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await hint.getByRole("link", { name: "See your stats" }).click();
  await expect(page).toHaveURL(/\/overview$/);
  await expect.poll(finished).toEqual(["ONBOARDING_STEP_STATS_HINT"]);
  await page.goBack();
  await expect(page.getByRole("heading", { name: "History" })).toBeVisible();
  await expect(hint).toHaveCount(0);
});

test("shared views never load account onboarding", async ({ page }) => {
  const { calls } = await fakeAccount(page, {
    onboarding: {
      gettingStartedPending: true,
      historyReadyPending: true,
      historyReady: { addedPlays: "3" },
    },
  });
  await page.goto("/share/fixture-token");
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  expect(calls.some(({ method }) => method === "GetOnboarding")).toBe(false);
});
