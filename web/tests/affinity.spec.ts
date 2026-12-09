import { expect, test, type Page } from "@playwright/test";

type Collaborator = { id: string; displayName: string; imageUrl?: string };

type TopCall = {
  kind: string;
  userIds: string[];
  useMinimum?: boolean;
  period?: { start?: string; end?: string };
};

const everyone: Collaborator[] = [
  { id: "2", displayName: "Alex", imageUrl: "https://avatars.test/alex.svg" },
  { id: "3", displayName: "Sam" },
  { id: "4", displayName: "Robin Fischer" },
];

const names = {
  CATALOG_KIND_TRACK: ["Midnight City", "Dreams", "Holocene"],
  CATALOG_KIND_ARTIST: ["M83", "Fleetwood Mac", "Bon Iver"],
  CATALOG_KIND_ALBUM: ["Hurry Up, We're Dreaming", "Rumours", "Bon Iver"],
} as Record<string, string[]>;

async function installAffinity(
  page: Page,
  options: {
    people?: Collaborator[];
    overlap?: boolean;
    denied?: boolean;
    /** Holds GetCollaborativeTop answers until it resolves. */
    hold?: () => Promise<void>;
  } = {},
) {
  const calls: TopCall[] = [];
  await page.route("https://avatars.test/**", (route) =>
    route.fulfill({
      contentType: "image/svg+xml",
      body: '<svg xmlns="http://www.w3.org/2000/svg" width="32" height="32"><rect width="32" height="32" fill="#7a5c3c"/></svg>',
    }),
  );
  await page.route("**/affinity-cover.svg", (route) =>
    route.fulfill({
      contentType: "image/svg+xml",
      body: '<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"><rect width="64" height="64" fill="#6a176e"/></svg>',
    }),
  );
  await page.route("**/api/yourspotify.v1.*/**", async (route) => {
    const method = new URL(route.request().url()).pathname.split("/").at(-1)!;
    switch (method) {
      case "GetSession":
        return route.fulfill({
          json: {
            user: {
              id: "1",
              displayName: "Jamie",
              timezone: "Europe/Helsinki",
              dateFormat: "en-US",
            },
          },
        });
      case "GetPreferences":
        return route.fulfill({ json: { preferences: { metric: "number" } } });
      case "ListCollaborators":
        if (options.denied) {
          return route.fulfill({
            status: 403,
            json: {
              code: "permission_denied",
              message: "affinity is disabled",
            },
          });
        }
        return route.fulfill({
          json: { collaborators: options.people ?? everyone },
        });
      case "GetCollaborativeTop": {
        const call = route.request().postDataJSON() as TopCall;
        calls.push(call);
        await options.hold?.();
        const overlap = options.overlap ?? true;
        const items = names[call.kind].map((name, index) => ({
          // Song IDs look like Spotify's, so their artwork plays.
          id: `${call.kind.slice(13, 18).toLowerCase()}${index}`.padEnd(
            22,
            "x",
          ),
          name,
          subtitle: call.kind === "CATALOG_KIND_ARTIST" ? "" : "Some Artist",
          imageUrl: "/affinity-cover.svg",
          total: { listens: String(60 - index * 10), durationMs: "3600000" },
          score: overlap ? 0.3 - index * 0.1 : 0,
          listeners: call.userIds.map((userId, at) => ({
            userId,
            listens: String(overlap || at === 0 ? 30 - index * 5 - at * 4 : 0),
            share: overlap || at === 0 ? 0.3 - index * 0.05 - at * 0.04 : 0,
          })),
        }));
        return route.fulfill({
          json: { items, sharedCount: overlap ? "42" : "0" },
        });
      }
      default:
        return route.fulfill({ json: {} });
    }
  });
  return calls;
}

function chip(page: Page, name: string) {
  return page.getByRole("button", { name, exact: true });
}

const results = (page: Page) =>
  page.getByRole("region", { name: /^(Shared|Blended) / });

test.use({ locale: "en-US", timezoneId: "Europe/Helsinki" });

