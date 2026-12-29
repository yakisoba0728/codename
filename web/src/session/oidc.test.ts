import { describe, expect, it, vi } from "vitest";
import { authorizationAddress, captureOIDCReturn, hasOIDCReturn, takeOIDCReturn } from "./oidc";

const state = "A".repeat(43);
const issuer = "https://id.example.test/realm";
const origin = "https://manage.example.test";

describe("OIDC round trip", () => {
  it("removes callback credentials before routing and releases them once", () => {
    const replaceState = vi.fn();
    captureOIDCReturn({ pathname: "/", search: "?code=test%2Bcode&state=" + state + "&iss=" + encodeURIComponent(issuer) }, { replaceState });
    expect(replaceState).toHaveBeenCalledExactlyOnceWith(null, "", "/#/login");
    expect(hasOIDCReturn()).toBe(true);
    expect(takeOIDCReturn()).toEqual({ state, issuer, code: "test+code" });
    expect(takeOIDCReturn()).toBeUndefined();
    expect(hasOIDCReturn()).toBe(false);
  });

  it("forgets abandoned codes even when the browser suspends background timers", () => {
    vi.useFakeTimers();
    try {
      const capture = () => captureOIDCReturn({ pathname: "/", search: "?code=abandoned&state=" + state }, { replaceState: vi.fn() });
      capture();
      vi.advanceTimersByTime(5 * 60_000);
      expect(hasOIDCReturn()).toBe(false);
      capture();
      vi.setSystemTime(Date.now() + 5 * 60_000);
      expect(takeOIDCReturn()).toBeUndefined();
      expect(vi.getTimerCount()).toBe(0);
    } finally {
      vi.useRealTimers();
    }
  });

  it("discards ambiguous or rejected input, including provider error details", () => {
    for (const suffix of ["&code=second", "&state=" + state, "&iss=a&iss=b", "&iss=", "&error=denied&error_description=private"]) {
      const replaceState = vi.fn();
      captureOIDCReturn({ pathname: "/", search: "?code=code&state=" + state + suffix }, { replaceState });
      expect(replaceState).toHaveBeenCalledExactlyOnceWith(null, "", "/#/login");
      expect(takeOIDCReturn()).toBeUndefined();
    }
    const replaceState = vi.fn();
    captureOIDCReturn({ pathname: "/", search: "?locale=en" }, { replaceState });
    expect(replaceState).not.toHaveBeenCalled();
  });

  it("checks the issuer and the exact HTTPS client redirect before navigating", () => {
    const q = new URLSearchParams({
      redirect_uri: origin + "/", response_type: "code", scope: "openid", state,
      nonce: "B".repeat(43), code_challenge: "C".repeat(43), code_challenge_method: "S256",
    });
    const address = issuer + "/authorize?" + q.toString();
    const redirect = (authorizationUrl: string) => ({ issuer, authorizationUrl, expiresAt: "2027-01-01T10:00:00Z" });
    expect(authorizationAddress(redirect(address), origin)).toBe(address);
    for (const bad of [
      address.replace("id.example.test", "other.example.test"), address.replace("https://", "http://"),
      address + "&redirect_uri=other", address + "&code_verifier=secret", address + "#fragment",
      address.replace("manage.example.test", "other.example.test"), address.replace("S256", "plain"),
    ]) expect(() => authorizationAddress(redirect(bad), origin)).toThrow();
  });
});
