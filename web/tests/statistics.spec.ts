import { expect, test, type Page } from "@playwright/test";

const ranking = {
  CATALOG_KIND_TRACK: {
    id: "song-fixture",
    name: "Fixture Song",
    subtitle: "Fixture Artist",
  },
  CATALOG_KIND_ARTIST: { id: "artist-fixture", name: "Fixture Artist" },
  CATALOG_KIND_ALBUM: {
    id: "album-fixture",
    name: "Fixture Album",
    subtitle: "Fixture Artist",
  },
} as const;

const total = { listens: "24", durationMs: "3600000" };
const days = [
  { date: "2026-10-08", total: { listens: "12", durationMs: "2400000" } },
  { date: "2026-10-10", total: { listens: "12", durationMs: "1200000" } },
];

type RPC = {
  method: string;
  kind: keyof typeof ranking;
  metric: string;
  limit?: number;
  offset?: number;
  id: string;
  userIds?: string[];
  useMinimum?: boolean;
  period?: { start: string; end: string };
  shareToken?: string;
  cookie?: string;
};

async function installStatisticsFixture(
  page: Page,
  options: {
    empty?: boolean;
    failOnce?: string;
    dayHours?: boolean;
    loggedOut?: boolean;
    expire?: string;
    metric?: "number" | "duration";
    rankedCount?: number;
    failTopOffsetOnce?: number;
    preferredPeriod?: "day" | "week" | "month" | "year";
    topItems?: number;
    shares?: ReadonlyMap<string, string>;
    weekStartsOn?: number;
    waitForTop?: (request: RPC) => Promise<void> | undefined;
  } = {},
) {
  const calls: RPC[] = [];
  let failOnce = options.failOnce;
  let failTopOffsetOnce = options.failTopOffsetOnce;
  await page.route("**/fixture-stats.svg", (route) =>
    route.fulfill({
      contentType: "image/svg+xml",
      body: '<svg xmlns="http://www.w3.org/2000/svg" width="112" height="112"><rect width="112" height="112" fill="#6a176e"/><circle cx="56" cy="56" r="36" fill="#ea9840"/></svg>',
    }),
  );
  await page.route("**/api/yourspotify.v1.*/**", async (route) => {
    const method = new URL(route.request().url()).pathname.split("/").at(-1)!;
    const headers = await route.request().allHeaders();
    const request: RPC = {
      ...route.request().postDataJSON(),
      method,
      shareToken: headers["x-yourspotify-share-token"],
      cookie: headers.cookie,
    };
    calls.push(request);
    const shareName = options.shares?.get(request.shareToken ?? "");
    if (request.shareToken && !shareName) {
      return route.fulfill({
        status: 401,
        json: { code: "unauthenticated", message: "Invalid share link" },
      });
    }
    if (method === "GetSession") {
      const user = {
        id: "self",
        displayName: "Fixture Listener",
        timezone: "Europe/Helsinki",
        dateFormat: "en-US",
        weekStartsOn: options.weekStartsOn,
      };
      return route.fulfill({ json: options.loggedOut ? {} : { user } });
    }
    if (method === "GetPreferences") {
      return route.fulfill({
        json: {
          preferences: {
            metric: options.metric ?? "number",
            statsPeriod: options.preferredPeriod,
            topItems: options.topItems,
          },
        },
      });
    }
    if (method === options.expire) {
      return route.fulfill({
        status: 401,
        json: { code: "unauthenticated", message: "Session expired" },
      });
    }
    if (method === failOnce) {
      failOnce = undefined;
      return route.fulfill({
        status: 500,
        json: { code: "internal", message: "Fixture error" },
      });
    }

    function rankedItem(kind: keyof typeof ranking) {
      const ranked = ranking[kind];
      return {
        ...ranked,
        name: shareName ? `${shareName} ${ranked.name}` : ranked.name,
        imageUrl: "/fixture-stats.svg",
        total,
      };
    }
    const tracks = [rankedItem("CATALOG_KIND_TRACK")];
    const kind = request.kind ?? "CATALOG_KIND_TRACK";
    const item = rankedItem(kind);
    switch (method) {
      case "GetShareInfo":
        return route.fulfill({
          json: {
            timezone: "Europe/Helsinki",
            dateFormat: "en-US",
            weekStartsOn: options.weekStartsOn ?? 1,
          },
        });
      case "GetOverview":
        if (request.period?.start === "2026-10-07T20:59:59.999Z") {
          return route.fulfill({
            json: {
              total: days[0].total,
              days: [days[0]],
              heatmap: options.dayHours
                ? [{ weekday: 4, hour: 21, total: days[0].total }]
                : [],
            },
          });
        }
        return route.fulfill({
          json: options.empty
            ? {}
            : {
                total,
                days,
                distinctTracks: "8",
                distinctArtists: "5",
                distinctAlbums: "6",
                heatmap: [{ weekday: 4, hour: 21, total }],
                timezone: "Europe/Helsinki",
              },
        });
      case "GetTop": {
        await options.waitForTop?.(request);
        if (options.empty) return route.fulfill({ json: { items: [] } });
        if (!options.rankedCount)
          return route.fulfill({ json: { items: [item] } });
        const offset = request.offset ?? 0;
        if (offset === failTopOffsetOnce) {
          failTopOffsetOnce = undefined;
          return route.fulfill({ status: 500, json: { code: "internal" } });
        }
        const end = Math.min(
          offset + (request.limit ?? 50),
          options.rankedCount,
        );
        const items = Array.from({ length: end - offset }, (_, i) => ({
          ...item,
          id: `${item.id}-${i + offset + 1}`,
          name: `${item.name} ${i + offset + 1}`,
        }));
        return route.fulfill({
          json: {
            items,
            nextOffset: end < options.rankedCount ? end : undefined,
          },
        });
      }
      case "GetItem":
        return route.fulfill({
          json: {
            item,
            days,
            firstPlayedAt: "2026-10-08T10:00:00Z",
            lastPlayedAt: "2026-10-10T10:00:00Z",
            relatedTracks: kind === "CATALOG_KIND_TRACK" ? [] : tracks,
          },
        });
      case "GetAlbumTracklist":
        return route.fulfill({
          json: {
            complete: true,
            tracks: [
              {
                id: "album-variant",
                name: "First on the album",
                disc: 1,
                number: 1,
                recordingId: "song-fixture",
              },
              {
                id: "unplayed",
                name: "Unplayed album song",
                disc: 2,
                number: 1,
              },
            ],
          },
        });
      case "GetItemListeningPattern": {
        function counts(length: number, rows: [number, number, number][]) {
          const totals = Array.from({ length }, () => ({
            listens: "0",
            durationMs: "0",
          }));
          for (const [index, plays, duration] of rows)
            totals[index] = {
              listens: String(plays),
              durationMs: String(duration),
            };
          return totals;
        }
        return route.fulfill({
          json: {
            item: {
              weekdays: counts(7, [
                [0, 3, 90000],
                [6, 1, 90000],
              ]),
              hours: counts(24, [
                [0, 1, 90000],
                [23, 3, 90000],
              ]),
            },
            overall: {
              weekdays: counts(7, [
                [0, 3, 90000],
                [1, 2, 450000],
                [6, 5, 360000],
              ]),
              hours: counts(24, [
                [0, 5, 360000],
                [6, 2, 450000],
                [23, 3, 90000],
              ]),
            },
          },
        });
      }
      case "ListItemHistory":
        return route.fulfill({
          json: {
            listens: [
              {
                id: "100",
                trackId: "song-fixture",
                trackName: "Playback fixture",
                playedAt: "2026-10-10T10:00:00Z",
                durationMs: 200000,
              },
            ],
          },
        });
      case "ListCollaborators":
        return route.fulfill({
          json: {
            collaborators: [{ id: "friend", displayName: "Fixture Friend" }],
          },
        });
      case "GetCollaborativeTop":
        return route.fulfill({ json: { items: [{ ...item, score: 0.125 }] } });
      default:
        return route.fulfill({ status: 404 });
    }
  });
  return calls;
}