test("people are picked with the mouse and keyboard and results follow", async ({
  page,
}) => {
  const calls = await installAffinity(page);
  await page.goto("/collaborative/affinity?period=30d");
  await expect(
    page.getByRole("heading", { name: "Who do you want to compare with?" }),
  ).toBeVisible();
  await expect(page.getByText("You", { exact: true })).toBeVisible();
  // Nothing is asked for until someone is picked.
  expect(calls).toHaveLength(0);

  await chip(page, "Alex").click();
  await expect(chip(page, "Alex")).toHaveAttribute("aria-pressed", "true");
  // Arrow keys move between people and Space picks.
  await page.keyboard.press("ArrowRight");
  await expect(chip(page, "Sam")).toBeFocused();
  await page.keyboard.press("Space");
  await expect(chip(page, "Sam")).toHaveAttribute("aria-pressed", "true");
  await expect(page).toHaveURL(/\/collaborative\/affinity\?.*ids=2(%2C|,)3/);

  await expect(
    page.getByText("You, Alex, and Sam share 42 songs in the last 30 days."),
  ).toBeVisible();
  await expect(
    results(page).getByRole("link", {
      name: /Midnight City.*You: 30 plays.*Alex: 26 plays.*Sam: 22 plays/,
    }),
  ).toBeVisible();
  await expect(
    page.getByRole("link", { name: "The song you share most" }),
  ).toBeVisible();
  // Both picks within the wait make one request.
  expect(calls).toHaveLength(1);
  expect(calls[0]).toMatchObject({
    kind: "CATALOG_KIND_TRACK",
    userIds: ["1", "2", "3"],
    useMinimum: true,
  });

  // Enter takes Sam out again.
  await page.keyboard.press("Enter");
  await expect(chip(page, "Sam")).toHaveAttribute("aria-pressed", "false");
  await expect.poll(() => calls.length).toBe(2);
  expect(calls[1].userIds).toStrictEqual(["1", "2"]);
});

test("option and period changes update the results once, keeping the old ones meanwhile", async ({
  page,
}) => {
  let release = () => {};
  let held = false;
  const calls = await installAffinity(page, {
    hold: () =>
      held
        ? new Promise<void>((resolve) => {
            release = resolve;
          })
        : Promise.resolve(),
  });
  await page.goto("/collaborative/affinity?period=30d&ids=2");
  const section = results(page);
  await expect(
    section.getByRole("link", { name: /Midnight City/ }),
  ).toBeVisible();
  expect(calls).toHaveLength(1);

  held = true;
  await page.getByRole("radio", { name: "Artists" }).click();
  await page.getByRole("radio", { name: "Blended" }).click();
  await expect(page).toHaveURL(
    /\/collaborative\/top\/artists\/average\?.*ids=2/,
  );
  await expect(page.getByRole("radio", { name: "Blended" })).toHaveAttribute(
    "aria-checked",
    "true",
  );
  await expect(
    page.getByText("Everyone’s shares are averaged", { exact: false }),
  ).toBeVisible();
  // The previous songs stay, marked as busy, while the new answer loads.
  await expect.poll(() => calls.length).toBe(2);
  await expect(
    section.getByRole("link", { name: /Midnight City/ }),
  ).toBeVisible();
  await expect(section.locator("[aria-busy=true]")).toHaveCount(1);
  release();
  await expect(section.getByRole("link", { name: /^M83/ })).toBeVisible();
  await expect(
    page.getByRole("heading", { name: "Blended artists" }),
  ).toBeVisible();
  expect(calls[1]).toMatchObject({
    kind: "CATALOG_KIND_ARTIST",
    userIds: ["1", "2"],
  });
  expect(calls[1].useMinimum).toBeFalsy();

  held = false;
  await page.getByRole("button", { name: "Last 7 days", exact: true }).click();
  await expect(page).toHaveURL(/period=7d/);
  await expect.poll(() => calls.length).toBe(3);
  expect(calls[2].kind).toBe("CATALOG_KIND_ARTIST");
  expect(Date.parse(calls[2].period!.start!)).toBeGreaterThan(
    Date.parse(calls[1].period!.start!),
  );
  await expect(
    page.getByText("You and Alex share 42 artists in the last 7 days."),
  ).toBeVisible();
  await page.waitForTimeout(500);
  expect(calls).toHaveLength(3);
});

