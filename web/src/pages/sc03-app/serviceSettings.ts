import type { Schemas } from "@/api/types";
import { isHealthPath, portNumber } from "@/lib/cli";

export type Service = Schemas["ApplicationService"];
export type Variable = { id: number; kind: "add" | "set" | "remove"; key: string; value: string; empty?: boolean };
export interface ServiceSettings {
  port: string;
  health: string;
  interval: string;
  timeout: string;
  cpu: string;
  memory: string;
  /** Only operator edits. Never hydrate values or secret references from GET. */
  variables: Variable[];
}

export type ServiceIssue = "port" | "health" | "timing" | "invalidCpu" | "invalidMemory" | "invalidKey" | "invalidValue" |
  "duplicateKey" | "tooMany" | "tooLarge" | "unsupported" | "dockerOnly" | "missingValue";
type Field = "port" | "health" | "interval" | "timeout" | "cpu" | "memory" | "variables";

export interface ServiceChange {
  field: Field;
  before: string | number;
  after: string | number;
}

type Issue = { issue: ServiceIssue };
type ChangeResult = { service: Service; changes: ServiceChange[] } | Issue;
const byteLength = (value: string) => new TextEncoder().encode(value).length;

export function validCpu(value: string) {
  if (value.length > 20 || !/^[0-9]+m?$/.test(value)) return false;
  const millis = value.endsWith("m") ? Number(value.slice(0, -1)) : Number(value) * 1000;
  return millis >= 1 && millis <= 1_024_000;
}

const units = { Ki: 1024, Mi: 1024 ** 2, Gi: 1024 ** 3 };

export function validMemory(value: string) {
  const parts = /^([0-9]+)(Ki|Mi|Gi)?$/.exec(value);
  if (!parts || value.length > 20) return false;
  const bytes = Number(parts[1]) * (parts[2] ? units[parts[2] as keyof typeof units] : 1);
  return bytes >= 6 * units.Mi && bytes <= 1024 ** 5;
}

const reserved = new Set(["PATH", "HOME", "SHELL", "ENV", "BASH_ENV", "IFS"]);
// Keep in sync with work.ValidPublicVariable and DockerStack.Valid.
const sensitive = /PASSWORD|PASSWD|PASSPHRASE|SECRET|TOKEN|CREDENTIAL|AUTH|COOKIE|PRIVATE|ACCESS_?KEY|API_?KEY|CONNECTION_?STRING|DATABASE_?URL|(?:^|_)(?:DSN|PWD|KEY|PASS)(?:_|$)/;

export function publicKey(key: string): boolean {
  return /^[A-Z_][A-Z0-9_]{0,63}$/.test(key) && !reserved.has(key) &&
    !/^(?:CODENAME_|LD_|DYLD_)/.test(key) && !key.endsWith("_FILE") && !sensitive.test(key);
}

export function publicValue(value: string): boolean {
  return byteLength(value) <= 8192 && !/[\p{Cc}\p{Cs}]/u.test(value) &&
    !value.includes("://") && !/-----begin|^\s*(?:bearer|basic)\s+/i.test(value);
}

export function editableKeys(service: Service) {
  return Object.entries(service.env ?? {}).flatMap(([key, value]) =>
    publicKey(key) && typeof value === "string" && publicValue(value) && !Object.hasOwn(service.secretDelivery ?? {}, key)
      ? [key] : []);
}

function applyVariables(service: Service, edits: readonly Variable[]): { env: Service["env"]; changed: string[] } | Issue {
  const existing = service.env ?? {};
  const env = new Map(Object.entries(existing));
  const editable = new Set(editableKeys(service));
  const touched = new Set<string>();
  const changed: string[] = [];
  for (const { kind, key, value, empty } of edits) {
    if (!publicKey(key)) return { issue: "invalidKey" };
    if (touched.has(key) || (kind === "add" ? Object.hasOwn(existing, key) || Object.hasOwn(service.secretDelivery ?? {}, key)
      : !editable.has(key))) return { issue: "duplicateKey" };
    touched.add(key);
    if (kind === "remove") {
      env.delete(key);
      changed.push("-" + key);
    } else {
      if (!value && !empty) return { issue: "missingValue" };
      if (!publicValue(value) || (empty && value)) return { issue: "invalidValue" };
      if (existing[key] !== value) changed.push((kind === "add" ? "+" : "~") + key);
      env.set(key, value);
    }
  }
  if (env.size > 128) return { issue: "tooMany" };
  let total = 0;
  for (const [key, value] of env) {
    if (typeof value === "string" && key !== "CODENAME_COMPOSE_PROJECT") total += byteLength(key) + byteLength(value);
  }
  if (total > 64 * 1024) return { issue: "tooLarge" };
  return { env: env.size ? Object.fromEntries(env) : undefined, changed };
}

