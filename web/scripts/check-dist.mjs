// Checks the production bundle in dist/ against ruling web-ui-v02 R-2, R-3,
// R-5, R-6 3 and R-11:
// - index.html: one module script by src and nothing inline (the control
//   plane adds the per-response nonce), stylesheets by href, no modulepreload;
// - no source maps, no eval, no generator-only license exceptions, no
//   development bearer session, no bootstrap operation, no absolute build path;
// - the application chunk holds no HTML sink. React's own chunk (vendor-*.js)
//   keeps the innerHTML code behind dangerouslySetInnerHTML and <script>
//   rendering, which the source rules forbid (scripts/check-source.mjs) and
//   Trusted Types would refuse; the bundle guard in vite.config.ts verified
//   that only react, react-dom and scheduler are in that chunk.
import { readdirSync, readFileSync } from "node:fs";
import { join, resolve } from "node:path";

const root = "dist";
const files = readdirSync(root, { recursive: true, withFileTypes: true })
  .filter((entry) => entry.isFile())
  .map((entry) => join(entry.parentPath, entry.name).slice(root.length + 1).replaceAll("\\", "/"))
  .sort();
const failures = [];

const EVERYWHERE = [
  [/sourceMappingURL/, "source map reference"],
  [/\beval\s*\(|\bnew Function\s*\(/, "eval"],
  [/argparse|type-fest/, "generator-only license exception (R-5)"],
  [/Bearer|Authorization|dev-bearer/, "development bearer session (R-6 3)"],
  [/\/api\/v1\/bootstrap|getOnboardingStatus|bootstrapBegin|bootstrapComplete/, "bootstrap operation (R-3)"],
  [new RegExp(resolve(".").replace(/[.*+?^${}()|[\]\\]/g, "\\$&")), "absolute build path (R-11)"],
  [/\/home\/|\/Users\/|[A-Z]:\\\\/, "absolute path (R-11)"],
];
const APP_ONLY = [
  [/innerHTML|outerHTML|insertAdjacentHTML|document\.write|createContextualFragment|srcdoc|dangerouslySetInnerHTML/, "HTML sink"],
  [/javascript:/i, "javascript: URL"],
  [/localStorage|sessionStorage|indexedDB|document\.cookie/, "script-readable storage"],
];
const CSS = [[/url\(\s*['"]?\s*(https?:|\/\/|data:)|@import|@font-face/i, "external, data: or imported CSS resource"]];

const html = files.filter((f) => f.endsWith(".html"));
const vendor = files.filter((f) => /^assets\/vendor-[\w-]+\.js$/.test(f));
const app = files.filter((f) => f.endsWith(".js") && !vendor.includes(f));
if (html.join() !== "index.html") failures.push(`expected only index.html, found ${html.join(", ") || "none"}`);
if (vendor.length !== 1) failures.push(`expected one vendor chunk, found ${vendor.length}`);
if (app.length !== 1) failures.push(`expected one application chunk, found ${app.length}`);

for (const file of files) {
  if (!/^(index\.html|assets\/[\w-]+\.(js|css))$/.test(file)) {
    failures.push(`${file}: unexpected file (source map or asset outside assets/)`);
    continue;
  }
  const text = readFileSync(join(root, file), "utf8");
  const rules = [...EVERYWHERE, ...(app.includes(file) ? APP_ONLY : []), ...(file.endsWith(".css") ? CSS : [])];
  for (const [pattern, label] of rules) {
    if (pattern.test(text)) failures.push(`${file}: ${label}`);
  }
}

if (html.includes("index.html")) {
  const text = readFileSync(join(root, "index.html"), "utf8");
  const scripts = [...text.matchAll(/<script\b([^>]*)>([^]*?)<\/script>/g)];
  if (scripts.length !== 1) failures.push(`index.html: expected one script, found ${scripts.length}`);
  for (const [, attrs, body] of scripts) {
    if (!/\btype="module"/.test(attrs) || !/\bsrc="\/assets\/[\w-]+\.js"/.test(attrs)) {
      failures.push(`index.html: script is not a module loaded from /assets/`);
    }
    if (body.trim()) failures.push("index.html: inline script body");
  }
  if ((text.match(/<script\b/g) ?? []).length !== scripts.length) failures.push("index.html: unterminated script tag");
  for (const [tag] of text.matchAll(/<link\b[^>]*>/g)) {
    if (!/\brel="stylesheet"/.test(tag) || !/\bhref="\/assets\/[\w-]+\.css"/.test(tag)) {
      failures.push(`index.html: unexpected link ${tag}`);
    }
  }
  if (/<style\b|\sstyle=|\son[a-z]+=|nonce=/i.test(text)) failures.push("index.html: inline style, handler or baked-in nonce");
  if (/(src|href)="(https?:)?\/\//.test(text)) failures.push("index.html: external resource");
}

if (failures.length) {
  console.error(failures.join("\n"));
  process.exit(1);
}
console.log(`dist ok: ${files.join(", ")}`);