test("a comparison survives reloads and back and forward", async ({ page }) => {
  const calls = await installAffinity(page);
  await page.goto("/collaborative/top/albums/average?period=12m&ids=3");
  await expect(page.getByRole("radio", { name: "Albums" })).toHaveAttribute(
    "aria-checked",
    "true",
  );
  await expect(page.getByRole("radio", { name: "Blended" })).toHaveAttribute(
    "aria-checked",
    "true",
  );
  await expect(chip(page, "Sam")).toHaveAttribute("aria-pressed", "true");
  await expect(chip(page, "Alex")).toHaveAttribute("aria-pressed", "false");
  await expect(
    page.getByRole("button", { name: "Last 12 months", exact: true }),
  ).toHaveAttribute("aria-pressed", "true");
  await expect(
    results(page).getByRole("link", { name: /^Rumours/ }),
  ).toBeVisible();
  expect(calls.at(-1)).toMatchObject({
    kind: "CATALOG_KIND_ALBUM",
    userIds: ["1", "3"],
  });

  await page.reload();
  await expect(chip(page, "Sam")).toHaveAttribute("aria-pressed", "true");
  await expect(
    results(page).getByRole("link", { name: /^Rumours/ }),
  ).toBeVisible();

  await chip(page, "Alex").click();
  await expect(page).toHaveURL(/ids=2(%2C|,)3/);
  await page.getByRole("radio", { name: "Songs" }).click();
  await expect(page).toHaveURL(/\/collaborative\/top\/songs\/average/);
  await page.goBack();
  await expect(page.getByRole("radio", { name: "Albums" })).toHaveAttribute(
    "aria-checked",
    "true",
  );
  await page.goBack();
  await expect(chip(page, "Alex")).toHaveAttribute("aria-pressed", "false");
  await expect(page).toHaveURL(/ids=3$/);
  await page.goForward();
  await expect(chip(page, "Alex")).toHaveAttribute("aria-pressed", "true");
  await expect(
    page.getByText("You, Alex, and Sam share 42 albums in the last 12 months."),
  ).toBeVisible();
});

test("nobody picked shows a prompt, and a lone other person is picked for you", async ({
  page,
}) => {
  let calls = await installAffinity(page);
  await page.goto("/collaborative/affinity?period=30d&ids=2");
  await expect(results(page)).toBeVisible();
  await chip(page, "Alex").click();
  await expect(
    page.getByRole("heading", { name: "Who do you want to compare with?" }),
  ).toBeVisible();
  await expect(results(page)).toHaveCount(0);
  await expect(page).toHaveURL(/\/collaborative\/affinity\?period=30d$/);
  await page.waitForTimeout(500);
  expect(calls).toHaveLength(1);

  await page.unrouteAll({ behavior: "ignoreErrors" });
  calls = await installAffinity(page, { people: [everyone[1]] });
  await page.goto("/collaborative/affinity?period=30d");
  await expect(chip(page, "Sam")).toHaveAttribute("aria-pressed", "true");
  await expect(page).toHaveURL(/ids=3/);
  await expect(
    page.getByText("You and Sam share 42 songs in the last 30 days."),
  ).toBeVisible();
  // Taking them out sticks.
  await chip(page, "Sam").click();
  await expect(
    page.getByRole("heading", { name: "Who do you want to compare with?" }),
  ).toBeVisible();
  await expect(chip(page, "Sam")).toHaveAttribute("aria-pressed", "false");
});

