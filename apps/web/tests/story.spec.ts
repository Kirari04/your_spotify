import { create, fromJson, toJson } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { expect, test, type Page } from "@playwright/test";

import {
  SessionUserSchema,
  GetSessionResponseSchema,
} from "../src/gen/yourspotify/v1/app_pb";
import {
  GetOnThisDayResponseSchema,
  GetStoryRequestSchema,
  GetStoryResponseSchema,
  ListeningPhaseKind,
  type GetStoryRequest,
} from "../src/gen/yourspotify/v1/insights_pb";
import {
  GetTopRequestSchema,
  GetTopResponseSchema,
  ListeningTotalSchema,
  RankedItemSchema,
  type GetTopRequest,
} from "../src/gen/yourspotify/v1/statistics_pb";

const artist = create(RankedItemSchema, {
  id: "river",
  name: "River Glass",
  imageUrl: "/story-cover.svg",
});
const track = create(RankedItemSchema, {
  id: "l".repeat(22),
  name: "Lanterns",
  subtitle: artist.name,
  imageUrl: "/story-cover.svg",
  total: { listens: 48n },
});
const quietTrack = create(RankedItemSchema, {
  ...track,
  id: "s".repeat(22),
  name: "Still Water",
});
const era = {
  firstMonth: "2023-12",
  lastMonth: "2024-02",
  listens: 240n,
  totalListens: 1000n,
};
const hook = {
  item: track,
  kind: ListeningPhaseKind.HOOK,
  startDate: "2024-10-25",
  weeks: 6,
  listens: 30n,
  knownDays: 98,
  ongoing: true,
};

const forgotten = {
  item: track,
  lastPlayedAt: timestampFromDate(new Date("2024-11-30T23:30:00Z")),
  peakMonth: "2024-01",
  peakListens: 20n,
};

async function installFixtures(
  page: Page,
  options: {
    empty?: boolean;
    failOnce?: boolean;
    signedOut?: boolean;
    expire?: boolean;
    waitForStory?: (request: GetStoryRequest) => Promise<void> | undefined;
  } = {},
) {
  const calls: {
    story: GetStoryRequest[];
    anniversaries: number;
    top: GetTopRequest[];
  } = { story: [], anniversaries: 0, top: [] };
  let failOnce = options.failOnce;
  await page.route("**/story-cover.svg", (route) =>
    route.fulfill({
      contentType: "image/svg+xml",
      body: '<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"><rect width="64" height="64" fill="#6a176e"/></svg>',
    }),
  );
  await page.route("**/api/yourspotify.v1.*/**", async (route) => {
    const method = new URL(route.request().url()).pathname.split("/").at(-1);
    switch (method) {
      case "GetSession":
        return route.fulfill({
          json: toJson(
            GetSessionResponseSchema,
            create(GetSessionResponseSchema, {
              user: options.signedOut
                ? undefined
                : create(SessionUserSchema, {
                    id: "story-fixture",
                    displayName: "Fixture Listener",
                    timezone: "Europe/Helsinki",
                    dateFormat: "en-US",
                  }),
            }),
          ),
        });
      case "GetStory": {
        const request = fromJson(
          GetStoryRequestSchema,
          route.request().postDataJSON(),
        );
        calls.story.push(request);
        await options.waitForStory?.(request);
        const item = request.forgottenDays === 182 ? track : quietTrack;
        return route.fulfill({
          json: toJson(
            GetStoryResponseSchema,
            create(
              GetStoryResponseSchema,
              options.empty
                ? {}
                : {
                    firstMonth: "2021-10",
                    lastMonth: "2024-10",
                    timezone: "Europe/Helsinki",
                    artistEras: [{ era, artist, topTrack: track }],
                    genreEras: [{ era, genre: "Synthpop", artists: [artist] }],
                    forgottenTracks: Array.from(
                      { length: Math.min(12, request.limit) },
                      (_, index) => ({
                        ...forgotten,
                        item: index
                          ? {
                              id: `still-${index}`,
                              name: `Quiet Song ${index + 1}`,
                            }
                          : item,
                      }),
                    ),
                    forgottenArtists: [{ ...forgotten, item: artist }],
                    loyalTracks: [
                      {
                        item: track,
                        activeMonths: 15,
                        firstMonth: "2021-10",
                        years: [{ date: "2023-01-01", total: { listens: 9n } }],
                      },
                    ],
                    hookYears: [{ year: 2024, hooks: [hook] }],
                    hooks: [hook, { ...hook, item: quietTrack }],
                  },
            ),
          ),
        });
      }
      case "GetOnThisDay":
        calls.anniversaries++;
        if (options.expire) {
          return route.fulfill({
            status: 401,
            json: { code: "unauthenticated", message: "Session expired" },
          });
        }
        if (failOnce) {
          failOnce = false;
          return route.fulfill({
            status: 500,
            json: { code: "internal", message: "Fixture error" },
          });
        }
        return route.fulfill({
          json: toJson(
            GetOnThisDayResponseSchema,
            create(GetOnThisDayResponseSchema, {
              date: "2026-10-27",
              timezone: "Europe/Helsinki",
              anniversaries: options.empty
                ? []
                : [
                    {
                      date: "2023-10-27",
                      listens: 1n,
                      favoriteTrack: {
                        ...quietTrack,
                        total: create(ListeningTotalSchema, { listens: 1n }),
                      },
                    },
                    {
                      date: "2024-10-27",
                      listens: 12n,
                      favoriteTrack: {
                        ...track,
                        total: create(ListeningTotalSchema, { listens: 4n }),
                      },
                    },
                  ],
            }),
          ),
        });
      case "GetTop":
        calls.top.push(
          fromJson(GetTopRequestSchema, route.request().postDataJSON()),
        );
        return route.fulfill({
          json: toJson(
            GetTopResponseSchema,
            create(GetTopResponseSchema, { items: [track] }),
          ),
        });
      default:
        return route.fulfill({ status: 404 });
    }
  });
  return calls;
}

