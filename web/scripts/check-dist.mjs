// Checks the production bundle in dist/ against ruling web-ui-v02 R-2 (as
// amended 2026-12-14), R-3, R-5, R-6 3 and R-11:
// - index.html: one module script by src and nothing inline (the control
//   plane adds the per-response nonce), stylesheets by href, no modulepreload;
// - no source maps, no eval, no build-only or generator-only license
//   exceptions, no development bearer session, no development API mock, no
//   bootstrap operation, no absolute build path;
// - React (vendor), UI kit (ui), entry (index), shell (shared), form helpers
//   (controls) and three route groups. The bundle guard verifies which module
//   sits in which chunk. React keeps the innerHTML code behind
//   dangerouslySetInnerHTML and <script> rendering, which the source rules
//   forbid (scripts/check-source.mjs) and Trusted Types would refuse; the UI
//   kit and the application hold no HTML sink at all;
// - exactly one <style> element is created, by react-style-singleton in the
//   UI kit, and it carries the CSP nonce (get-nonce); nothing else injects
//   styles;
// - fonts: only Pretendard subsets copied byte for byte from the pretendard
//   package, each referenced by the stylesheet as a same-origin /assets/ URL;
// - the third-party license notices travel with the bundle.
import { createHash } from "node:crypto";
import { readdirSync, readFileSync } from "node:fs";
import { join, resolve } from "node:path";

const root = "dist";
const files = readdirSync(root, { recursive: true, withFileTypes: true })
  .filter((entry) => entry.isFile())
  .map((entry) => join(entry.parentPath, entry.name).slice(root.length + 1).replaceAll("\\", "/"))
  .sort();
const failures = [];