test.use({ locale: "en-US", timezoneId: "Europe/Helsinki" });

test("overview timeline has hover, keyboard dates, a table and a cover tint", async ({
  page,
}) => {
  await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
  await installStatisticsFixture(page);
  await page.goto("/overview?period=all");
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await expect(
    page.getByRole("link", { name: "Your top artist: Fixture Artist" }),
  ).toHaveAttribute("href", "/artist/artist-fixture?period=all");
  const timeline = page.getByRole("group", { name: "Listening timeline" });
  await expect(timeline.locator("svg")).toBeVisible();
  await expect(
    timeline.locator("svg").getByText("20m", { exact: true }),
  ).toBeVisible();
  await expect(
    timeline.locator("svg").getByText("Oct 8", { exact: true }),
  ).toHaveCSS("font-family", /Geist Mono/);
  await expect(page.locator("body")).toHaveClass(/dark-vars/);
  const stroke = timeline.locator('svg [stroke="var(--tint)"]').first();
  await expect(stroke).toBeVisible();
  const darkStroke = await stroke.evaluate(
    (line) => getComputedStyle(line).stroke,
  );

  await timeline.focus();
  await expect(timeline.getByRole("status")).toHaveText("Oct 8, 2026 · 40m");
  await timeline.press("ArrowRight");
  await expect(timeline.getByRole("status")).toHaveText("Oct 9, 2026 · 0m");
  await timeline.press("End");
  await expect(timeline.getByRole("status")).toHaveText("Oct 10, 2026 · 20m");
  await timeline.press("Escape");
  await expect(timeline.getByRole("status")).toBeEmpty();
  await timeline.hover({ position: { x: 55, y: 80 } });
  await expect(
    timeline.locator("svg").getByText("Oct 8, 2026 · 40m"),
  ).toBeVisible();

  await expect(page.getByText("Listening data table")).toHaveCount(0);
  await expect(
    page.getByRole("table", { name: "Listening over time" }).getByRole("row"),
  ).toHaveCount(4);
  await expect(
    page.getByRole("table", { name: "Listening time by weekday and hour" }),
  ).toBeVisible();
  const desktopWidth = Number(
    await timeline.locator("svg").getAttribute("width"),
  );
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
  await expect(page.locator("body")).toHaveClass(/light-vars/);
  await expect
    .poll(() => stroke.evaluate((line) => getComputedStyle(line).stroke))
    .not.toBe(darkStroke);
  await page.setViewportSize({ width: 390, height: 844 });
  await expect
    .poll(async () =>
      Number(await timeline.locator("svg").getAttribute("width")),
    )
    .toBeLessThan(desktopWidth);
});

