import { describe, expect, it } from "vitest";
import { environment, PROJECT_ID } from "../../../test/fixtures";
import { isProduction, sortEnvironments } from "./projects";

describe("isProduction", () => {
  it("is true only for the environment named production", () => {
    expect(isProduction(environment("e1", "production", PROJECT_ID))).toBe(true);
    expect(isProduction(environment("e2", "staging", PROJECT_ID))).toBe(false);
    expect(isProduction(environment("e3", "production-eu", PROJECT_ID))).toBe(false);
  });
});

describe("sortEnvironments", () => {
  it("puts production first, then orders by name, without changing the input", () => {
    const input = [
      environment("e1", "staging", PROJECT_ID),
      environment("e2", "dev", PROJECT_ID),
      environment("e3", "production", PROJECT_ID),
    ];
    expect(sortEnvironments(input).map((e) => e.metadata.name)).toEqual(["production", "dev", "staging"]);
    expect(input.map((e) => e.metadata.name)).toEqual(["staging", "dev", "production"]);
  });
});