export function singlePort(service: Service) {
  const port = service.ports?.length === 1 ? service.ports[0] : undefined;
  return port && (port.protocol === "tcp" || port.protocol === "http") &&
    Number.isInteger(port.port) && portNumber(String(port.port)) ? port : undefined;
}

function validTiming(interval: string, timeout: string) {
  return /^[1-9][0-9]{0,2}$/.test(interval) && Number(interval) <= 300 &&
    /^[1-9][0-9]?$/.test(timeout) && Number(timeout) <= 60;
}

function knownFields(object: object, names: string[]) {
  return Object.keys(object).every((name) => names.includes(name));
}

/** The server currently rejects liveness/startup probes. Never replace a
 * richer or unrecognized read model with the subset the form understands. */
export function supportedProbe(service: Service) {
  const { probes } = service;
  if (probes === undefined) return true;
  const probe = probes?.readiness;
  return singlePort(service)?.protocol === "http" && !!probe?.httpGet &&
    knownFields(probes, ["readiness"]) && knownFields(probe, ["interval", "timeout", "httpGet"]) &&
    knownFields(probe.httpGet, ["path"]) && isHealthPath(probe.httpGet.path) &&
    Number.isInteger(probe.interval) && Number.isInteger(probe.timeout) &&
    validTiming(String(probe.interval), String(probe.timeout));
}

export function editableLimits(service: Service) {
  const { resources } = service;
  if (resources === undefined) return true;
  if (!resources || !knownFields(resources, ["limits"])) return false;
  const limits = resources.limits;
  return !!limits && knownFields(limits, ["cpu", "memory"]) &&
    (limits.cpu === undefined || (typeof limits.cpu === "string" && validCpu(limits.cpu))) &&
    (limits.memory === undefined || (typeof limits.memory === "string" && validMemory(limits.memory)));
}

export function serviceSettings(service: Service): ServiceSettings {
  const probe = supportedProbe(service) ? service.probes?.readiness : undefined;
  const limits = editableLimits(service) ? service.resources?.limits : undefined;
  return {
    port: String(singlePort(service)?.port ?? ""),
    health: probe?.httpGet?.path ?? "", interval: String(probe?.interval ?? 10), timeout: String(probe?.timeout ?? 3),
    cpu: limits?.cpu ?? "", memory: limits?.memory ?? "", variables: [],
  };
}

export function updateService(current: Service, values: ServiceSettings, docker: boolean): ChangeResult {
  const { port, health, interval, timeout, memory, cpu, variables } = values;
  if (!supportedProbe(current)) return { issue: "unsupported" };
  const service = { ...current };
  const changes: ServiceChange[] = [];
  const original = serviceSettings(current);
  const backend = singlePort(current);
  if (port !== original.port) {
    if (!backend || !portNumber(port)) return { issue: "port" };
    service.ports = [{ ...backend, port: Number(port) }];
    changes.push({ field: "port", before: original.port, after: port });
  }
  if (health && (backend?.protocol !== "http" || !isHealthPath(health))) return { issue: "health" };
  if (health && !validTiming(interval, timeout)) return { issue: "timing" };
  if (health !== original.health || (health && (interval !== original.interval || timeout !== original.timeout))) {
    if (health) {
      service.probes = { readiness: { httpGet: { path: health }, interval: Number(interval), timeout: Number(timeout) } };
    } else {
      delete service.probes;
    }
    if (health !== original.health) changes.push({ field: "health", before: original.health, after: health });
    if (health && interval !== original.interval) changes.push({ field: "interval", before: original.interval, after: interval });
    if (health && timeout !== original.timeout) changes.push({ field: "timeout", before: original.timeout, after: timeout });
  }
  if (cpu !== original.cpu || memory !== original.memory) {
    if (!docker) return { issue: "dockerOnly" };
    if (!editableLimits(current)) return { issue: "unsupported" };
    if (cpu && !validCpu(cpu)) return { issue: "invalidCpu" };
    if (memory && !validMemory(memory)) return { issue: "invalidMemory" };
    if (cpu || memory) service.resources = { limits: { ...(cpu ? { cpu } : {}), ...(memory ? { memory } : {}) } };
    else delete service.resources;
    if (cpu !== original.cpu) changes.push({ field: "cpu", before: original.cpu, after: cpu });
    if (memory !== original.memory) changes.push({ field: "memory", before: original.memory, after: memory });
  }
  if (variables.length) {
    if (!docker) return { issue: "dockerOnly" };
    const applied = applyVariables(current, variables);
    if ("issue" in applied) return applied;
    if (applied.changed.length) {
      if (applied.env) service.env = applied.env;
      else delete service.env;
      changes.push({ field: "variables", before: "", after: applied.changed.join(", ") });
    }
  }
  return { service, changes };
}