test("the overview stacks its columns as the sidebar collapses to a rail", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1101, height: 900 });
  await installStatisticsFixture(page);
  await page.goto("/overview?period=all");
  const activity = page.getByRole("region", { name: "Listening over time" });
  const songs = page.getByRole("region", { name: "Top songs" });
  await expect(activity).toBeVisible();
  await expect(songs).toBeVisible();
  expect((await activity.boundingBox())!.y).toBe(
    (await songs.boundingBox())!.y,
  );
  await page.setViewportSize({ width: 1050, height: 900 });
  expect((await songs.boundingBox())!.y).toBeGreaterThan(
    (await activity.boundingBox())!.y,
  );
  expect((await songs.boundingBox())!.x).toBe(
    (await activity.boundingBox())!.x,
  );
});

test("a day without hourly totals shows the date, time and plays together", async ({
  page,
}) => {
  await installStatisticsFixture(page);
  await page.goto("/overview?period=day&at=2026-10-08");
  const activity = page.getByRole("region", { name: "Listening over time" });
  await expect(activity.getByText("Oct 8, 2026")).toBeVisible();
  await expect(activity).toContainText("40m listened · 12 plays");
});

test("a day with hourly totals shows local time buckets", async ({ page }) => {
  await installStatisticsFixture(page, { dayHours: true });
  await page.goto("/overview?period=day&at=2026-10-08");
  const timeline = page.getByRole("group", { name: "Listening timeline" });
  await timeline.focus();
  await expect(timeline.getByRole("status")).toContainText("00:00 · 0m");
  const hour = page.getByRole("row", { name: /21:00/ });
  await expect(hour.getByRole("cell", { name: "12", exact: true })).toHaveCount(
    1,
  );
  await expect(hour.getByRole("cell", { name: "40m" })).toHaveCount(1);
});

test("sidebar chart links preserve custom dates and browser history", async ({
  page,
}) => {
  await installStatisticsFixture(page);
  const dates = "period=custom&from=2026-10-01&to=2026-10-20";
  await page.goto(`/top/songs?${dates}&metric=duration`);
  const nav = page.getByRole("navigation", { name: "Main", exact: true });
  for (const label of ["Artists", "Albums"]) {
    await nav.getByRole("link", { name: label, exact: true }).click();
    await expect(page).toHaveURL(`/top/${label.toLowerCase()}?${dates}`);
  }
  await page.goBack();
  await expect(page).toHaveURL(`/top/artists?${dates}`);
  await page.setViewportSize({ width: 390, height: 900 });
  await nav.getByRole("link", { name: "Charts" }).click();
  await expect(page).toHaveURL(`/top/songs?${dates}`);
});

test("mobile ranks by time, follows all three kinds and fits the viewport in light mode", async ({
  page,
}) => {
  await page.setViewportSize({ width: 320, height: 844 });
  await page.emulateMedia({ colorScheme: "light" });
  const calls = await installStatisticsFixture(page);
  await page.goto("/top/songs?period=month&at=2026-10-01");
  const charts = page.getByRole("navigation", { name: "Charts" });
  const songs = page.getByRole("region", { name: "Songs", exact: true });
  const row = songs.getByRole("link", { name: /Fixture Song/ });
  await expect(row).toHaveAccessibleName(
    "Fixture Song Fixture Artist 24 plays",
  );
  await expect(row.locator(".stats-row-time")).toBeHidden();
  await page.getByRole("button", { name: "Time", exact: true }).click();
  await expect(
    page.getByRole("button", { name: "Time", exact: true }),
  ).toHaveAttribute("aria-pressed", "true");
  await expect(row).toHaveAccessibleName(
    "Fixture Song Fixture Artist 1 hour listened",
  );
  await expect(row.locator(".stats-row-plays")).toBeHidden();
  await expect
    .poll(
      () =>
        calls.find((call) => call.metric === "RANKING_METRIC_DURATION")?.period,
    )
    .toStrictEqual({
      start: "2026-09-30T20:59:59.999Z",
      end: "2026-10-31T22:00:00Z",
    });
  for (const [tab, name, path] of [
    ["Songs", "Fixture Song", "song"],
    ["Albums", "Fixture Album", "album"],
    ["Artists", "Fixture Artist", "artist"],
  ]) {
    await charts.getByRole("link", { name: tab }).click();
    await page
      .getByRole("link", { name: new RegExp(name) })
      .last()
      .click();
    await expect(page).toHaveURL(
      new RegExp(`/${path}/${path}-fixture\\?period=month`),
    );
    await expect(
      page.getByRole("heading", { name: "Monthly listening" }),
    ).toBeVisible();
    await expect(page.getByText("Oct 8, 2026").first()).toBeVisible();
    const plot = page
      .getByRole("group", { name: "Listening timeline" })
      .locator("svg");
    await expect(plot).toBeVisible();
    await expect(page.locator("body")).toHaveClass(/light-vars/);
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBeLessThanOrEqual(320);
    await page.goBack();
  }
});

