import { describe, expect, it } from "vitest";

import { localPause } from "./budget";

describe("localPause", () => {
  it("names the limit only while background work is paused", () => {
    const resumesAt = { seconds: 1n, nanos: 0 } as never;
    expect(localPause(undefined)).toBeUndefined();
    expect(localPause({ pausedBy: "hourly" } as never)).toBeUndefined();
    expect(localPause({ pausedBy: "hourly", resumesAt } as never)).toBe(
      "hourly",
    );
    // Servers without the hourly limit only report a daily pause.
    expect(localPause({ pausedBy: "", resumesAt } as never)).toBe("daily");
  });
});
