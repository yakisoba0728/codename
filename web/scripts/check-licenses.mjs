// Dependency and license policy for web/ (ruling web-ui-v02 R-5 and its
// 2026-12-14 supplements, docs/design/11-risk-legal.md §3.2):
// - runtime dependencies are exactly the "direct" list of
//   scripts/runtime-packages.json, and the lock file's runtime packages are
//   exactly its react, ui and fonts lists, each in a single top-level copy;
//   everything else is a devDependency;
// - every version is pinned exactly and resolved from the npm registry with
//   an integrity hash;
// - every package carries a license the repository allows for Go modules, or
//   is one of the reviewed exceptions below at its exact version;
// - the running Node matches .nvmrc, because builds must be reproducible.
import { readFileSync } from "node:fs";

const ALLOWED = new Set(["Apache-2.0", "BSD-2-Clause", "BSD-3-Clause", "ISC", "MIT"]);

// Reviewed exceptions by lock path and exact version. A version change needs a
// new review; check-dist.mjs confirms that the build-only ones stay out of dist/.
const LIGHTNINGCSS_PLATFORMS = [
  "",
  "-android-arm64",
  "-darwin-arm64",
  "-darwin-x64",
  "-freebsd-x64",
  "-linux-arm-gnueabihf",
  "-linux-arm64-gnu",
  "-linux-arm64-musl",
  "-linux-x64-gnu",
  "-linux-x64-musl",
  "-win32-arm64-msvc",
  "-win32-x64-msvc",
];
const REVIEWED = new Map([
  // Generator-only, pulled in by openapi-typescript (ruling 5).
  ["node_modules/argparse@2.0.1", "Python-2.0: permissive PSF terms, CLI parser inside js-yaml"],
  ["node_modules/type-fest@4.41.0", "(MIT OR CC0-1.0): MIT is chosen"],
  // Build-only CSS engine that Tailwind CSS v4 requires, with its platform
  // binaries (2026-12-14 second supplement).
  ...LIGHTNINGCSS_PLATFORMS.map((suffix) => [
    `node_modules/lightningcss${suffix}@1.33.0`,
    "MPL-2.0: Tailwind CSS build step only; nothing of it reaches dist/",
  ]),
  // TypeScript helpers that react-remove-scroll (the Radix scroll lock) ships
  // with; the build-only copy sits inside Tailwind's WebAssembly fallback.
  ["node_modules/tslib@2.9.1", "0BSD: zero-clause BSD, no conditions; runtime helper of react-remove-scroll"],
  ["node_modules/@tailwindcss/oxide-wasm32-wasi/node_modules/tslib@2.8.1", "0BSD: build-only, inside Tailwind's fallback"],
  // The one bundled font, self-hosted under font-src 'self'.
  ["node_modules/pretendard@1.3.9", "OFL-1.1: Pretendard font files only, notice kept in the stylesheet"],
]);

const runtime = JSON.parse(readFileSync("scripts/runtime-packages.json", "utf8"));
const RUNTIME_NAMES = new Set([...runtime.react, ...runtime.ui, ...runtime.fonts]);
const TYPES_ONLY = new Set(runtime.typesOnly);

const pkg = JSON.parse(readFileSync("package.json", "utf8"));
const lock = JSON.parse(readFileSync("package-lock.json", "utf8"));
const failures = [];

const nvmrc = readFileSync(".nvmrc", "utf8").trim().replace(/^v/, "");
if (!/^\d+\.\d+\.\d+$/.test(nvmrc)) failures.push(`.nvmrc: ${nvmrc} is not an exact version`);
if (process.version !== `v${nvmrc}`) failures.push(`node ${process.version} does not match .nvmrc ${nvmrc}`);

const direct = Object.keys(pkg.dependencies ?? {}).sort();
const expectedDirect = [...runtime.direct].sort();
if (direct.join(",") !== expectedDirect.join(",")) {
  failures.push(`runtime dependencies must be exactly ${expectedDirect.join(", ")}; found ${direct.join(", ") || "none"}`);
}
for (const [name, version] of Object.entries({ ...pkg.dependencies, ...pkg.devDependencies, ...pkg.overrides })) {
  if (!/^\d+\.\d+\.\d+$/.test(version)) failures.push(`${name}: version ${version} is not exact`);
}

let packages = 0;
const seenRuntime = new Set();
for (const [path, entry] of Object.entries(lock.packages)) {
  if (path === "") continue;
  packages++;
  const name = path.slice(path.lastIndexOf("node_modules/") + "node_modules/".length);
  // devOptional: a devDependency that is also an optional peer of a runtime
  // package (Radix declares @types/react so); type declarations only.
  if (entry.devOptional) {
    if (!TYPES_ONLY.has(name)) failures.push(`${path}: optional peer of a runtime package but not a reviewed types-only package`);
  } else if (!entry.dev) {
    if (!RUNTIME_NAMES.has(name)) failures.push(`${path}: shipped at runtime but not in scripts/runtime-packages.json`);
    else if (path !== `node_modules/${name}`) failures.push(`${path}: a second copy of a runtime package`);
    else seenRuntime.add(name);
  } else if (RUNTIME_NAMES.has(name) && path === `node_modules/${name}`) {
    failures.push(`${path}: expected as a runtime dependency`);
  }
  // Bundled dependencies come inside their parent's tarball, whose integrity covers them.
  if (!entry.inBundle && (!entry.integrity || !entry.resolved?.startsWith("https://registry.npmjs.org/"))) {
    failures.push(`${path}: missing registry integrity`);
  }
  if (REVIEWED.has(`${path}@${entry.version}`)) continue;
  // An AND expression needs every part allowed. OR expressions are a license
  // choice and go through REVIEWED instead.
  const parts = (entry.license ?? "").replace(/^\((.*)\)$/, "$1").split(/\s+AND\s+/);
  if (parts.every((part) => ALLOWED.has(part))) continue;
  failures.push(`${path}@${entry.version}: license ${entry.license ?? "missing"} is not allowed`);
}
for (const name of RUNTIME_NAMES) {
  if (!seenRuntime.has(name)) failures.push(`scripts/runtime-packages.json: ${name} is not a runtime package in the lock file`);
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
console.log(`licenses ok: ${packages} packages, ${seenRuntime.size} at runtime (${[...runtime.react, ...runtime.fonts].join(", ")} and the UI kit)`);