test("collaborator selection opens URL-addressable average rankings", async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 680 });
  const calls = await installStatisticsFixture(page);
  const affinityCalls = () =>
    calls.filter((call) => call.method === "GetCollaborativeTop");
  await page.goto("/collaborative/affinity");
  // The only other listener is picked straight away.
  const friend = page.getByRole("button", {
    name: "Fixture Friend",
    exact: true,
  });
  await expect(friend).toHaveAttribute("aria-pressed", "true");
  await expect(page).toHaveURL(/ids=friend/);
  // Phones keep the period buttons.
  await page
    .getByRole("button", { name: "Last 12 months", exact: true })
    .click();
  await expect(page).toHaveURL(/period=12m/);
  await expect(friend).toHaveAttribute("aria-pressed", "true");

  await page.getByRole("radio", { name: "Albums" }).click();
  await page.getByRole("radio", { name: "Blended" }).click();
  await expect(page).toHaveURL(
    /\/collaborative\/top\/albums\/average\?.*ids=friend/,
  );
  await expect(
    page.getByRole("heading", { name: "Blended albums" }),
  ).toBeVisible();
  const row = page.getByRole("link", { name: /^Fixture Album/ });
  await expect(row).toBeVisible();
  const expected = {
    method: "GetCollaborativeTop",
    kind: "CATALOG_KIND_ALBUM",
    userIds: ["self", "friend"],
  };
  await expect.poll(() => calls.at(-1)).toMatchObject(expected);
  const asked = affinityCalls().length;
  await page.reload();
  await expect(row).toBeVisible();
  await expect(page.getByRole("radio", { name: "Albums" })).toHaveAttribute(
    "aria-checked",
    "true",
  );
  await expect(friend).toHaveAttribute("aria-pressed", "true");
  expect(affinityCalls()).toHaveLength(asked + 1);
});

test("top shows a retryable failure and then an empty result", async ({
  page,
}) => {
  await installStatisticsFixture(page, { failOnce: "GetTop", empty: true });
  await page.goto("/top/artists");
  await expect(page.getByRole("alert")).toContainText(
    "Could not load top artists.",
  );
  await page.getByRole("button", { name: "Try again" }).click();
  // Rankings open on all time, which has nothing wider to offer.
  await expect(
    page.getByRole("heading", { name: "Nothing played yet" }),
  ).toBeVisible();
  await expect(page.locator(".stats-empty").getByRole("button")).toHaveCount(0);
  await expect(
    page.getByRole("group", { name: "Ranking metric" }),
  ).toBeHidden();
});

test("rankings use the saved metric until the viewer changes it", async ({
  page,
}) => {
  const calls = await installStatisticsFixture(page, { metric: "duration" });
  await page.goto("/top/songs");
  await expect(
    page.getByRole("button", { name: "Time", exact: true }),
  ).toHaveAttribute("aria-pressed", "true");
  expect(
    calls
      .filter(({ method }) => method === "GetTop")
      .map(({ metric }) => metric),
  ).toStrictEqual(["RANKING_METRIC_DURATION"]);
  await page.getByRole("button", { name: "Plays", exact: true }).click();
  await expect(page).toHaveURL(/metric=listens$/);
  await expect
    .poll(
      () => calls.filter(({ method }) => method === "GetTop").at(-1)?.metric,
    )
    .toBe("RANKING_METRIC_LISTENS");
});

test("keeps rankings in place during a slow metric change", async ({
  page,
}) => {
  let releaseRanking!: () => void;
  const waitForRanking = new Promise<void>((resolve) => {
    releaseRanking = resolve;
  });
  await installStatisticsFixture(page, {
    waitForTop: ({ metric }) =>
      metric === "RANKING_METRIC_DURATION" ? waitForRanking : undefined,
  });
  await page.goto("/top/songs");
  const section = page.getByRole("region", { name: "Songs", exact: true });
  const row = section.getByRole("listitem").first();
  await expect(row).toContainText("Fixture Song");
  const firstPosition = await row.boundingBox();
  try {
    await section.getByRole("button", { name: "Time", exact: true }).click();
    await expect(section.locator('[aria-busy="true"]')).toHaveCount(1);
    await expect(row).toContainText("Fixture Song");
    expect(await row.boundingBox()).toStrictEqual(firstPosition);
  } finally {
    releaseRanking();
  }
  await expect(section.locator('[aria-busy="true"]')).toHaveCount(0);
  await expect(row).toContainText("Fixture Song");
});

test("top charts append pages on scroll, retry a failed page and keep rankings separate", async ({
  page,
}) => {
  const calls = await installStatisticsFixture(page, {
    rankedCount: 102,
    failTopOffsetOnce: 50,
  });
  await page.goto("/top/songs");
  const rows = page.getByRole("listitem");
  const offsets = () =>
    calls
      .filter(({ method }) => method === "GetTop")
      .map(({ offset }) => offset ?? 0);
  await expect(rows).toHaveCount(50);
  expect(offsets()).toStrictEqual([0]);
  await rows.last().scrollIntoViewIfNeeded();
  await expect(page.getByRole("alert")).toHaveText(
    "Could not load more songs.",
  );
  await expect(rows).toHaveCount(50);
  expect(offsets()).toStrictEqual([0, 50]);
  await page.getByRole("button", { name: "Try again" }).click();
  await expect(rows).toHaveCount(100);
  await rows.last().scrollIntoViewIfNeeded();
  await expect(rows).toHaveCount(102);
  expect(offsets()).toStrictEqual([0, 50, 50, 100]);
  await page
    .getByRole("navigation", { name: "Charts" })
    .getByRole("link", { name: "Artists" })
    .click();
  await expect(rows).toHaveCount(50);
  await expect(rows.first()).toContainText("Fixture Artist");
});