test.use({ locale: "en-US", timezoneId: "America/Los_Angeles" });

test("Story links eras and renders yearly phases, favorite notes and full rankings", async ({
  page,
}) => {
  await page.emulateMedia({ colorScheme: "light" });
  const calls = await installFixtures(page);
  await page.goto("/story");
  await expect(
    page.getByRole("heading", { name: "Your story", exact: true }),
  ).toBeVisible();
  await expect(
    page.locator("header.page-hero").getByRole("link", { name: artist.name }),
  ).toHaveAttribute("href", "/artist/river");
  await expect(
    page.getByText("24% of your listening", { exact: false }).first(),
  ).toBeVisible();
  await expect(
    page
      .getByRole("region", { name: "Artist eras" })
      .getByRole("link", { name: "Dec 2023 – Feb 2024" }),
  ).toHaveAttribute(
    "href",
    "/top/artists?period=custom&from=2023-12-01&to=2024-02-29&metric=listens",
  );
  await expect(
    page.getByRole("region", { name: "Genre eras" }).getByText("Synthpop"),
  ).toBeVisible();
  await expect(
    page
      .getByRole("region", { name: "Your hooks over the years" })
      .getByText("Hooked in Oct 2024 · clicked after 3 months · 30 plays"),
  ).toBeVisible();
  await expect(page.getByText("6 weeks so far")).toBeVisible();
  await expect(page.getByRole("img", { name: /2023: 9 plays/ })).toBeVisible();
  await expect(page.getByText(/last heard Dec 1, 2024/).first()).toBeVisible();

  const windows = page.getByRole("navigation", {
    name: "Time since last play",
  });
  await expect(windows.getByRole("link", { name: "6 months" })).toHaveAttribute(
    "aria-current",
    "true",
  );
  await expect(
    windows.getByRole("link", { name: "1 year" }),
  ).not.toHaveAttribute("aria-current", "true");
  await windows.getByRole("link", { name: "1 year" }).press("Enter");
  await expect(
    page
      .getByRole("region", { name: "Songs", exact: true })
      .getByRole("link", { name: /Still Water/ }),
  ).toBeVisible();
  expect(
    calls.story.map(({ forgottenDays, limit }) => [forgottenDays, limit]),
  ).toStrictEqual([
    [182, 11],
    [365, 11],
  ]);
  await page.getByRole("link", { name: "See all forgotten songs" }).click();
  await expect(page.getByRole("link", { name: /Quiet Song 12/ })).toBeVisible();
  expect(calls.story.at(-1)?.limit).toBe(100);
  await page.getByRole("link", { name: "← Your story" }).click();
  await expect(page.getByRole("region", { name: "Artist eras" })).toBeVisible();
  expect(calls.story).toHaveLength(3);
});

