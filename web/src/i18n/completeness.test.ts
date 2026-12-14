import { describe, expect, it } from "vitest";
import { BASE_KEYS, MESSAGES } from "./messages";

type Table = { ko: Record<string, string>; en: Record<string, string> };

const screenModules = import.meta.glob<{ messages: Table }>("./screens/*.ts", { eager: true });

// name → table. The shared table is rebuilt from BASE_KEYS because messages.ts does not export it.
const TABLES: Record<string, Table> = {
  shared: {
    ko: Object.fromEntries(BASE_KEYS.map((key) => [key, (MESSAGES.ko as Record<string, string>)[key] ?? ""])),
    en: Object.fromEntries(BASE_KEYS.map((key) => [key, (MESSAGES.en as Record<string, string>)[key] ?? ""])),
  },
  ...Object.fromEntries(Object.entries(screenModules).map(([path, mod]) => [path, mod.messages])),
};

const sources = import.meta.glob<string>("/src/**/*.{ts,tsx}", { query: "?raw", import: "default", eager: true });
const appSources = Object.entries(sources)
  .filter(([path]) => !path.startsWith("/src/i18n/") && !/\.test\.tsx?$/.test(path))
  .map(([, text]) => text);

// Keys whose text is a machine value and so is the same in both languages.
const MACHINE_VALUES: ReadonlySet<string> = new Set<string>([
  "app.name", // product name
  "overview.readyOfTotal", // Kubernetes-style "n / m Ready" column value
  "appDetail.sourceGit", // "Git {ref} · {context}": ref and context are machine values
  "appDetail.readinessProbe", // "readiness {path}": probe kind and path as the API returns them
  "appDetail.oomKilled", // Kubernetes termination reason
  "server.cpu", // metric name
  "security.moreScopes", // "+{count}" overflow marker
  "changePlan.approval.mfa", // approval kind code
  "approvals.kind.mfa", // approval kind code
  "domains.tls.edge.name", // tls mode code
  "domains.tls.tunnel.name", // tls mode with provider name
  "domains.tls.tunnel.certificate", // provider certificate product name
  "secrets.versionValue", // "v{version}" version label
]);

const placeholders = (text: string): string[] => [...text.matchAll(/\{(\w+)\}/g)].map((m) => m[1] ?? "").sort();
const entries = Object.entries(TABLES).flatMap(([table, { ko, en }]) =>
  Object.keys(ko).map((key) => ({ table, key, ko: ko[key] ?? "", en: en[key] ?? "" })),
);

describe("i18n completeness", () => {
  it("covers every key of the merged table", () => {
    expect(entries.map((e) => e.key).sort()).toEqual(Object.keys(MESSAGES.ko).sort());
  });

  it("uses the same placeholders in Korean and English", () => {
    for (const { key, ko, en } of entries) {
      expect(placeholders(en), `${key}: placeholders differ between ko and en`).toEqual(placeholders(ko));
    }
  });

  it("has no unused keys", () => {
    const prefixes = new Set<string>();
    for (const text of appSources) {
      for (const m of text.matchAll(/\bt\(`([a-zA-Z0-9_.]+)\$\{/g)) prefixes.add(m[1] ?? "");
    }
    const used = (key: string): boolean =>
      [...prefixes].some((prefix) => key.startsWith(prefix)) ||
      appSources.some((text) => text.includes(`"${key}"`) || text.includes(`'${key}'`) || text.includes(`\`${key}\``));
    const unused = entries.filter(({ key }) => !used(key)).map(({ table, key }) => `${table}: ${key}`);
    expect(unused, "unused keys; delete them from both ko and en").toEqual([]);
  });

  it("keeps the copy rules", () => {
    const problems: string[] = [];
    for (const { key, ko, en } of entries) {
      if (ko.length === 0 || en.length === 0) problems.push(`${key}: empty text`);
      if (ko !== ko.trim() || en !== en.trim()) problems.push(`${key}: leading or trailing space`);
      if (ko === en && !MACHINE_VALUES.has(key)) problems.push(`${key}: ko equals en and is not a listed machine value`);
      if (ko.endsWith(".") && !ko.endsWith("다.")) problems.push(`${key}: ko sentence must end with 다.: ${ko}`);
    }
    expect(problems).toEqual([]);
  });
});
