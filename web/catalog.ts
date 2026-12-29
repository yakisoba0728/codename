import { readFileSync } from "node:fs";

// Supply the Go renderer's public pin at build time. The dev server only
// serves the web workspace and never needs access to internal/ paths.
const image = readFileSync(new URL("../internal/platform/managedpg/postgres18.txt", import.meta.url), "utf8").trim();
if (!/^docker\.io\/library\/postgres:18\.[0-9]+@sha256:[a-f0-9]{64}$/.test(image)) {
  throw new Error("Expected the pinned PostgreSQL 18 catalog image");
}

export const catalog = { __CODENAME_POSTGRES_18__: JSON.stringify(image) };
