import { expect, test, type Page } from "@playwright/test";

test.use({ locale: "en-US", timezoneId: "UTC" });
test.beforeEach(async ({ page }) => {
  await page.clock.setFixedTime(new Date("2026-12-10T12:00:00Z"));
});

const blockedUntil = "2026-12-12T12:00:00Z";
const token = "A".repeat(43);

type Call = { method: string; input: Record<string, unknown> };

// A fake server with one admin and one member. Nobody is signed in at first,
// and Spotify blocks the server.
async function fakeServer(page: Page) {
  const calls: Call[] = [];
  const users = [
    { id: "1", displayName: "Owner", admin: true, localUsername: "owner" },
    { id: "2", displayName: "Member", admin: false, localUsername: "" },
  ];
  const passwords: Record<string, string> = { owner: "owner password" };
  let signedIn: (typeof users)[number] | undefined;
  let failures = 0;
  let resetUsed = false;
  await page.route("**/api/yourspotify.v1.*/**", (route) => {
    const method =
      new URL(route.request().url()).pathname.split("/").at(-1) ?? "";
    const input = route.request().postDataJSON() ?? {};
    calls.push({ method, input });
    const reply = (json: object) => route.fulfill({ json });
    const fail = (status: number, code: string, message: string) =>
      route.fulfill({ status, json: { code, message } });
    switch (method) {
      case "GetSession":
        return reply(
          signedIn
            ? {
                user: {
                  ...signedIn,
                  timezone: "UTC",
                  spotifyBlockedUntil: blockedUntil,
                },
              }
            : {},
        );
      case "SignIn": {
        if (failures >= 2)
          return fail(
            429,
            "resource_exhausted",
            "Too many failed sign-in attempts. Try again in 1 minute.",
          );
        const username = String(input.username).trim().toLowerCase();
        const user = users.find(
          (account) => account.localUsername === username,
        );
        if (!user || passwords[username] !== input.password) {
          failures++;
          return fail(
            401,
            "unauthenticated",
            "The username or password is incorrect.",
          );
        }
        signedIn = user;
        return reply({});
      }
      case "Logout":
        signedIn = undefined;
        return reply({});
      case "ListHistory":
        return reply({
          listens: [
            {
              id: "1",
              trackId: "stored",
              trackName: "Stored Song",
              albumId: "album",
              albumName: "Stored Album",
              artists: [{ id: "artist", name: "Stored Artist" }],
              playedAt: "2026-12-10T10:00:00Z",
              durationMs: 180000,
            },
          ],
        });
      case "GetPreferences":
        return reply({
          preferences: { theme: "follow" },
          displayName: signedIn?.displayName,
        });
      case "GetLocalLogin":
        return reply(
          signedIn?.localUsername
            ? { username: signedIn.localUsername }
            : { suggestedUsername: "member.spotify" },
        );
      case "SetLocalLogin": {
        const username = String(
          input.username || signedIn?.localUsername,
        ).toLowerCase();
        if (username === "owner")
          return fail(
            409,
            "already_exists",
            "Another account already uses this username.",
          );
        if (signedIn) signedIn.localUsername = username;
        if (input.password) passwords[username] = String(input.password);
        return reply({ username });
      }
      case "ListUsers":
        return reply({ users });
      case "CreatePasswordResetLink":
        return reply({
          url: `http://127.0.0.1/reset-password#${token}`,
          expiresAt: "2026-12-10T13:00:00Z",
        });
      case "GetPasswordReset":
        if (input.token !== token || resetUsed)
          return fail(
            404,
            "not_found",
            "This reset link is invalid, expired or already used.",
          );
        return reply({
          displayName: "Member",
          suggestedUsername: "member.spotify",
        });
      case "ResetPassword":
        resetUsed = true;
        users[1].localUsername = String(input.username);
        passwords[String(input.username)] = String(input.password);
        return reply({ username: input.username });
      default:
        return reply({});
    }
  });
  return {
    calls,
    signIn(id: string) {
      signedIn = users.find((user) => user.id === id);
    },
    signOut() {
      signedIn = undefined;
    },
  };
}

