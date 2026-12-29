import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";

// Supply the Go renderer's public pin at build time. The dev server only
// serves the web workspace and never needs access to internal/ paths.
const image = readFileSync(new URL("../internal/platform/managedpg/postgres18.txt", import.meta.url), "utf8").trim();
if (!/^docker\.io\/library\/postgres:18\.[0-9]+@sha256:[a-f0-9]{64}$/.test(image)) {
  throw new Error("Expected the pinned PostgreSQL 18 catalog image");
}

// Only public metadata is compiled into the console. The CLI remains
// responsible for signature, version, revocation and live target checks.
const templateRoot = new URL("../internal/client/cli/templatecatalog/", import.meta.url);
const hash = (data: Buffer) => "sha256:" + createHash("sha256").update(data).digest("hex");
const trust = readFileSync(new URL("verify.go", templateRoot), "utf8");
const indexData = readFileSync(new URL("catalog/index.json", templateRoot));
const expected = /^\s*digest:\s*"(sha256:[a-f0-9]{64})",/m.exec(trust)?.[1];
if (!expected || hash(indexData) !== expected) throw new Error("Template snapshot differs from the CLI content pin");

type Descriptor = { digest: string; size: number };
function templateDocument(file: string, descriptor: Descriptor) {
  const data = readFileSync(new URL("catalog/" + file, templateRoot));
  if (data.length !== descriptor.size || hash(data) !== descriptor.digest) throw new Error("Unexpected template contents");
  return JSON.parse(data.toString("utf8"));
}

const index = JSON.parse(indexData.toString("utf8"));
if (index.source !== "bundled-development" || index.version !== 1 ||
    !Array.isArray(index.revoked) || index.revoked.length || index.entries.length !== 3 ||
    !(Date.parse(index.expiresAt) > Date.parse(index.issuedAt))) throw new Error("Review the development template catalog");

const entries = ["postgresql", "uptime-kuma", "umami"].map((name) => {
  const entry = index.entries.find((row: { name: string }) => row.name === name);
  if (entry?.version !== "1.0.0") throw new Error("Review the template input contract");
  const manifest = templateDocument(name + ".manifest.json", entry.manifest);
  const { metadata, spec } = templateDocument(name + ".json", manifest.layers[0]);
  const { minResources: minimum, runtime, os, arch, topology } = spec.requires;
  if (metadata.name !== name || metadata.version !== entry.version || runtime !== "docker" ||
      os !== "linux" || arch.join(",") !== "amd64" || topology !== "single-server") throw new Error("Unsupported template target");
  return { name, title: metadata.title, version: entry.version, digest: entry.manifest.digest, minimum };
});

export const catalog = {
  __CODENAME_POSTGRES_18__: JSON.stringify(image),
  __CODENAME_TEMPLATES__: JSON.stringify({ issuedAt: index.issuedAt, expiresAt: index.expiresAt, entries }),
};
