import { describe, expect, it } from "vitest";
import { BASE_KEYS, MESSAGES } from "./messages";
import * as sc02 from "./screens/sc02";
import * as sc03 from "./screens/sc03";
import * as sc04 from "./screens/sc04";
import * as sc05 from "./screens/sc05";
import * as sc06 from "./screens/sc06";
import * as sc08 from "./screens/sc08";
import * as sc07 from "./screens/sc07";
import * as sc12 from "./screens/sc12";
import * as sc13 from "./screens/sc13";
import * as sc14 from "./screens/sc14";
import * as settings from "./screens/settings";
import * as palette from "./screens/palette";

const SCREENS = { sc02, sc03, sc04, sc05, sc06, sc08, sc07, sc12, sc13, sc14, settings, palette };

describe("messages", () => {
  it("has the same keys in Korean and English", () => {
    expect(Object.keys(MESSAGES.en).sort()).toEqual(Object.keys(MESSAGES.ko).sort());
  });

  it("keeps every screen's keys under that screen's prefixes", () => {
    const allPrefixes = Object.values(SCREENS).flatMap((screen) => [...screen.PREFIXES]);
    for (const key of BASE_KEYS) {
      expect(allPrefixes.some((prefix) => key.startsWith(prefix)), `shared key ${key} uses a screen prefix`).toBe(false);
    }
    for (const [name, screen] of Object.entries(SCREENS)) {
      for (const key of Object.keys(screen.messages.ko)) {
        expect(
          screen.PREFIXES.some((prefix: string) => key.startsWith(prefix)),
          `${name}: ${key} does not start with ${screen.PREFIXES.join(" or ")}`,
        ).toBe(true);
      }
    }
  });

  it("does not let one table override another", () => {
    const seen = new Map<string, string>(BASE_KEYS.map((key) => [key, "shared"]));
    for (const [name, screen] of Object.entries(SCREENS)) {
      for (const key of Object.keys(screen.messages.ko)) {
        expect(seen.get(key), `${key} is defined by both ${seen.get(key)} and ${name}`).toBeUndefined();
        seen.set(key, name);
      }
    }
  });
});
