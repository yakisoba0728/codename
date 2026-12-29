import { describe, expect, it } from "vitest";
import { presetService } from "../sc02-projects/newAppPlan";
import {
  editableKeys, editableLimits, publicKey, publicValue, serviceSettings, supportedProbe, updateService,
  validCpu, validMemory, type Service, type ServiceSettings, type Variable,
} from "./serviceSettings";

function edit(service: Service, patch: Partial<ServiceSettings>, docker = true) {
  return updateService(service, { ...serviceSettings(service), ...patch }, docker);
}

const variable = (key: string, value: string, kind: Variable["kind"] = "add"): Variable => ({ key, value, kind, id: 1 });

describe("Docker service settings", () => {
  it("uses the Docker limits and accepted units at both boundaries", () => {
    for (const cpu of ["1", "001", "1024", "1m", "500m", "1024000m"]) expect(validCpu(cpu), cpu).toBe(true);
    for (const cpu of ["", "0", "0m", "0.5", "1.0", "2M", "1025", "1024001m", "-1", "+2", "1e1", " 5", "0".repeat(20) + "1"]) {
      expect(validCpu(cpu), cpu).toBe(false);
    }
    for (const value of ["6291456", "6144Ki", "6Mi", "1Gi", "1048576Gi", "1125899906842624"]) {
      expect(validMemory(value), value).toBe(true);
    }
    for (const value of ["", "0", "5Mi", "6291455", "1m", "256MB", "8MiB", "1.5Gi", "1Ti", "1048577Gi", "1125899906842625"]) {
      expect(validMemory(value), value).toBe(false);
    }
    const service = presetService("worker");
    expect(edit(service, { cpu: "0m" })).toEqual({ issue: "invalidCpu" });
    expect(edit(service, { memory: "1024" })).toEqual({ issue: "invalidMemory" });
    expect(edit(service, { cpu: "100m" }, false)).toEqual({ issue: "dockerOnly" });
    service.resources = { limits: { cpu: "99m", memory: "8Mi" } };
    const removed = edit(service, { cpu: "", memory: "" });
    expect(removed).toMatchObject({ service: presetService("worker") });
    expect("service" in removed && removed.service).not.toHaveProperty("resources");
    expect(service.resources.limits?.memory).toBe("8Mi");
  });

  it("enforces public key, reserved name and UTF-8 value restrictions", () => {
    for (const key of ["LOG_LEVEL", "MODE", "_DEBUG", "A1", "A".repeat(64)]) expect(publicKey(key), key).toBe(true);
    for (const key of [
      "", "1TEST", "mixed", "WITH-DASH", "A".repeat(65), "DB_PASSWORD", "PASSPHRASE", "COOKIE", "X_TOKEN",
      "VENDOR_APIKEY", "ACCESS_KEY", "DATABASE_URL", "DB_CONNECTIONSTRING", "PUBLIC_AUTH", "PRIVATE_PATH", "REMOTE_DSN",
      "APP_PASS", "KEY", "SECRET", "PWD", "OPTIONS_FILE", "CODENAME_COMPOSE_PROJECT", "LD_PRELOAD", "DYLD_INSERT_LIBRARIES",
      "PATH", "HOME", "ENV", "BASH_ENV", "SHELL", "IFS",
    ]) expect(publicKey(key), key).toBe(false);
    expect(publicValue("")).toBe(true);
    expect(publicValue("한".repeat(2730) + "ab")).toBe(true);
    for (const value of ["한".repeat(2731), "a\nb", "one\ttwo", "a\u0000b", "\ud800", "https://example.test", "://", "-----BEGIN", "Bearer x", " bEaReR value", "Basic value"]) {
      expect(publicValue(value)).toBe(false);
    }
  });

  it("retains secret references and unknown declarations without hydrating or previewing any previous value", () => {
    const secretRef = "00000000-0000-4000-8000-000000000111";
    const service: Service = {
      ...presetService("api"),
      env: { DB: { secretRef }, MODE: "production", UNUSED: "before", UNSAFE_URL: "https://private.test", CODENAME_COMPOSE_PROJECT: "demo" },
      secretDelivery: { DB: "file" }, resources: { requests: { cpu: "200m" } },
    };
    expect(editableKeys(service)).toEqual(["MODE", "UNUSED"]);
    expect(editableLimits(service)).toBe(false);
    expect(serviceSettings(service)).toMatchObject({ variables: [], cpu: "", memory: "" });
    expect(edit(service, { cpu: "500m" })).toEqual({ issue: "unsupported" });
    const result = edit(service, { variables: [variable("MODE", "test", "set"), variable("UNUSED", "", "remove"), variable("LOG_LEVEL", "info")] });
    if ("issue" in result) throw Error(result.issue);
    expect(result.service.env).toEqual({
      DB: { secretRef }, MODE: "test", UNSAFE_URL: "https://private.test", CODENAME_COMPOSE_PROJECT: "demo", LOG_LEVEL: "info",
    });
    expect(result.service.secretDelivery).toBe(service.secretDelivery);
    expect(result.service.resources).toBe(service.resources);
    expect(result.changes).toEqual([{ field: "variables", before: "", after: "~MODE, -UNUSED, +LOG_LEVEL" }]);
    expect(service.env?.MODE).toBe("production");
    for (const row of [variable("DB", "x"), variable("DB", "x", "set"), variable("DB", "", "remove"), variable("UNSAFE_URL", "x", "set")]) {
      expect(edit(service, { variables: [row] })).toEqual({ issue: "duplicateKey" });
    }
    expect(edit(service, { variables: [variable("DB_FILE", "x")] })).toEqual({ issue: "invalidKey" });
    expect(edit(service, { variables: [variable("MODE", "x")] })).toEqual({ issue: "duplicateKey" });
  });

  it("requires explicit empty values, prevents duplicates and removes the last variable cleanly", () => {
    const service = presetService("web");
    const added = variable("MODE", "");
    expect(edit(service, { variables: [added] })).toEqual({ issue: "missingValue" });
    expect(edit(service, { variables: [{ ...added, empty: true }] })).toMatchObject({ service: { env: { MODE: "" } } });
    const row = variable("MODE", "debug");
    expect(edit(service, { variables: [row, row] })).toEqual({ issue: "duplicateKey" });
    expect(edit(service, { variables: [row] }, false)).toEqual({ issue: "dockerOnly" });
    const removed = edit({ ...service, env: { MODE: "yes" } }, { variables: [variable("MODE", "", "remove")] });
    if ("issue" in removed) throw Error(removed.issue);
    expect(removed.service).not.toHaveProperty("env");
  });

  it("counts keys and values in UTF-8, with the schema cap including references", () => {
    const service = presetService("web");
    const rows = Array.from({ length: 8 }, (_, i) => variable("V" + i, "x".repeat(8190)));
    expect(edit(service, { variables: rows })).toHaveProperty("service");
    rows[0]!.value += "x";
    expect(edit(service, { variables: rows })).toEqual({ issue: "tooLarge" });
    const variables = Array.from({ length: 128 }, (_, i) => variable("VAR" + i, "1"));
    expect(edit(service, { variables })).toHaveProperty("service");
    service.env = { DB: { secretRef: "00000000-0000-4000-8000-000000000111" } };
    expect(edit(service, { variables })).toEqual({ issue: "tooMany" });
  });

  it("validates timing and refuses to replace unfamiliar or unsupported probes", () => {
    const service = presetService("api");
    expect(edit(service, { interval: "300", timeout: "60" })).toMatchObject({ service: { probes: { readiness: { interval: 300, timeout: 60 } } } });
    for (const patch of [{ interval: "0" }, { interval: "301" }, { timeout: "61" }, { timeout: "0" }, { interval: "1.5" }]) {
      expect(edit(service, patch)).toEqual({ issue: "timing" });
    }
    expect(edit(presetService("worker"), { health: "/ready" })).toEqual({ issue: "health" });
    service.probes!.liveness = { interval: 2, timeout: 1, httpGet: { path: "/private" } };
    expect(supportedProbe(service)).toBe(false);
    expect(serviceSettings(service).health).toBe("");
    expect(edit(service, { health: "/ready" })).toEqual({ issue: "unsupported" });
    expect(service.probes!.liveness?.httpGet?.path).toBe("/private");
  });
});