test("a logged-out visitor makes no statistics requests", async ({ page }) => {
  const calls = await installStatisticsFixture(page, { loggedOut: true });
  await page.goto("/overview");
  await expect(page).toHaveURL(/\/login$/);
  expect(calls.map((call) => call.method)).toStrictEqual(["GetSession"]);
});

test("an expired authenticated stats session returns to login", async ({
  page,
}) => {
  await installStatisticsFixture(page, { expire: "GetTop" });
  await page.goto("/top/artists");
  await expect(page).toHaveURL(/\/login$/);
});

test("shared overview, chart tabs and related items keep the share scope", async ({
  page,
  context,
  baseURL,
}) => {
  const calls = await installStatisticsFixture(page, {
    shares: new Map([["fixture-share", "Shared"]]),
  });
  await context.addCookies([
    { name: "yourspotify_session", value: "private-fixture", url: baseURL! },
  ]);
  await page.goto("/share/fixture-share?period=all");
  await expect(page.getByText("Read-only", { exact: true })).toBeVisible();
  await expect(page.locator(".share-header .brand-mark")).toBeVisible();
  await expect(page.getByRole("button", { name: "Account" })).toHaveCount(0);
  await expect(
    page.getByRole("group", { name: "Listening timeline" }).locator("svg"),
  ).toBeVisible();
  await expect(page.locator("header img")).toBeVisible();
  await expect(
    page.getByRole("link", { name: "Top artist: Shared Fixture Artist" }),
  ).toHaveAttribute(
    "href",
    "/share/fixture-share/artist/artist-fixture?period=all",
  );
  await page.getByRole("link", { name: "All artists" }).click();
  await expect(page).toHaveURL(
    /\/share\/fixture-share\/top\/artists\?period=all$/,
  );
  const charts = page.getByRole("navigation", { name: "Charts" });
  await charts.getByRole("link", { name: "Albums" }).click();
  await page.getByRole("button", { name: "Time", exact: true }).click();
  await page.getByRole("link", { name: "View Shared Fixture Album" }).click();
  await expect(page).toHaveURL(
    /\/share\/fixture-share\/album\/album-fixture\?/,
  );
  await page.getByRole("link", { name: /Shared Fixture Song/ }).click();
  await expect(page).toHaveURL(
    /\/share\/fixture-share\/song\/song-fixture\?period=all$/,
  );
  await page.getByRole("link", { name: "Top songs", exact: true }).click();
  await expect(page).toHaveURL(
    /\/share\/fixture-share\/top\/songs\?period=all$/,
  );
  await expect(
    page.getByText("Shared Fixture Song", { exact: true }).first(),
  ).toBeVisible();

  expect(new Set(calls.map(({ method }) => method))).toStrictEqual(
    new Set([
      "GetShareInfo",
      "GetOverview",
      "GetTop",
      "GetItem",
      "GetAlbumTracklist",
    ]),
  );
  expect(
    calls.map(({ shareToken, cookie }) => ({ shareToken, cookie })),
  ).toStrictEqual(
    calls.map(() => ({ shareToken: "fixture-share", cookie: undefined })),
  );
});

// Once a source file changes while the tests run, Vite serves the modules
// that depend on it with a `?t=` timestamp. Importing the bare path would
// then load a second router or query client that the app does not use, so
// import the exact URL the page loaded.
async function navigate(page: Page, path: string) {
  await page.evaluate(async (to) => {
    const modulePath = "/src/router.ts";
    const loaded = performance
      .getEntriesByType("resource")
      .map(({ name }) => name)
      .filter((name) => new URL(name).pathname === modulePath)
      .at(-1);
    const { router } = await import(loaded ?? modulePath);
    await router.push(to);
  }, path);
}

async function sharedCache(page: Page): Promise<string[]> {
  return page.evaluate(async () => {
    const modulePath = "/src/api.ts";
    const loaded = performance
      .getEntriesByType("resource")
      .map(({ name }) => name)
      .filter((name) => new URL(name).pathname === modulePath)
      .at(-1);
    const { queryClient } = await import(loaded ?? modulePath);
    return queryClient
      .getQueryCache()
      .findAll({ queryKey: ["shared-statistics"] })
      .map((query: { queryHash: string }) => query.queryHash);
  });
}

test.describe("shared dates outside the owner's timezone", () => {
  test.use({ timezoneId: "America/Los_Angeles" });

  test("uses the share owner's local day for the first statistics request", async ({
    page,
  }) => {
    const calls = await installStatisticsFixture(page, {
      shares: new Map([["fixture-share", "Shared"]]),
    });
    await page.goto("/share/fixture-share?period=day&at=2026-10-08");
    await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
    await expect
      .poll(() => calls.find(({ method }) => method === "GetOverview")?.period)
      .toStrictEqual({
        start: "2026-10-07T20:59:59.999Z",
        end: "2026-10-08T21:00:00Z",
      });
  });
});