const FONT = /^assets\/PretendardVariable\.subset\.\d+-[\w-]+\.woff2$/;
const NOTICES = /^assets\/third-party-licenses-[\w-]+\.txt$/;
const EVERYWHERE = [
  [/sourceMappingURL/, "source map reference"],
  [/\beval\s*\(|\bnew Function\s*\(/, "eval"],
  [/argparse|type-fest|lightningcss/, "build-only or generator-only license exception (R-5)"],
  [/Bearer|Authorization|dev-bearer/, "development bearer session (R-6 3)"],
  [/\/api\/v1\/bootstrap|getOnboardingStatus|bootstrapBegin|bootstrapComplete/, "bootstrap operation (R-3)"],
  // Strings only the development API mock (dev/mock) carries: its plugin
  // name, its scenario endpoint and the demo organization.
  [/codename-dev-mock|__mock\/scenario|hanbit-labs|mock-session-/, "development API mock (dev/mock)"],
  [new RegExp(resolve(".").replace(/[.*+?^${}()|[\]\\]/g, "\\$&")), "absolute build path (R-11)"],
  [/\/home\/|\/Users\/|[A-Z]:\\\\/, "absolute path (R-11)"],
];
const STRICT = [
  [/innerHTML|outerHTML|insertAdjacentHTML|document\.write|createContextualFragment|srcdoc|dangerouslySetInnerHTML/, "HTML sink"],
  [/javascript:/i, "javascript: URL"],
  [/localStorage|sessionStorage|indexedDB|document\.cookie/, "script-readable storage"],
  // Inline styles that style-src would block, or that bypass it.
  [/setAttribute\(\s*["'`]style["'`]|insertRule|adoptedStyleSheets|CSSStyleSheet/, "style injection"],
];
const STYLE_ELEMENT = /createElement\(\s*["'`]style["'`]\s*\)/g;
const CSS = [
  [/@import/i, "imported CSS"],
  [/url\(\s*['"]?\s*(https?:|\/\/|data:)/i, "external or data: URL"],
];

const html = files.filter((f) => f.endsWith(".html"));
const vendor = files.filter((f) => /^assets\/vendor-[\w-]+\.js$/.test(f));
const ui = files.filter((f) => /^assets\/ui-[\w-]+\.js$/.test(f));
const app = files.filter((f) => f.endsWith(".js") && !vendor.includes(f) && !ui.includes(f));
const css = files.filter((f) => f.endsWith(".css"));
const fonts = files.filter((f) => FONT.test(f));
const notices = files.filter((f) => NOTICES.test(f));
if (html.join() !== "index.html") failures.push(`expected only index.html, found ${html.join(", ") || "none"}`);
for (const [label, list] of [
  ["vendor chunk", vendor],
  ["UI kit chunk", ui],
  ["application entry", app.filter((file) => /^assets\/index-[\w-]+\.js$/.test(file))],
  ["stylesheet", css],
  ["license notice file", notices],
]) {
  if (list.length !== 1) failures.push(`expected one ${label}, found ${list.length}`);
}

// Keep the production output closed to unrecognized chunks. All route and
// control files are also checked against the strict application rules below.
const groups = ["index", "shared", "controls", "workloads", "activity", "settings"];
for (const group of groups.slice(1)) {
  if (app.filter((file) => file.startsWith("assets/" + group + "-")).length !== 1) {
    failures.push(`expected one ${group} chunk`);
  }
}
if (app.length !== groups.length) failures.push("unexpected application chunk list: " + app.join(", "));

const text = (file) => readFileSync(join(root, file), "utf8");
for (const file of files) {
  if (FONT.test(file)) continue; // binary; checked against the package below
  if (!/^(index\.html|assets\/[\w-]+\.(js|css))$/.test(file) && !NOTICES.test(file)) {
    failures.push(`${file}: unexpected file (source map or asset outside assets/)`);
    continue;
  }
  const body = text(file);
  const strict = app.includes(file) || ui.includes(file);
  const rules = [...EVERYWHERE, ...(strict ? STRICT : []), ...(file.endsWith(".css") ? CSS : [])];
  for (const [pattern, label] of rules) {
    if (pattern.test(body)) failures.push(`${file}: ${label}`);
  }
  // The scroll lock's <style> (react-style-singleton) is the only one, and it takes the nonce.
  const styles = body.match(STYLE_ELEMENT)?.length ?? 0;
  if (app.includes(file) && styles > 0) failures.push(`${file}: creates a <style> element`);
  if (ui.includes(file) && (styles !== 1 || !/setAttribute\(\s*["']nonce["']/.test(body))) {
    failures.push(`${file}: expected exactly one <style> element, with the CSP nonce; found ${styles}`);
  }
}

// Fonts: byte-identical copies of the package's subsets, all referenced, nothing else.
const SUBSETS = "node_modules/pretendard/dist/web/variable/woff2-dynamic-subset";
const sha = (bytes) => createHash("sha256").update(bytes).digest("hex");
const packaged = new Set(readdirSync(SUBSETS).map((f) => sha(readFileSync(join(SUBSETS, f)))));
for (const file of fonts) {
  if (!packaged.has(sha(readFileSync(join(root, file))))) failures.push(`${file}: not a file of the pretendard package`);
}
if (css.length === 1) {
  const sheet = text(css[0]);
  const urls = [...sheet.matchAll(/url\(\s*['"]?([^'")]+)['"]?\s*\)/g)].map((m) => m[1]);
  for (const url of urls) {
    if (!fonts.includes(url.replace(/^\//, ""))) failures.push(`${css[0]}: url(${url}) is not a bundled Pretendard subset`);
  }
  for (const file of fonts) {
    if (!urls.includes(`/${file}`)) failures.push(`${file}: not referenced by the stylesheet`);
  }
  for (const [, family] of sheet.matchAll(/@font-face\{[^}]*?font-family:\s*([^;}]+)/g)) {
    if (family.replace(/["']/g, "") !== "Pretendard Variable") failures.push(`${css[0]}: @font-face for ${family}`);
  }
  if (!sheet.includes("SIL Open Font License")) failures.push(`${css[0]}: the Pretendard notice is missing`);
}

// Every runtime package and stylesheet source has its notice in the notice
// file (vite.config.ts writes it).
if (notices.length === 1) {
  const body = text(notices[0]);
  for (const name of [
    "react",
    "react-dom",
    "scheduler",
    "@radix-ui/react-dialog",
    "lucide-react",
    "pretendard",
    "tailwindcss",
    "tw-animate-css",
  ]) {
    if (!new RegExp(`^${name.replace(/[/.]/g, "\\$&")} \\S+ \\(`, "m").test(body)) {
      failures.push(`${notices[0]}: no notice for ${name}`);
    }
  }
}

if (html.includes("index.html")) {
  const page = text("index.html");
  const scripts = [...page.matchAll(/<script\b([^>]*)>([^]*?)<\/script>/g)];
  if (scripts.length !== 1) failures.push(`index.html: expected one script, found ${scripts.length}`);
  for (const [, attrs, body] of scripts) {
    if (!/\btype="module"/.test(attrs) || !/\bsrc="\/assets\/index-[\w-]+\.js"/.test(attrs)) {
      failures.push(`index.html: script is not a module loaded from /assets/`);
    }
    if (body.trim()) failures.push("index.html: inline script body");
  }
  if ((page.match(/<script\b/g) ?? []).length !== scripts.length) failures.push("index.html: unterminated script tag");
  for (const [tag] of page.matchAll(/<link\b[^>]*>/g)) {
    if (!/\brel="stylesheet"/.test(tag) || !/\bhref="\/assets\/[\w-]+\.css"/.test(tag)) {
      failures.push(`index.html: unexpected link ${tag}`);
    }
  }
  if (/<style\b|\sstyle=|\son[a-z]+=|nonce=/i.test(page)) failures.push("index.html: inline style, handler or baked-in nonce");
  if (/(src|href)="(https?:)?\/\//.test(page)) failures.push("index.html: external resource");
}

if (failures.length) {
  console.error(failures.join("\n"));
  process.exit(1);
}
console.log(
  `dist ok: ${files.filter((f) => !FONT.test(f)).join(", ")} and ${fonts.length} Pretendard subsets`,
);
