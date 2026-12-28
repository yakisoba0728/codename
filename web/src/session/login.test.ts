import { describe, expect, it } from "vitest";
import { challengeWindow, passwordIssue, readFactor } from "./login";

describe("sign-in input", () => {
  it("trims only the account and checks the contract limits", () => {
    expect(passwordIssue("  ", "p")).toBe("account");
    expect(passwordIssue("admin", "")).toBe("password");
    expect(passwordIssue(" admin ", " ")).toBeUndefined();
    expect(passwordIssue("a".repeat(255), "p")).toBe("account");
    expect(passwordIssue("admin", "x".repeat(1025))).toBe("password");
  });

  it("sends exactly one complete factor and keeps leading zeros", () => {
    const recovery = "a".repeat(16);
    expect(readFactor(" 012 345 ", "")).toEqual({ factor: { totp: "012345" } });
    expect(readFactor(" ", " " + recovery + " ")).toEqual({ factor: { recoveryCode: recovery } });
    expect(readFactor("012345", recovery)).toEqual({ issue: "both" });
    expect(readFactor(" ", "")).toEqual({ issue: "missing" });
    expect(readFactor("12345", "")).toEqual({ issue: "totp" });
    expect(readFactor("12345x", "")).toEqual({ issue: "totp" });
    expect(readFactor("", "a".repeat(15))).toEqual({ issue: "recovery" });
    expect(readFactor("", "a".repeat(129))).toEqual({ issue: "recovery" });
  });

  it("uses a valid server deadline and bounds the local lifetime on clock skew", () => {
    const now = Date.parse("2026-12-15T12:00:00Z");
    expect(challengeWindow("2026-12-15T12:01:00Z", now)).toEqual({ deadline: now + 60_000, clockMismatch: false });
    expect(challengeWindow("2026-12-15T11:00:00Z", now)).toEqual({ deadline: now + 300_000, clockMismatch: true });
    expect(challengeWindow("2026-12-15T13:00:00Z", now)).toEqual({ deadline: now + 300_000, clockMismatch: true });
  });
});
