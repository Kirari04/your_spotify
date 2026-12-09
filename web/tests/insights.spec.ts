import { readFile } from "node:fs/promises";

import { expect, test, type Page } from "@playwright/test";

const total = { listens: "24", durationMs: "3600000" };
const artist = {
  id: "artist-insight",
  name: "Fixture Artist",
  imageUrl: "/fixture-insights.svg",
  total,
};
const track = {
  id: "s".repeat(22),
  name: "Fixture Song",
  subtitle: artist.name,
  imageUrl: artist.imageUrl,
  total,
};
const knownTrack = { ...track, id: "k".repeat(22), name: "Another Song" };
const album = { ...track, id: "album-insight", name: "Fixture Album" };
const day = { date: "2025-03-08", total };
const firstPlayedAt = "2025-03-08T10:00:00Z";
const overview = {
  total,
  days: [day],
  timezone: "Europe/Helsinki",
  distinctTracks: "13",
  distinctArtists: "5",
  distinctAlbums: "4",
  currentStreak: 1,
  longestStreak: 2,
  heatmap: [{ weekday: 6, hour: 21, total }],
};
const streak = { days: 2, startDate: "2025-03-07", endDate: "2025-03-08" };
const releaseYears = [{ year: 2005, total, topTrack: track }];
const taste = {
  explicitListens: "12",
  cleanListens: "12",
  freshListens: "1",
  nostalgicListens: "12",
  medianReleaseYear: 2005,
  musicalAge: 20,
  releaseYears,
  genres: [{ genre: "indie pop", total, artists: [artist] }],
  genreCoveredListens: "24",
  topArtists: [artist],
  lengthBucketListens: ["0", "2", "22", "0", "0"],
  releaseTypes: [{ releaseType: "album", listens: "24" }],
  steps: [
    { date: "2025-03-01", releaseYears, musicalAge: 20, artists: [artist] },
  ],
};
const discovery = {
  item: artist,
  firstPlayedAt,
  activeMonths: 3,
  laterListens: "11",
  firstTrack: track,
};
const discoveries = {
  listens: "24",
  newArtists: "4",
  newTracks: "12",
  newTracksByKnownArtists: "3",
  newTrackListens: "18",
  newArtistsRanked: [discovery],
  newArtistTracks: [{ item: track, firstPlayedAt }],
  knownArtistTracks: [{ item: knownTrack, firstPlayedAt }],
  earlyArtists: "2",
  stuckArtists: "1",
  fadedArtists: "1",
  stickingArtists: [discovery],
  keptArtists: [discovery],
  keptTracks: [{ item: track, firstPlayedAt }],
  steps: [{ date: "2025-03-01", listens: "24", newTrackListens: "18" }],
};
const phase = {
  item: track,
  kind: "LISTENING_PHASE_KIND_HOOK",
  startDate: "2025-03-08",
  weeks: 2,
  weeklyListens: ["8", "16"],
  listens: "24",
  keptAYearLater: false,
};
const habits = {
  overview,
  usual: overview,
  weekStartsOn: 6,
  longestStreak: streak,
  newTracks: "12",
  newArtists: "4",
  playsPerListenedHour: 24,
  usualPlaysPerListenedHour: 22,
  dayParts: [
    { part: "DAY_PART_EVENING", total, artists: [artist], tracks: [track] },
  ],
  variety: [
    {
      date: "2025-03-01",
      distinctTracks: "13",
      distinctArtists: "5",
      listens: "24",
    },
  ],
  hooks: {
    hooks: "2",
    comebacks: "1",
    clickedLate: "1",
    averageWeeks: 2.5,
    steps: [{ date: "2025-03-01", newFinds: "2", cameBack: "1" }],
  },
  sessions: [
    {
      summary: { start: firstPlayedAt, end: "2025-03-08T11:03:00Z", total },
      elapsedMs: "3780000",
      plays: [{ playedAt: firstPlayedAt, track, durationMs: "180000" }],
      playsTruncated: true,
    },
  ],
};

type Call = {
  method: string;
  trackIds?: string[];
  year?: number;
  limit?: number;
  step?: string;
  period?: { start: string; end: string };
};

