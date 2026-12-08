import { expect, test, type Page } from "@playwright/test";

const artist = { id: "artist-fixture", name: "Fixture Artist" };

async function installCatalogFixture(page: Page) {
  let blacklisted = false;
  const calls: string[] = [];
  await page.route("**/api/yourspotify.v1.*/**", async (route) => {
    const method = new URL(route.request().url()).pathname.split("/").at(-1)!;
    const input = route.request().postDataJSON() ?? {};
    calls.push(method);
    switch (method) {
      case "GetSession":
        return route.fulfill({
          json: { user: { id: "fixture", displayName: "Fixture Listener" } },
        });
      case "ListBlacklistedArtists":
        return route.fulfill({
          json: { artists: blacklisted ? [artist] : [] },
        });
      case "SetArtistBlacklist":
        expect(input.artistId).toBe(artist.id);
        blacklisted = !!input.blacklisted;
        return route.fulfill({ json: {} });
      case "GetItem":
        return route.fulfill({
          json: { item: { ...artist, total: { listens: "2" } } },
        });
      default:
        return route.fulfill({ json: {} });
    }
  });
  return calls;
}

test("artist detail refreshes stats after confirmed blacklist edit", async ({
  page,
}) => {
  const calls = await installCatalogFixture(page);
  await page.goto("/artist/artist-fixture");
  await page
    .getByRole("button", { name: "Blacklist artist", exact: true })
    .click();
  await page
    .getByRole("dialog", { name: "Blacklist Fixture Artist?" })
    .getByRole("button", { name: "Blacklist artist" })
    .click();
  await expect(
    page.getByRole("button", { name: "Unblacklist artist", exact: true }),
  ).toBeVisible();
  expect(calls.filter((method) => method === "GetItem")).toHaveLength(2);
});