test("no overlap shows the shared empty state with ways out", async ({
  page,
}) => {
  const calls = await installAffinity(page, { overlap: false });
  await page.goto("/collaborative/affinity?period=30d&ids=2");
  const empty = page.locator(".stats-empty");
  await expect(
    empty.getByRole("heading", {
      name: "You and Alex have no songs in common in the last 30 days",
    }),
  ).toBeVisible();
  await expect(empty.getByRole("button")).toHaveText([
    "Show the last 12 months",
    "Compare artists",
    "Show a blend",
  ]);
  await empty.getByRole("button", { name: "Compare artists" }).click();
  await expect(page).toHaveURL(/\/collaborative\/top\/artists\/minima/);
  await expect.poll(() => calls.at(-1)?.kind).toBe("CATALOG_KIND_ARTIST");
  await expect(
    empty.getByRole("heading", {
      name: "You and Alex have no artists in common in the last 30 days",
    }),
  ).toBeVisible();
  await empty.getByRole("button", { name: "Show the last 12 months" }).click();
  await expect(page).toHaveURL(/period=12m/);
});

test("affinity stays unavailable when the instance turns it off", async ({
  page,
}) => {
  await installAffinity(page, { denied: true });
  await page.goto("/collaborative/affinity");
  await expect(
    page.getByText("Affinity is unavailable for this account."),
  ).toBeVisible();
  await expect(page.getByRole("radio")).toHaveCount(0);
});

test.describe("on a 320px touch screen", () => {
  test.use({ viewport: { width: 320, height: 640 }, hasTouch: true });

  test("people and options are tapped and nothing scrolls sideways", async ({
    page,
  }) => {
    const calls = await installAffinity(page);
    await page.goto("/collaborative/affinity?period=30d");
    await chip(page, "Robin Fischer").tap();
    await chip(page, "Sam").tap();
    await page.getByRole("radio", { name: "Artists" }).tap();
    await expect(
      page.getByText("You, Sam, and Robin Fischer share 42 artists"),
    ).toBeVisible();
    expect(calls).toHaveLength(1);
    expect(calls[0].userIds).toStrictEqual(["1", "3", "4"]);
    const box = await chip(page, "Sam").boundingBox();
    expect(box!.height).toBeGreaterThanOrEqual(44);
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBeLessThanOrEqual(320);
    // The bars sit under the name and the play button over the cover.
    const row = results(page).locator(".stats-row").nth(1);
    const name = await row.locator(".stats-row-name").boundingBox();
    const bars = await row.locator(".affinity-listeners").boundingBox();
    expect(bars!.y).toBeGreaterThan(name!.y + name!.height - 1);
    await page.getByRole("radio", { name: "Songs" }).tap();
    const play = results(page).getByRole("button", {
      name: "Play Dreams by Some Artist",
    });
    await expect(play).toBeVisible();
    const cover = await results(page)
      .locator("a.stats-row .stats-row-cover")
      .nth(1)
      .boundingBox();
    const artwork = await play.boundingBox();
    expect(Math.abs(artwork!.y - cover!.y)).toBeLessThan(2);
    expect(Math.abs(artwork!.x - cover!.x)).toBeLessThan(2);
  });
});

for (const scheme of ["light", "dark"] as const) {
  test(`picked people and options read in the ${scheme} theme`, async ({
    page,
  }) => {
    await page.emulateMedia({ colorScheme: scheme });
    await installAffinity(page);
    await page.goto("/collaborative/affinity?period=30d&ids=2");
    await expect(page.locator("body")).toHaveClass(
      new RegExp(`${scheme}-vars`),
    );
    const colors = (name: string) =>
      page.getByRole("radio", { name }).evaluate((element) => {
        const style = getComputedStyle(element);
        return [style.color, style.backgroundColor];
      });
    const [text, background] = await colors("Songs");
    // The chosen segment is drawn solid, like the primary button.
    expect(text).not.toBe(background);
    const [idleText, idleBackground] = await colors("Artists");
    expect(idleBackground).not.toBe(background);
    expect(idleText).not.toBe(text);
    const picked = await chip(page, "Alex").evaluate(
      (element) => getComputedStyle(element).backgroundColor,
    );
    const idle = await chip(page, "Sam").evaluate(
      (element) => getComputedStyle(element).backgroundColor,
    );
    expect(picked).not.toBe(idle);
    await expect(
      results(page).getByRole("link", { name: /Midnight City/ }),
    ).toBeVisible();
  });
}
