import { describe, expect, it } from "vitest";

import {
  adminSections,
  formatBytes,
  importQueue,
  legacySettingsTarget,
  lookupLabel,
  settingHomes,
  settingPath,
  settingsSections,
  showsAdmin,
  usedPercent,
} from "./sections";

describe("settingHomes", () => {
  it("keeps instance settings out of personal Settings", () => {
    const admin = Object.entries(settingHomes)
      .filter(([, home]) => home.scope === "admin")
      .map(([key]) => key);
    expect(admin).toEqual(
      expect.arrayContaining([
        "accounts",
        "allowRegistrations",
        "allowAffinity",
        "merge-duplicates",
        "request-limits",
        "usage-verdict",
      ]),
    );
    for (const home of Object.values(settingHomes)) {
      const sections: readonly { id: string }[] =
        home.scope === "admin" ? adminSections : settingsSections;
      expect(sections.map(({ id }) => id)).toContain(home.section);
    }
  });

  it("keeps the viewer's own data in Settings", () => {
    for (const key of [
      "account-details",
      "appearance",
      "spotify-connection",
      "share-link",
      "timezone",
      "removed-listens",
      "blacklist",
      "imports",
    ] as const)
      expect(settingHomes[key].scope).toBe("personal");
  });

  it("builds a path for each home", () => {
    expect(settingPath({ scope: "admin", section: "users" })).toBe(
      "/admin/users",
    );
    expect(settingPath({ scope: "personal", section: "imports" })).toBe(
      "/settings/imports",
    );
  });
});

describe("legacySettingsTarget", () => {
  it("moves the old admin tabs to the admin panel", () => {
    expect(legacySettingsTarget("admin")).toBe("/admin/overview");
    expect(legacySettingsTarget("spotify-api")).toBe("/admin/spotify");
    expect(legacySettingsTarget("spotify-api", "#request-limits")).toBe(
      "/admin/spotify",
    );
  });

  it("follows an anchor to the section that now holds it", () => {
    expect(legacySettingsTarget("admin", "#accounts")).toBe("/admin/users");
    expect(legacySettingsTarget("admin", "#allowAffinity")).toBe(
      "/admin/features",
    );
    expect(legacySettingsTarget("admin", "#merge-duplicates")).toBe(
      "/admin/data",
    );
    expect(legacySettingsTarget("account", "#merge-duplicates")).toBe(
      "/admin/data",
    );
    expect(legacySettingsTarget(undefined, "#share-link")).toBe(
      "/settings/account",
    );
  });

  it("reads a tab from the query string", () => {
    expect(legacySettingsTarget(undefined, "", { tab: "spotify-api" })).toBe(
      "/admin/spotify",
    );
    expect(legacySettingsTarget(undefined, "", { tab: "statistics" })).toBe(
      "/settings/statistics",
    );
  });

  it("leaves personal tabs and unknown anchors alone", () => {
    expect(legacySettingsTarget("account")).toBe("/settings/account");
    expect(legacySettingsTarget(undefined)).toBeUndefined();
    expect(legacySettingsTarget(undefined, "#unknown")).toBeUndefined();
    expect(legacySettingsTarget(undefined, "#__proto__")).toBeUndefined();
    expect(legacySettingsTarget(undefined, "#%E0")).toBeUndefined();
    expect(legacySettingsTarget("nothing")).toBeUndefined();
  });
});

describe("showsAdmin", () => {
  it("shows admin navigation to admins only", () => {
    expect(showsAdmin({ admin: true })).toBe(true);
    expect(showsAdmin({ admin: false })).toBe(false);
    expect(showsAdmin({})).toBe(false);
    expect(showsAdmin(null)).toBe(false);
    expect(showsAdmin(undefined)).toBe(false);
  });
});

describe("importQueue", () => {
  it("counts waiting and failed imports but not finished ones", () => {
    const queue = importQueue([
      { status: "failure", count: 1n },
      { status: "progress", count: 1n },
      { status: "queued", count: 2n },
      { status: "waiting", count: 0n },
      { status: "success", count: 9n },
      { status: "failure-removed", count: 3n },
    ]);
    expect(queue.active).toBe(3n);
    expect(queue.failed).toBe(1n);
    expect(queue.rows.map(({ label, done }) => [label, done])).toEqual([
      ["Failed", false],
      ["Running", false],
      ["Queued", false],
      ["Finished", true],
      ["Cleared", true],
    ]);
  });

  it("is empty without imports", () => {
    expect(importQueue([])).toEqual({ rows: [], active: 0n, failed: 0n });
  });
});

describe("lookupLabel", () => {
  it("names each lookup state", () => {
    expect(lookupLabel("rate-limited", 4n)).toBe("Waiting for Spotify");
    expect(lookupLabel("budget", 4n)).toBe("Waiting for the request limits");
    expect(lookupLabel("idle", 4n)).toBe("Idle");
    expect(lookupLabel("idle", 0n)).toBe("Up to date");
  });
});

describe("formatBytes", () => {
  it("uses binary units", () => {
    expect(formatBytes(512, "en")).toBe("512 bytes");
    expect(formatBytes(1536, "en")).toBe("1.5 KB");
    expect(formatBytes(412_345_678n, "en")).toBe("393 MB");
    expect(formatBytes(5 * 1024 ** 3, "en")).toBe("5 GB");
  });
});

describe("usedPercent", () => {
  it("caps the share at 100 and handles no limit", () => {
    expect(usedPercent(50n, 200n)).toBe(25);
    expect(usedPercent(300n, 200n)).toBe(100);
    expect(usedPercent(5n, 0n)).toBe(0);
  });
});