test("Story fits the first and last era years on mobile and saves hooks from the full list", async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await installFixtures(page);
  await page.goto("/story");

  const timeline = page.locator(".era-scroll");
  const years = timeline.locator(".era-years span");
  await expect(years).toHaveText(["2021", "2022", "2023", "2024"]);
  const { x, width } = (await timeline.boundingBox())!;
  for (const year of [years.first(), years.last()]) {
    const text = await year.evaluate((element) => {
      const range = document.createRange();
      range.selectNodeContents(element);
      const { left, right } = range.getBoundingClientRect();
      return { left, right };
    });
    expect(text.left).toBeGreaterThanOrEqual(x);
    expect(text.right).toBeLessThanOrEqual(x + width);
  }

  const playlist = page.getByRole("button", {
    name: "Create playlist from your hooks",
  });
  await expect(playlist).toHaveCount(0);
  await page.getByRole("link", { name: "See all hooks" }).click();
  await expect(page.getByRole("link", { name: quietTrack.name })).toBeVisible();
  await playlist.press("Enter");
  await expect(
    page.getByRole("dialog").getByLabel("Number of top songs"),
  ).toHaveValue("2");
});

test("anniversaries use the server's local date and open the correct DST day", async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.emulateMedia({ colorScheme: "dark" });
  const calls = await installFixtures(page);
  await page.goto("/on-this-day");
  await expect(page.locator("body")).toHaveClass(/dark-vars/);
  const years = page.getByRole("region", {
    name: "October 27 in earlier years",
  });
  await expect(years.getByRole("listitem").first()).toContainText(
    "2 years ago",
  );
  await expect(years.getByRole("listitem").first()).toContainText(
    "played 4 times · 12 plays that day",
  );
  await expect(years.getByText("the only play that day")).toBeVisible();
  await expect
    .poll(() => page.evaluate(() => document.documentElement.scrollWidth))
    .toBeLessThanOrEqual(390);
  await years
    .getByRole("link", { name: "Sunday, October 27, 2024", exact: true })
    .click();
  await expect(page).toHaveURL(
    /\/top\/songs\?period=custom&from=2024-10-27&to=2024-10-27&metric=listens/,
  );
  await expect
    .poll(() => calls.top.at(-1)?.period?.start)
    .toStrictEqual(timestampFromDate(new Date("2024-10-26T20:59:59.999Z")));
  expect(calls.top.at(-1)?.period?.end).toStrictEqual(
    timestampFromDate(new Date("2024-10-27T22:00:00Z")),
  );
});

test("anniversaries retry after an error and announce a dated empty state", async ({
  page,
}) => {
  await installFixtures(page, { empty: true, failOnce: true });
  await page.goto("/on-this-day");
  await expect(page.getByRole("alert")).toContainText(
    "Could not load listening anniversaries.",
  );
  await page.getByRole("button", { name: "Try again" }).click();
  await expect(
    page.getByText("Nothing played on October 27 in earlier years"),
  ).toBeVisible();
});

test("private insight routes wait for a session, and an expired request returns to login", async ({
  page,
  context,
}) => {
  const calls = await installFixtures(page, { signedOut: true });
  await page.goto("/story");
  await expect(
    page.getByRole("link", { name: "Log in with Spotify" }),
  ).toBeVisible();
  expect(calls.story).toHaveLength(0);
  const expired = await context.newPage();
  const expiredCalls = await installFixtures(expired, { expire: true });
  await expired.goto("/on-this-day");
  await expect(
    expired.getByRole("link", { name: "Log in with Spotify" }),
  ).toBeVisible();
  expect(expiredCalls.anniversaries).toBe(1);
});

test("changing the quiet window cancels an obsolete Story request on mobile", async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  let release = () => {};
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  const calls = await installFixtures(page, {
    waitForStory: ({ forgottenDays }) =>
      forgottenDays === 365 ? wait : undefined,
  });
  await page.goto("/story");
  const windows = page.getByRole("navigation", {
    name: "Time since last play",
  });
  try {
    await windows.getByRole("link", { name: "1 year" }).click();
    await expect.poll(() => calls.story.at(-1)?.forgottenDays).toBe(365);
    const aborted = page.waitForEvent("requestfailed", {
      predicate: (request) =>
        request.url().endsWith("/GetStory") &&
        request.postDataJSON().forgottenDays === 365,
    });
    await windows.getByRole("link", { name: "3 months" }).click();
    await aborted;
    await expect.poll(() => calls.story.at(-1)?.forgottenDays).toBe(91);
    await expect(
      page
        .getByRole("region", { name: "Songs", exact: true })
        .getByRole("link", { name: /Still Water/ }),
    ).toBeVisible();
    await expect
      .poll(() => page.evaluate(() => document.documentElement.scrollWidth))
      .toBeLessThanOrEqual(390);
  } finally {
    release();
  }
});