test("token changes and exit clear the previous shared cache", async ({
  page,
}) => {
  const shares = new Map([
    ["fixture-first", "First owner"],
    ["fixture-second", "Second owner"],
  ]);
  const calls = await installStatisticsFixture(page, { shares });
  await page.goto("/share/fixture-first/top/songs");
  await expect(
    page.getByText("First owner Fixture Song", { exact: true }).first(),
  ).toBeVisible();
  const firstKeys = await sharedCache(page);
  expect(firstKeys).toHaveLength(2);
  expect(firstKeys.every((key) => !key.includes("fixture-first"))).toBe(true);

  await navigate(page, "/share/fixture-second/top/songs");
  await expect(
    page.getByText("Second owner Fixture Song", { exact: true }).first(),
  ).toBeVisible();
  await expect(
    page.getByText("First owner Fixture Song", { exact: true }),
  ).toHaveCount(0);
  const secondKeys = await sharedCache(page);
  expect(secondKeys).toHaveLength(2);
  expect(secondKeys).not.toStrictEqual(firstKeys);

  await navigate(page, "/top/songs");
  await expect(page.getByRole("button", { name: "Account" })).toBeVisible();
  await expect(
    page.getByText("Fixture Song", { exact: true }).first(),
  ).toBeVisible();
  expect(await sharedCache(page)).toStrictEqual([]);
  expect(
    calls
      .filter(({ method }) => method === "GetTop")
      .map(({ shareToken }) => shareToken),
  ).toStrictEqual(["fixture-first", "fixture-second", undefined]);
});

test("revoked shares show a focused error without expiring the signed-in session", async ({
  page,
}) => {
  const shares = new Map([["fixture-revoked", "Shared"]]);
  const calls = await installStatisticsFixture(page, { shares });
  await page.goto("/top/songs");
  await expect(page.getByRole("button", { name: "Account" })).toBeVisible();
  await expect(
    page.getByText("Fixture Song", { exact: true }).first(),
  ).toBeVisible();
  await navigate(page, "/share/fixture-revoked?period=all");
  await expect(
    page.getByText("Shared Fixture Song", { exact: true }),
  ).toBeVisible();
  shares.clear();
  await page.getByRole("link", { name: "All artists" }).click();
  await expect(page).toHaveURL(
    /\/share\/fixture-revoked\/top\/artists\?period=all$/,
  );
  await expect(page.getByRole("alert")).toContainText(
    "invalid or has been revoked",
  );
  await expect(
    page.getByRole("heading", { name: "Share link unavailable" }),
  ).toBeFocused();
  await expect(page.getByText("Read-only", { exact: true })).toBeVisible();
  await expect.poll(() => sharedCache(page)).toStrictEqual([]);

  await navigate(page, "/top/songs");
  await expect(page.getByRole("button", { name: "Account" })).toBeVisible();
  expect(calls.filter(({ method }) => method === "GetSession")).toHaveLength(1);
});

test("a chart that fails to load shows its data and can be retried", async ({
  page,
}) => {
  await page.setViewportSize({ width: 320, height: 844 });
  await installStatisticsFixture(page);
  // Vite adds `?t=` to the URL once the file changes during a run.
  const chartCode = /\/ChartPlot\.vue(\?|$)/;
  await page.route(chartCode, (route) => route.abort());
  await page.goto("/overview?period=all");
  const activity = page.getByRole("region", { name: "Listening over time" });
  await expect(activity.getByRole("alert")).toHaveText(
    /Could not load the chart\./,
  );
  const data = activity.getByRole("region", { name: "Listening data" });
  await expect(
    data.getByRole("table", { name: "Listening over time" }),
  ).toBeVisible();
  await expect(data.getByRole("row", { name: /Oct 10, 2026/ })).toBeVisible();
  await data.focus();
  await expect(data).toBeFocused();
  expect(
    await page.locator("body").evaluate((body) => body.scrollWidth),
  ).toBeLessThanOrEqual(320);

  await page.unroute(chartCode);
  await activity.getByRole("button", { name: "Try again" }).click();
  await expect(
    activity.getByRole("group", { name: "Listening timeline" }).locator("svg"),
  ).toBeVisible();
  await expect(activity.getByRole("alert")).toHaveCount(0);
  await expect(data).toHaveCount(0);
  await expect(
    activity.getByRole("table", { name: "Listening over time" }),
  ).toHaveCount(1);
});

test("album detail shows release order and opens owned playback history", async ({
  page,
}) => {
  const calls = await installStatisticsFixture(page);
  await page.goto("/album/album-fixture?period=all");
  const tracklist = page.getByRole("region", { name: "Album tracklist" });
  await expect(tracklist.getByRole("listitem")).toHaveCount(2);
  await expect(tracklist.getByRole("link").nth(0)).toHaveAttribute(
    "href",
    "/song/song-fixture?period=all",
  );
  await expect(tracklist.getByRole("link").nth(1)).toHaveAttribute(
    "href",
    "https://open.spotify.com/track/unplayed",
  );
  expect(
    calls.filter(({ method }) => method === "ListItemHistory"),
  ).toHaveLength(0);
  await page.getByRole("button", { name: "Show full history" }).click();
  await expect(
    page.getByRole("link", { name: "Playback fixture" }),
  ).toBeVisible();
  expect(
    calls.filter(({ method }) => method === "ListItemHistory").at(-1),
  ).toMatchObject({ kind: "CATALOG_KIND_ALBUM", id: "album-fixture" });
});