for (const colorScheme of ["light", "dark"] as const) {
  test(`a fresh browser signs in with a password while Spotify is blocked in ${colorScheme}`, async ({
    page,
  }) => {
    await page.emulateMedia({ colorScheme });
    await page.setViewportSize({ width: 1280, height: 720 });
    const { calls } = await fakeServer(page);
    await page.goto("/login?error=spotify_rate_limited&until=" + blockedUntil);
    await expect(page.getByRole("alert")).toContainText(
      "Accounts with a password can still sign in below.",
    );
    await expect(
      page.getByRole("link", { name: "Log in with Spotify" }),
    ).toBeVisible();
    await expect(
      page.getByRole("button", { name: "Log in with password" }),
    ).toBeInViewport({ ratio: 1 });
    const username = page.getByLabel("Username");
    const password = page.getByLabel("Password", { exact: true });
    await expect(username).toHaveAttribute("autocomplete", "username");
    await expect(password).toHaveAttribute("autocomplete", "current-password");
    await expect(password).toHaveAttribute("type", "password");

    // Keyboard only: type, then submit with Enter.
    await username.click();
    await page.keyboard.type("Owner");
    await page.keyboard.press("Tab");
    await page.keyboard.type("wrong password");
    await page.keyboard.press("Enter");
    await expect(page.locator("#password-login-error")).toHaveText(
      "The username or password is incorrect.",
    );
    await expect(password).toHaveAttribute("aria-invalid", "true");
    await password.fill("owner password");
    await password.press("Enter");

    await expect(page).toHaveURL(/\/history$/);
    await expect(
      page.getByRole("grid", { name: "Listens" }).getByText("Stored Song"),
    ).toBeVisible();
    await expect(page.locator(".page-hero + [role='status']")).toContainText(
      "Spotify is blocking requests until",
    );
    await expect(
      page
        .getByRole("navigation", { name: "Main" })
        .getByRole("link", { name: "Admin" }),
    ).toBeVisible();
    expect(calls.find((call) => call.method === "SignIn")?.input).toEqual({
      username: "Owner",
      password: "wrong password",
    });
  });
}

test("a member is told to wait after repeated failures", async ({ page }) => {
  await fakeServer(page);
  await page.goto("/login");
  await page.getByLabel("Username").fill("member");
  for (const attempt of ["one wrong", "two wrong", "three wrong"]) {
    await page.getByLabel("Password", { exact: true }).fill(attempt);
    await page.getByRole("button", { name: "Log in with password" }).click();
  }
  await expect(page.locator("#password-login-error")).toHaveText(
    "Too many failed sign-in attempts. Try again in 1 minute.",
  );
  await expect(page).toHaveURL(/\/login$/);
});

test("a member turns on password sign-in with the suggested username", async ({
  page,
}) => {
  const server = await fakeServer(page);
  server.signIn("2");
  await page.goto("/settings/account");
  const panel = page.getByRole("region", { name: "Password sign-in" });
  await expect(panel.getByText("Password sign-in is off.")).toBeVisible();
  const username = panel.getByLabel("Username");
  await expect(username).toHaveValue("member.spotify");
  await expect(username).toHaveAttribute("autocomplete", "username");
  await expect(panel.getByLabel("Password", { exact: true })).toHaveAttribute(
    "autocomplete",
    "new-password",
  );
  const submit = panel.getByRole("button", {
    name: "Turn on password sign-in",
  });

  await username.fill("Not valid!");
  await panel.getByLabel("Password", { exact: true }).fill("short");
  await submit.click();
  await expect(panel.locator("#local-username-hint")).toContainText(
    "Use 3 to 32 lowercase letters",
  );
  await expect(panel.locator("#local-password-hint")).toHaveText(
    "Use at least 8 characters.",
  );
  await username.fill("owner");
  await panel.getByLabel("Password", { exact: true }).fill("member password");
  await panel.getByLabel("Repeat the password").fill("member passwork");
  await submit.click();
  await expect(panel.locator("#local-password-hint")).toHaveText(
    "The passwords do not match.",
  );
  await panel.getByLabel("Repeat the password").fill("member password");
  await submit.click();
  await expect(panel.getByRole("alert")).toHaveText(
    "Another account already uses this username.",
  );
  await username.fill("Member.Spotify");
  await panel.getByLabel("Repeat the password").press("Enter");
  await expect(panel.getByRole("status")).toHaveText("Password sign-in is on.");
  await expect(
    panel.getByText("Password sign-in is on for member.spotify."),
  ).toBeVisible();
  await expect(panel.getByLabel("New password")).toHaveValue("");
  await expect(
    panel.getByRole("button", { name: "Save sign-in details" }),
  ).toHaveAttribute("aria-disabled", "true");
  const saves = server.calls.filter((call) => call.method === "SetLocalLogin");
  expect(saves.at(-1)?.input).toEqual({
    username: "Member.Spotify",
    password: "member password",
  });
});

