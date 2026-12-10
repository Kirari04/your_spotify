import { Code, ConnectError } from "@connectrpc/connect";
import { describe, expect, test } from "vitest";

import {
  localLoginError,
  passwordProblem,
  usernameProblem,
  usernameRule,
} from "./localLogin";

describe("local sign-in rules", () => {
  test("accepts usernames the server accepts", () => {
    for (const name of ["abc", " Alice ", "dj.night_owl-7", "a".repeat(32)])
      expect(usernameProblem(name)).toBe("");
  });

  test("explains rejected usernames", () => {
    expect(usernameProblem("  ")).toBe("Choose a username.");
    for (const name of [
      "ab",
      "with space",
      "émile",
      ".dot",
      "dash-",
      "a".repeat(33),
    ])
      expect(usernameProblem(name)).toBe(usernameRule);
  });

  test("checks password length and confirmation", () => {
    expect(passwordProblem("short", "short")).toMatch(/at least 8/);
    expect(passwordProblem("long enough", "long enougH")).toBe(
      "The passwords do not match.",
    );
    expect(passwordProblem("😀".repeat(8), "😀".repeat(8))).toBe("");
    expect(passwordProblem("x".repeat(257), "x".repeat(257))).toBe(
      "Use a shorter password.",
    );
  });

  test("shows server messages for expected failures only", () => {
    expect(
      localLoginError(
        new ConnectError(
          "Too many failed sign-in attempts.",
          Code.ResourceExhausted,
        ),
        "fallback",
      ),
    ).toBe("Too many failed sign-in attempts.");
    expect(
      localLoginError(
        new ConnectError("database is locked", Code.Internal),
        "fallback",
      ),
    ).toBe("fallback");
  });
});
