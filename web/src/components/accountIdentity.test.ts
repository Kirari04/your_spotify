import { describe, expect, it } from "vitest";

import {
  accountInitial,
  accountName,
  accountStatus,
  avatarSource,
  stepTheme,
} from "./accountIdentity";

describe("account identity", () => {
  it("names the account by display name, then ID", () => {
    expect(accountName({ id: "7", displayName: "Lelilolzh" })).toBe(
      "Lelilolzh",
    );
    expect(accountName({ id: "7", displayName: "  " })).toBe("7");
  });

  it("keeps the whole first character for the initial", () => {
    expect(accountInitial("lelilolzh")).toBe("L");
    expect(accountInitial("  émile")).toBe("É");
    expect(accountInitial("𝒜lice")).toBe("𝒜");
    expect(accountInitial("🎧 Listener")).toBe("🎧");
    expect(accountInitial("")).toBe("");
  });

  it("describes the Spotify connection", () => {
    expect(accountStatus({ id: "1", displayName: "A" })).toBe(
      "Signed in with Spotify",
    );
    expect(
      accountStatus({ id: "1", displayName: "A", spotifyReauthRequired: true }),
    ).toBe("Spotify sign-in needed");
  });

  it("only requests https pictures", () => {
    const picture = "https://i.scdn.co/image/ab6775700000ee85";
    expect(avatarSource(picture)).toBe(picture);
    expect(avatarSource("")).toBeUndefined();
    expect(avatarSource(undefined)).toBeUndefined();
    expect(avatarSource("http://i.scdn.co/image/a")).toBeUndefined();
    expect(avatarSource("javascript:alert(1)")).toBeUndefined();
    expect(avatarSource("not a url")).toBeUndefined();
  });

  it("moves focus between theme options and stops at the ends", () => {
    const order = ["system", "light", "dark"] as const;
    expect(stepTheme(order, "system", "ArrowRight")).toBe("light");
    expect(stepTheme(order, "dark", "ArrowLeft")).toBe("light");
    expect(stepTheme(order, "dark", "ArrowRight")).toBeUndefined();
    expect(stepTheme(order, "system", "ArrowLeft")).toBeUndefined();
    expect(stepTheme(order, "light", "Enter")).toBeUndefined();
  });
});
