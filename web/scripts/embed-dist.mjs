// Copies the production bundle (web/dist) into the Go package that embeds it
// (internal/cp/webui/dist) and writes the hash list next to it
// (internal/cp/webui/dist.sha256), as ruling web-ui-v02 R-11 requires.
//
//   node scripts/embed-dist.mjs           refresh the embedded copy (stale files go)
//   node scripts/embed-dist.mjs --check   fail unless the embedded copy and the hash
//                                         list are byte-identical to what a fresh
//                                         build produced (the CI web job runs this)
//
// `make web-dist` at the repository root runs the whole chain: npm ci, build, embed.
// The hash list uses the sha256sum format, paths relative to dist/ and sorted by
// code unit, so `cd internal/cp/webui/dist && sha256sum -c ../dist.sha256` works.
import { createHash } from "node:crypto";
import { cpSync, existsSync, mkdirSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const source = join(here, "..", "dist");
const packageDir = join(here, "..", "..", "internal", "cp", "webui");
const target = join(packageDir, "dist");
const manifest = join(packageDir, "dist.sha256");

/** Relative paths of every file under root, sorted by code unit. */
function list(root) {
  return readdirSync(root, { recursive: true, withFileTypes: true })
    .filter((entry) => entry.isFile())
    .map((entry) => join(entry.parentPath, entry.name).slice(root.length + 1).replaceAll("\\", "/"))
    .sort((a, b) => (a < b ? -1 : a > b ? 1 : 0));
}

function hashList(root, files) {
  return files
    .map((file) => `${createHash("sha256").update(readFileSync(join(root, file))).digest("hex")}  ${file}\n`)
    .join("");
}

if (!existsSync(source)) {
  console.error("web/dist does not exist; run `npm run build` first (or `make web-dist`)");
  process.exit(1);
}
const built = list(source);
if (!built.includes("index.html")) {
  console.error("web/dist has no index.html");
  process.exit(1);
}

if (process.argv.includes("--check")) {
  const failures = [];
  const embedded = existsSync(target) ? list(target) : [];
  for (const file of built) {
    if (!embedded.includes(file)) failures.push(`missing from internal/cp/webui/dist: ${file}`);
    else if (!readFileSync(join(source, file)).equals(readFileSync(join(target, file)))) failures.push(`differs: ${file}`);
  }
  for (const file of embedded) {
    if (!built.includes(file)) failures.push(`stale in internal/cp/webui/dist: ${file}`);
  }
  const expected = hashList(source, built);
  if (!existsSync(manifest) || readFileSync(manifest, "utf8") !== expected) failures.push("dist.sha256 differs from the fresh build");
  if (failures.length > 0) {
    console.error(`the committed bundle is not the build of this commit:\n${failures.join("\n")}`);
    console.error("run `make web-dist` and commit internal/cp/webui/dist and dist.sha256 with the change");
    process.exit(1);
  }
  console.log(`embedded bundle matches the build: ${built.length} files`);
} else {
  rmSync(target, { recursive: true, force: true });
  mkdirSync(target, { recursive: true });
  cpSync(source, target, { recursive: true });
  writeFileSync(manifest, hashList(target, list(target)));
  console.log(`embedded ${built.length} files into internal/cp/webui/dist`);
}