async function installFixtures(
  page: Page,
  options: {
    empty?: boolean;
    rare?: boolean;
    loggedOut?: boolean;
    failTaste?: boolean;
    expire?: boolean;
    dense?: boolean;
  } = {},
) {
  const calls: Call[] = [];
  let failTaste = options.failTaste;
  const months = Array.from(
    { length: 24 },
    (_, i) =>
      `${2024 + Math.floor(i / 12)}-${String((i % 12) + 1).padStart(2, "0")}-01`,
  );
  await page.route("**/fixture-insights.svg", (route) =>
    route.fulfill({
      contentType: "image/svg+xml",
      body: '<svg xmlns="http://www.w3.org/2000/svg" width="112" height="112"><rect width="112" height="112" fill="#6a176e"/></svg>',
    }),
  );
  await page.route("**/api/**", (route) => {
    const method = new URL(route.request().url()).pathname.split("/").at(-1)!;
    const call: Call = { ...route.request().postDataJSON(), method };
    calls.push(call);
    switch (method) {
      case "GetSession":
        return route.fulfill({
          json: options.loggedOut
            ? {}
            : {
                user: {
                  id: "insight-owner",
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
      case "GetHabits":
        return route.fulfill({ json: options.empty ? {} : habits });
      case "GetTaste":
        if (failTaste) {
          failTaste = false;
          return route.fulfill({
            status: 500,
            json: { code: "internal", message: "Synthetic failure" },
          });
        }
        return route.fulfill({
          json: options.empty
            ? {}
            : options.dense
              ? {
                  trendStep: "INSIGHT_STEP_MONTH",
                  taste: {
                    ...taste,
                    steps: months.map((date) => ({ ...taste.steps[0], date })),
                  },
                }
              : { taste: options.rare ? { cleanListens: "24" } : taste },
        });
      case "GetDiscoveries":
        if (options.expire)
          return route.fulfill({
            status: 401,
            json: { code: "unauthenticated", message: "Expired" },
          });
        return route.fulfill({
          json: options.empty
            ? {}
            : {
                trendStep: options.dense ? "INSIGHT_STEP_MONTH" : undefined,
                discoveries: options.rare
                  ? { listens: "24" }
                  : options.dense
                    ? {
                        ...discoveries,
                        steps: months.map((date) => ({
                          ...discoveries.steps[0],
                          date,
                        })),
                      }
                    : discoveries,
                trackPhases: options.rare ? [] : [phase],
              },
        });
      case "GetRecap": {
        const year = call.year || 2025;
        if (year < 2023 || year > 2026) {
          return route.fulfill({
            status: 400,
            json: { code: "invalid_argument", message: "Outside history" },
          });
        }
        const base = {
          year,
          firstYear: 2023,
          currentYear: 2026,
          soFar: year === 2026,
        };
        if (year === 2023 || options.empty)
          return route.fulfill({ json: base });
        return route.fulfill({
          json: {
            ...base,
            period: {
              start: `${year - 1}-12-31T22:00:00Z`,
              end:
                year === 2026
                  ? "2026-03-20T08:00:00Z"
                  : `${year}-12-31T22:00:00Z`,
            },
            previousPeriod: { start: `${year - 2}-12-31T22:00:00Z` },
            current: overview,
            previous:
              year === 2024
                ? {}
                : {
                    ...overview,
                    total: { listens: "20", durationMs: "3000000" },
                  },
            ...(year === 2024 ? {} : { durationChangePercent: "20" }),
            goldenHour: 0,
            rhythm: {
              part: "DAY_PART_MORNING",
              sharePercent: 45,
              previousSharePercent: 30,
              compared: true,
            },
            tracks: [{ item: track, rank: 1, previousRank: 2 }],
            artists: [{ item: artist, rank: 1 }],
            droppedTracks: [{ item: knownTrack, previousRank: 3 }],
            albums: [album],
            months: [{ date: `${year}-03-01`, total }],
            discoveries: {
              ...discoveries,
              keptTracks: [
                ...discoveries.keptTracks,
                { item: knownTrack, firstPlayedAt },
              ],
            },
            trackPhases: [phase],
            taste,
            longestStreak: streak,
          },
        });
      }
      case "CreatePlaylist":
        return route.fulfill({
          json: { playlist: { id: "p".repeat(22), name: "Recap discoveries" } },
        });
      case "AddTracksToPlaylist":
        return route.fulfill({ json: { addedCount: call.trackIds?.length } });
      default:
        return route.fulfill({
          status: 404,
          json: { code: "not_found", message: "Unstubbed RPC" },
        });
    }
  });
  return calls;
}

test.use({ locale: "en-US", timezoneId: "Europe/Helsinki" });

test("habits shows calendars, weekly comparison and session drill-downs", async ({
  page,
}) => {
  const calls = await installFixtures(page);
  await page.emulateMedia({ colorScheme: "light" });
  await page.goto("/habits?period=year&at=2025-01-01");
  await expect(page.getByRole("heading", { name: "Habits" })).toBeVisible();
  await expect(page.locator("body")).toHaveClass(/light-vars/);
  await expect(
    page.getByRole("link", {
      name: "Mar 8, 2025 · 24 plays · 1h 0m",
      exact: true,
    }),
  ).toHaveAttribute("href", "/top/songs?period=day&at=2025-03-08");
  await page.getByLabel("Week view").selectOption("usual");
  await expect(page.getByText("Whole listening history")).toBeVisible();
  await page.getByRole("link", { name: "See all day-part rankings" }).click();
  await page.getByLabel("Part of day").selectOption("evening");
  await page.getByLabel("Rank by catalog").selectOption("tracks");
  await expect(
    page.getByRole("link", { name: /Fixture Song/ }),
  ).toHaveAttribute("href", new RegExp(`/song/${track.id}\\?period=year`));
  expect(
    calls.some(({ method, limit }) => method === "GetHabits" && limit === 500),
  ).toBe(true);
  await page.goto(
    "/habits/sessions?period=custom&from=2025-03-08&to=2025-03-08",
  );
  await page
    .locator("summary")
    .filter({ hasText: "Mar 8, 2025" })
    .press("Enter");
  await expect(page.getByText("This preview shows 1 play.")).toBeVisible();
  await expect(page.getByRole("link", { name: "Fixture Song" })).toBeVisible();
  expect(
    calls.filter(({ method }) => method === "GetHabits").at(-1),
  ).toMatchObject({
    limit: 50,
    step: "INSIGHT_STEP_DAY",
    period: { start: "2025-03-07T21:59:59.999Z", end: "2025-03-08T22:00:00Z" },
  });
});

test("taste shows linked metadata, accessible charts and retry", async ({
  page,
}) => {
  await installFixtures(page, { failTaste: true });
  await page.goto("/taste?period=all");
  await expect(page.getByRole("alert")).toContainText(
    "Could not load listening taste.",
  );
  await page.getByRole("button", { name: "Try again" }).click();
  await expect(page.getByText("20 years", { exact: true })).toBeVisible();
  await expect(
    page
      .getByRole("region", { name: "Genres", exact: true })
      .getByRole("link", { name: "Fixture Artist" }),
  ).toHaveAttribute("href", "/artist/artist-insight?period=all");
  const section = page.getByRole("region", { name: "Musical age over time" });
  await expect(section.locator(".insight-y-axis span")).toHaveText([
    "20",
    "15",
    "10",
    "5",
    "0",
  ]);
  await section.getByText("Chart data", { exact: true }).focus();
  await page.keyboard.press("Enter");
  await expect(
    section.getByRole("table").getByRole("cell", { name: "20" }),
  ).toBeVisible();
  await page.goto("/taste/release-years?period=all");
  await expect(
    page.getByRole("link", { name: "Fixture Song" }),
  ).toHaveAttribute("href", `/song/${track.id}?period=all`);
});

test("discoveries honors legacy list tabs and exposes phase data", async ({
  page,
}) => {
  await installFixtures(page);
  await page.goto("/discoveries/new-songs?tab=known&period=all");
  await expect(page.getByLabel("New songs by")).toHaveValue("known");
  await expect(page.getByRole("link", { name: /Another Song/ })).toBeVisible();
  await page.getByLabel("New songs by").selectOption("new");
  await expect(page.getByRole("link", { name: /Fixture Song/ })).toBeVisible();
  await page.goto("/discoveries/hooked?period=all");
  await page.getByText("Weekly plays for Fixture Song").click();
  await page.getByText("Chart data", { exact: true }).click();
  await expect(page.getByRole("row", { name: "Week 2 16" })).toBeVisible();
  await page.getByLabel("Hooked catalog").selectOption("artists");
  await expect(
    page.getByText("No artists reached a listening phase in this period."),
  ).toBeVisible();
  await page.goto("/discoveries?period=all");
  await expect(
    page.getByRole("link", { name: "Your top discovery" }),
  ).toHaveAttribute("href", "/artist/artist-insight?period=all");
  await expect(
    page.getByText(/First heard Mar 8, 2025 with Fixture Song/).first(),
  ).toBeVisible();
  const exploration = page.getByRole("region", { name: "Exploring over time" });
  await expect(exploration.locator(".insight-y-axis span")).toHaveText([
    "100%",
    "75%",
    "50%",
    "25%",
    "0%",
  ]);
});

test("the Recap best discoveries song list creates a playlist in ranking order", async ({
  page,
}) => {
  const calls = await installFixtures(page);
  await page.goto("/recap/discoveries?year=2025&tab=songs");
  await expect(page.getByRole("link", { name: /Fixture Song/ })).toBeVisible();
  await expect(page.getByRole("link", { name: /Another Song/ })).toBeVisible();
  const playlist = page.getByRole("button", {
    name: "Create playlist from best discoveries",
  });
  await playlist.press("Enter");
  const dialog = page.getByRole("dialog", { name: "Create playlist" });
  await expect(dialog.getByLabel("Number of top songs")).toHaveValue("2");
  await dialog.getByLabel("Playlist name").fill("Recap discoveries");
  await dialog
    .getByRole("button", { name: "Create playlist and add tracks" })
    .click();
  await expect(dialog.getByRole("status")).toHaveText(
    "Added 2 tracks to Recap discoveries.",
  );
  expect(
    calls.find(({ method }) => method === "AddTracksToPlaylist")?.trackIds,
  ).toStrictEqual([track.id, knownTrack.id]);
  await page.keyboard.press("Escape");
  await page.getByLabel("Best discoveries catalog").selectOption("artists");
  await expect(playlist).toHaveCount(0);
});

test("downloads the annual recap as a portrait PNG from the letter", async ({
  page,
}) => {
  await installFixtures(page);
  await page.addInitScript(() => {
    Object.defineProperty(navigator, "canShare", { value: () => false });
  });
  await page.goto("/recap?year=2025");
  const download = page.waitForEvent("download");
  const letter = page.getByRole("region", { name: "Your Recap 2025" });
  await expect(
    letter.getByRole("button", { name: "Copy recap text" }),
  ).toBeVisible();
  await letter.getByRole("button", { name: "Share recap image" }).click();
  const result = await download;
  expect(result.suggestedFilename()).toBe("your-spotify-2025.png");
  const path = await result.path();
  expect(path).not.toBeNull();
  const image = await readFile(path!);
  expect(image.subarray(0, 8).toString("hex")).toBe("89504e470d0a1a0a");
  expect([image.readUInt32BE(16), image.readUInt32BE(20)]).toStrictEqual([
    1080, 1920,
  ]);
});

test("recap year selection, annual comparisons and rankings wrap on mobile", async ({
  page,
}) => {
  const calls = await installFixtures(page);
  await page.setViewportSize({ width: 375, height: 812 });
  await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
  await page.goto("/recap");
  await expect(page.locator("body")).toHaveClass(/dark-vars/);
  await expect(
    page.getByRole("heading", { name: "Recap 2025", exact: true }),
  ).toBeVisible();
  await expect(page.getByText("00:00", { exact: true })).toBeVisible();
  await expect(
    page.getByRole("link", { name: "See all songs", exact: true }),
  ).toHaveAttribute(
    "href",
    "/top/songs?period=custom&from=2025-01-01&to=2025-12-31",
  );
  const hours = page.getByRole("region", { name: "Hours per month" });
  await expect(
    hours.getByRole("group", { name: "Listening timeline" }).locator("svg"),
  ).toBeVisible();
  await expect(hours.getByRole("row", { name: /Mar 2025 24 1h/ })).toHaveCount(
    1,
  );
  expect(
    await page.locator("body").evaluate((body) => body.scrollWidth),
  ).toBeLessThanOrEqual(375);
  await page.getByRole("link", { name: "See all songs changes" }).click();
  await expect(page.getByLabel("Rank changes catalog")).toHaveValue("songs");
  await expect(page.getByText(/#1 this year · #2 in 2024/)).toBeVisible();
  await page.getByText("Dropped out of the rankings").click();
  await expect(
    page.getByRole("link", { name: /Another Song/ }),
  ).toHaveAttribute("href", new RegExp(`/song/${knownTrack.id}`));
  await page.getByRole("link", { name: "Back to Recap 2025" }).click();
  await page.getByRole("button", { name: /^Choose year/ }).click();
  await page.getByRole("menuitemradio", { name: "2023" }).click();
  await expect(
    page.getByRole("heading", { name: "No plays in 2023" }),
  ).toBeVisible();
  await page.getByRole("button", { name: /^Choose year/ }).click();
  await page.getByRole("menuitemradio", { name: "2026" }).click();
  await expect(page.getByText("Your top artist of 2026 so far")).toBeVisible();
  await expect(
    page.getByText(/vs the same period in 2025/).first(),
  ).toBeVisible();
  expect(
    calls.some(
      ({ method, year, limit }) =>
        method === "GetRecap" && year === 2025 && limit === 500,
    ),
  ).toBe(true);
  await page.goto("/recap?year=2022");
  await expect(page.getByRole("alert")).toContainText(
    "2022 is outside your listening history.",
  );
  await page.getByRole("button", { name: "Show latest recap" }).click();
  await expect(
    page.getByRole("heading", { name: "Recap 2025", exact: true }),
  ).toBeVisible();
});

test("dense trend labels stay inside the plot and use the returned granularity", async ({
  page,
}) => {
  await installFixtures(page, { dense: true });
  for (const [path, title] of [
    ["/discoveries", "Exploring over time"],
    ["/taste", "Release decades over time"],
  ] as const) {
    await page.goto(path);
    const plot = page
      .getByRole("region", { name: title })
      .locator(".insight-plot");
    const dates = plot.locator(".insight-x-axis");
    for (const width of [1440, 1000, 390]) {
      await page.setViewportSize({ width, height: 900 });
      await expect(dates.last()).toHaveText("Dec 2025");
      const fits = await plot.evaluate((element) => {
        const { left, right } = element.getBoundingClientRect();
        return Array.from(element.querySelectorAll(".insight-x-axis")).every(
          (label) => {
            if (!label.getClientRects().length) return true;
            const box = label.getBoundingClientRect();
            return box.left >= left - 1 && box.right <= right + 1;
          },
        );
      });
      expect(fits).toBe(true);
    }
  }
});

test("sparse and empty histories keep clear page-specific states", async ({
  page,
}) => {
  await installFixtures(page, { rare: true });
  await page.goto("/taste?period=all");
  await expect(
    page.getByText("No genre tags are available for these plays."),
  ).toBeVisible();
  await expect(
    page.getByRole("region", { name: "Most played release years" }),
  ).toContainText("Release years are unavailable");
  await page.goto("/discoveries?period=all");
  await expect(
    page.getByText("You heard no new artists in this period."),
  ).toBeVisible();
  await expect(
    page.getByText("No artists returned after a long break in this period."),
  ).toBeVisible();
  await page.goto("/recap?year=2024");
  await expect(
    page.getByText("No plays in the comparison period in 2023."),
  ).toBeVisible();
  await page.goto("/recap?year=2023");
  await expect(
    page.getByRole("heading", { name: "No plays in 2023" }),
  ).toBeVisible();
});

test("private insight routes wait for a session and expire it on 401", async ({
  page,
}) => {
  const calls = await installFixtures(page, { loggedOut: true });
  await page.goto("/habits");
  await expect(page).toHaveURL(/\/login$/);
  expect(calls.some(({ method }) => method === "GetHabits")).toBe(false);
  await page.unroute("**/api/**");
  await installFixtures(page, { expire: true });
  await page.goto("/discoveries");
  await expect(page).toHaveURL(/\/login$/);
  await expect(page.getByRole("heading", { name: "Discoveries" })).toHaveCount(
    0,
  );
});
