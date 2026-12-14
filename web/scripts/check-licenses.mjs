// Dependency and license policy for web/ (ruling web-ui-v02 R-5 and its
// 2026-12-14 supplement, docs/design/11-risk-legal.md §3.2):
// - runtime dependencies are exactly react and react-dom (scheduler comes
//   with react-dom); everything else is a devDependency;
// - every version is pinned exactly and resolved from the npm registry with
//   an integrity hash;
// - every package carries a license the repository allows for Go modules, or
//   is one of the reviewed generator-only exceptions at its exact version;
// - the running Node matches .nvmrc, because builds must be reproducible.
import { readFileSync } from "node:fs";

const ALLOWED = new Set(["Apache-2.0", "BSD-2-Clause", "BSD-3-Clause", "ISC", "MIT"]);
// Generator-only packages pulled in by openapi-typescript; none reach dist/
// (check-dist.mjs). A version change needs a new review.
const REVIEWED = new Map([
  ["node_modules/argparse@2.0.1", "Python-2.0: permissive PSF terms, CLI parser inside js-yaml"],
  ["node_modules/type-fest@4.41.0", "(MIT OR CC0-1.0): MIT is chosen"],
]);
const RUNTIME_DIRECT = ["react", "react-dom"];
const RUNTIME_LOCKED = new Set(["node_modules/react", "node_modules/react-dom", "node_modules/scheduler"]);

const pkg = JSON.parse(readFileSync("package.json", "utf8"));
const lock = JSON.parse(readFileSync("package-lock.json", "utf8"));
const failures = [];

const nvmrc = readFileSync(".nvmrc", "utf8").trim().replace(/^v/, "");
if (!/^\d+\.\d+\.\d+$/.test(nvmrc)) failures.push(`.nvmrc: ${nvmrc} is not an exact version`);
if (process.version !== `v${nvmrc}`) failures.push(`node ${process.version} does not match .nvmrc ${nvmrc}`);

const runtime = Object.keys(pkg.dependencies ?? {}).sort();
if (runtime.join(",") !== RUNTIME_DIRECT.join(",")) {
  failures.push(`runtime dependencies must be exactly ${RUNTIME_DIRECT.join(", ")}; found ${runtime.join(", ") || "none"}`);
}
for (const [name, version] of Object.entries({ ...pkg.dependencies, ...pkg.devDependencies })) {
  if (!/^\d+\.\d+\.\d+$/.test(version)) failures.push(`${name}: version ${version} is not exact`);
}

let packages = 0;
for (const [path, entry] of Object.entries(lock.packages)) {
  if (path === "") continue;
  packages++;
  if (!entry.dev && !RUNTIME_LOCKED.has(path)) failures.push(`${path}: shipped at runtime but not react, react-dom or scheduler`);
  if (entry.dev && RUNTIME_LOCKED.has(path)) failures.push(`${path}: expected as a runtime dependency`);
  if (!entry.integrity || !entry.resolved?.startsWith("https://registry.npmjs.org/")) {
    failures.push(`${path}: missing registry integrity`);
  }
  if (REVIEWED.has(`${path}@${entry.version}`)) continue;
  // An AND expression needs every part allowed. OR expressions are a license
  // choice and go through REVIEWED instead.
  const parts = (entry.license ?? "").replace(/^\((.*)\)$/, "$1").split(/\s+AND\s+/);
  if (parts.every((part) => ALLOWED.has(part))) continue;
  failures.push(`${path}@${entry.version}: license ${entry.license ?? "missing"} is not allowed`);
}
for (const key of REVIEWED.keys()) {
  const [path, version] = key.split(/@(?=[^@]+$)/);
  if (lock.packages[path] && lock.packages[path].version !== version) {
    failures.push(`${path}: reviewed at ${version}, locked at ${lock.packages[path].version}; review again`);
  }
}

if (failures.length) {
  console.error(failures.join("\n"));
  process.exit(1);
}
console.log(`licenses ok: ${packages} packages, runtime: ${[...RUNTIME_LOCKED].map((p) => p.slice(13)).join(", ")}`);
