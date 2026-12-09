import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { timestampNow } from "@bufbuild/protobuf/wkt";
import { describe, expect, it } from "vitest";

import { GetUpdateStatusResponseSchema } from "../gen/yourspotify/v1/maintenance_pb";
import {
  isNewerVersion,
  parseVersion,
  reminderKey,
  reminderSnoozed,
  updateNote,
  updateState,
} from "./update";

describe("isNewerVersion", () => {
  it("compares each part as a number", () => {
    expect(isNewerVersion("2.1.2", "2.1.1")).toBe(true);
    expect(isNewerVersion("2.10.0", "2.9.9")).toBe(true);
    expect(isNewerVersion("3.0.0", "2.99.99")).toBe(true);
    expect(isNewerVersion("v2.2.0", "2.1.1")).toBe(true);
  });

  it("does not offer the same or an older release", () => {
    expect(isNewerVersion("2.1.1", "2.1.1")).toBe(false);
    expect(isNewerVersion("2.1.0", "2.1.1")).toBe(false);
    expect(isNewerVersion("1.9.9", "2.0.0")).toBe(false);
  });

  it("ignores versions it cannot read", () => {
    expect(isNewerVersion("2.2.0-rc.1", "2.1.1")).toBe(false);
    expect(isNewerVersion("2.2.0", "")).toBe(false);
    expect(parseVersion("2.2")).toBeUndefined();
  });
});

describe("updateState", () => {
  const status = (
    fields: MessageInitShape<typeof GetUpdateStatusResponseSchema>,
  ) => create(GetUpdateStatusResponseSchema, { enabled: true, ...fields });

  it("reports a newer release with its link", () => {
    const state = updateState(
      status({
        latestVersion: "2.2.0",
        releaseUrl:
          "https://github.com/Kirari04/your_spotify/releases/tag/2.2.0",
        checkedAt: timestampNow(),
      }),
      "2.1.1",
    );
    expect(state).toEqual({
      kind: "available",
      version: "2.2.0",
      url: "https://github.com/Kirari04/your_spotify/releases/tag/2.2.0",
    });
    expect(updateNote(state)).toBe("2.2.0 available");
  });

  it("keeps offering a known release after a failed check", () => {
    const state = updateState(
      status({ latestVersion: "2.2.0", failedAt: timestampNow() }),
      "2.1.1",
    );
    expect(state?.kind).toBe("available");
  });

  it("describes the other states", () => {
    const kind = (fields: Parameters<typeof status>[0]) =>
      updateState(status(fields), "2.1.1")?.kind;
    expect(kind({ enabled: false })).toBe("off");
    expect(kind({})).toBe("pending");
    expect(kind({ failedAt: timestampNow() })).toBe("failed");
    expect(kind({ latestVersion: "2.1.1", checkedAt: timestampNow() })).toBe(
      "current",
    );
    expect(updateState(undefined, "2.1.1")).toBeUndefined();
  });
});

describe("reminderSnoozed", () => {
  const now = Date.UTC(2026, 11, 9, 12);

  it("hides the popup for a day after it is dismissed", () => {
    expect(reminderSnoozed(String(now - 60_000), now)).toBe(true);
    expect(reminderSnoozed(String(now - 86_400_000), now)).toBe(false);
  });

  it("shows the popup without a usable dismissal", () => {
    expect(reminderSnoozed(null, now)).toBe(false);
    expect(reminderSnoozed("yes", now)).toBe(false);
  });

  it("keeps dismissals for each release apart", () => {
    expect(reminderKey("1", "2.2.0")).not.toBe(reminderKey("1", "2.3.0"));
  });
});