test.describe("phone", () => {
  test.use({ hasTouch: true });

  for (const colorScheme of ["light", "dark"] as const) {
    test(`an admin shares a reset link and the member uses it once in ${colorScheme}`, async ({
      page,
      context,
    }) => {
      await page.emulateMedia({ colorScheme, reducedMotion: "reduce" });
      await page.setViewportSize({ width: 360, height: 720 });
      await context.grantPermissions(["clipboard-read", "clipboard-write"]);
      const server = await fakeServer(page);
      server.signIn("1");
      await page.goto("/admin/users");
      await expect(page.getByText("Username owner")).toBeVisible();
      await expect(page.getByText("No password sign-in")).toBeVisible();
      await page
        .getByRole("button", {
          name: "Create password reset link for Member (ID 2)",
        })
        .tap();
      const dialog = page.getByRole("dialog", {
        name: "Password reset link for Member",
      });
      const field = dialog.getByLabel("Reset link");
      await expect(field).toHaveValue(
        `http://127.0.0.1/reset-password#${token}`,
      );
      await expect(dialog.getByText("Valid until")).toBeVisible();
      await dialog.getByRole("button", { name: "Copy link" }).tap();
      await expect(dialog.getByRole("status")).toHaveText("Link copied.");
      expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(
        `http://127.0.0.1/reset-password#${token}`,
      );
      await dialog.getByRole("button", { name: "Done" }).tap();
      await expect(dialog).toHaveCount(0);
      expect(
        server.calls.find((call) => call.method === "CreatePasswordResetLink")
          ?.input,
      ).toEqual({ id: "2" });
      expect(
        await page.evaluate(() => document.documentElement.scrollWidth),
      ).toBe(360);

      // The member opens the link in a fresh browser.
      server.signOut();
      await page.goto(`/reset-password#${token}`);
      await expect(page.getByText("Choose a new password for")).toContainText(
        "Member",
      );
      const username = page.getByLabel("Username");
      await expect(username).toHaveValue("member.spotify");
      await page.getByLabel("New password", { exact: true }).fill("short");
      await page.getByRole("button", { name: "Save new password" }).tap();
      await expect(page.locator("#reset-password-hint")).toHaveText(
        "Use at least 8 characters.",
      );
      await page
        .getByLabel("New password", { exact: true })
        .fill("fresh password");
      await page.getByLabel("Repeat the new password").fill("fresh password");
      await page.getByRole("button", { name: "Save new password" }).tap();
      await expect(page.getByRole("status")).toContainText(
        "Log in with the username member.spotify",
      );
      expect(
        server.calls.find((call) => call.method === "ResetPassword")?.input,
      ).toEqual({
        token,
        username: "member.spotify",
        password: "fresh password",
      });
      await page.getByRole("link", { name: "Go to login" }).tap();
      await expect(page).toHaveURL(/\/login$/);

      await page.goto(`/reset-password#${token}`);
      await expect(page.getByRole("alert")).toContainText(
        "This reset link is invalid, expired or already used.",
      );
    });
  }
});

test("a reset page without a token explains what to do", async ({ page }) => {
  await fakeServer(page);
  await page.goto("/reset-password");
  await expect(page.getByRole("alert")).toContainText(
    "Ask an admin for a new one.",
  );
  await expect(page.getByRole("link", { name: "Go to login" })).toBeVisible();
});