test("expanded item history loads older plays on scroll", async ({ page }) => {
  await installStatisticsFixture(page);
  const playedAt = "2026-10-10T10:00:00Z";
  const before = { playedAt, listenId: "2" };
  const cursors: (typeof before | undefined)[] = [];
  await page.route("**/ListItemHistory", (route) => {
    const request = route.request().postDataJSON();
    cursors.push(request.before);
    const ids = request.before
      ? [1]
      : Array.from({ length: 40 }, (_, i) => 41 - i);
    return route.fulfill({
      json: {
        listens: ids.map((id) => ({
          id: String(id),
          trackId: "song-fixture",
          trackName: `Playback ${id}`,
          playedAt,
        })),
        next: request.before ? undefined : before,
      },
    });
  });
  await page.goto("/album/album-fixture?period=all");
  await page.getByRole("button", { name: "Show full history" }).click();
  const history = page.getByRole("region", { name: "Recent plays" });
  await expect(history.getByRole("listitem")).toHaveCount(40);
  expect(cursors).toStrictEqual([undefined]);
  await history.getByRole("link", { name: "Playback 2", exact: true }).focus();
  await expect(history.getByRole("listitem")).toHaveCount(41);
  expect(cursors).toStrictEqual([undefined, before]);
});

test("overview uses saved period and summary size unless the URL specifies a period", async ({
  page,
}) => {
  const calls = await installStatisticsFixture(page, {
    preferredPeriod: "week",
    topItems: 7,
  });
  await page.goto("/overview");
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await expect
    .poll(() => calls.find(({ method }) => method === "GetTop"))
    .toMatchObject({
      limit: 7,
      period: { start: expect.any(String), end: expect.any(String) },
    });
  const start = calls.length;
  await page.goto("/overview?period=all");
  await expect
    .poll(() =>
      calls
        .slice(start)
        .some(
          ({ method, limit, period }) =>
            method === "GetTop" && limit === 7 && !period,
        ),
    )
    .toBe(true);
});

test("item charts show weekday and hourly comparisons for both metrics", async ({
  page,
}) => {
  const calls = await installStatisticsFixture(page, { weekStartsOn: 0 });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/song/song-fixture?period=month&at=2026-10-10");
  const tabs = page.getByRole("tablist", { name: "Listening chart interval" });
  const months = tabs.getByRole("tab", { name: "Months" });
  const weekdays = tabs.getByRole("tab", { name: "Weekdays" });
  const hours = tabs.getByRole("tab", { name: "Hours" });
  const patternCalls = () =>
    calls.filter(({ method }) => method === "GetItemListeningPattern");
  await expect(months).toHaveAttribute("aria-selected", "true");
  await months.focus();
  await months.press("ArrowRight");
  await expect(weekdays).toBeFocused();
  expect(patternCalls()).toHaveLength(0);
  await weekdays.press("Enter");
  await expect(weekdays).toHaveAttribute("aria-selected", "true");
  await page.getByText("Chart data", { exact: true }).click();
  const table = page.getByRole("table");
  await expect(table.getByRole("row").nth(1)).toContainText("Sunday");
  await expect(
    table.getByRole("row", { name: "Monday 75% 30%" }),
  ).toBeVisible();
  expect(patternCalls()[0]).toMatchObject({
    kind: "CATALOG_KIND_TRACK",
    id: "song-fixture",
    period: { start: expect.any(String), end: expect.any(String) },
  });

  await page.getByRole("button", { name: "Time", exact: true }).click();
  await expect(
    table.getByRole("row", { name: "Monday 50% 10%" }),
  ).toBeVisible();
  await hours.click();
  await page.getByText("Chart data", { exact: true }).click();
  await expect(table.getByRole("row", { name: "23:00 50% 10%" })).toBeVisible();
  await expect(table.getByRole("row")).toHaveCount(25);
  expect(patternCalls()).toHaveLength(1);
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
});

test("shared listening patterns stay in the shared viewer scope", async ({
  page,
}) => {
  const calls = await installStatisticsFixture(page, {
    shares: new Map([["fixture-share", "Shared"]]),
  });
  await page.goto("/share/fixture-share/artist/artist-fixture?period=all");
  await page.getByRole("tab", { name: "Weekdays" }).click();
  await expect(
    page.getByRole("listitem").filter({ hasText: /^All listening$/ }),
  ).toBeVisible();
  expect(
    calls.find(({ method }) => method === "GetItemListeningPattern"),
  ).toMatchObject({
    id: "artist-fixture",
    shareToken: "fixture-share",
    cookie: undefined,
  });
  expect(calls.some(({ method }) => method === "GetSession")).toBe(false);
  await expect(
    page.getByRole("dialog", { name: "Refresh your Spotify authorization" }),
  ).toHaveCount(0);
});

test("the top loading bar shows only for slow foreground work", async ({
  page,
}) => {
  let hold: Promise<void> | undefined;
  await page.setViewportSize({ width: 1440, height: 900 });
  await installStatisticsFixture(page, {
    // Only the ranking for a period waits; all time has no bounds.
    waitForTop: ({ period }) => (period ? hold : undefined),
  });
  await page.goto("/top/songs?period=all");
  const songs = page.getByRole("region", { name: "Songs", exact: true });
  await expect(songs).toContainText("Fixture Song");
  await page.evaluate(() => {
    const seen = { count: 0 };
    Object.assign(window, { progressSeen: seen });
    new MutationObserver(() => {
      if (document.querySelector(".top-progress")) seen.count++;
    }).observe(document.body, { childList: true, subtree: true });
  });
  const progressSeen = () =>
    page.evaluate(
      () =>
        (window as unknown as { progressSeen: { count: number } }).progressSeen
          .count,
    );

  // A cached chart opens without the bar, even though it refetches.
  const charts = page.getByRole("navigation", { name: "Charts" });
  await charts.getByRole("link", { name: "Artists" }).click();
  await expect(
    page.getByRole("region", { name: "Artists", exact: true }),
  ).toContainText("Fixture Artist");
  await charts.getByRole("link", { name: "Songs" }).click();
  await expect(songs).toContainText("Fixture Song");
  await page.waitForTimeout(400);
  expect(await progressSeen()).toBe(0);

  let release!: () => void;
  hold = new Promise<void>((resolve) => {
    release = resolve;
  });
  try {
    await page
      .getByRole("button", { name: "Last 12 months", exact: true })
      .click();
    await expect(page.locator(".top-progress")).toBeAttached();
    await expect(page.locator(".top-progress")).toHaveAttribute(
      "aria-hidden",
      "true",
    );
    // The same view keeps its ranking, dimmed, until the new one arrives.
    await expect(songs.locator('[aria-busy="true"]')).toHaveCount(1);
    await expect(songs).toContainText("Fixture Song");
  } finally {
    release();
  }
  await expect(songs.locator('[aria-busy="true"]')).toHaveCount(0);
  await expect(page.locator(".top-progress")).toHaveCount(0);
});

for (const [layout, width] of [
  ["desktop", 1440],
  ["phone", 390],
] as const) {
  test(`period controls stay reachable while scrolling on ${layout}`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height: 700 });
    await installStatisticsFixture(page, { rankedCount: 120 });
    await page.goto("/top/songs?period=month&at=2026-10-01");
    const range = page.getByRole("button", { name: /^Choose dates: / });
    await expect(range).toBeVisible();
    // Phones keep the period buttons too, above the dates.
    const segments = page.getByRole("group", { name: "Period" });
    await expect(segments).toBeVisible();
    await expect(
      page.getByRole("region", { name: "Songs", exact: true }),
    ).toContainText("Fixture Song");
    await page.mouse.wheel(0, 1500);
    await expect(page.locator(".page-bar")).toHaveClass(/stuck/);
    for (const control of [segments, range]) {
      const box = (await control.boundingBox())!;
      expect(box.y).toBeGreaterThanOrEqual(0);
      expect(box.y + box.height).toBeLessThan(layout === "phone" ? 112 : 72);
    }
    const title = (await page
      .getByRole("heading", { name: "Top songs" })
      .boundingBox())!;
    // Phones keep only the controls; the title scrolls away.
    if (layout === "phone") expect(title.y + title.height).toBeLessThan(8);
    else expect(title.y).toBeGreaterThanOrEqual(0);
    await range.click();
    await expect(
      page.getByRole("dialog", { name: "Choose dates" }),
    ).toBeVisible();
    await page.keyboard.press("Escape");
    if (layout === "phone") {
      await segments
        .getByRole("button", { name: "Last 12 months", exact: true })
        .click();
      await expect(page).toHaveURL(/period=12m$/);
    }
  });
}

test("the cover tint holds while the next page loads and clears without a cover", async ({
  page,
}) => {
  let release!: () => void;
  const waitForArtists = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
  await installStatisticsFixture(page, {
    waitForTop: ({ kind, limit }) =>
      kind === "CATALOG_KIND_ARTIST" && limit === 50
        ? waitForArtists
        : undefined,
  });
  // Affinity compares without a cover, so its hero settles on the neutral
  // tint instead of briefly passing through it.
  await page.route("**/GetCollaborativeTop", (route) =>
    route.fulfill({ json: { items: [] } }),
  );
  const tint = () =>
    page.evaluate(() =>
      document.documentElement.style.getPropertyValue("--tint"),
    );
  await page.goto("/overview?period=all");
  await expect.poll(tint).toMatch(/^oklch\(0\.72 0\.(?!000)/);
  const cover = await tint();
  try {
    await page.getByRole("link", { name: "Artists", exact: true }).click();
    await expect(
      page.getByRole("heading", { name: "Top artists" }),
    ).toBeVisible();
    await page.waitForTimeout(100);
    expect(await tint()).toBe(cover);
  } finally {
    release();
  }
  await expect(
    page.getByRole("region", { name: "Artists", exact: true }),
  ).toContainText("Fixture Artist");
  await expect.poll(tint).toBe(cover);
  await page.getByRole("link", { name: "Affinity" }).click();
  await expect(page.getByRole("heading", { name: "Affinity" })).toBeVisible();
  await expect.poll(tint).toBe("oklch(0.72 0.000 0.0)");
});
