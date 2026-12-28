// Source rules that keep the bundle inside the CSP and Trusted Types policy of
// ruling web-ui-v02 R-2 (amended 2026-12-14) and the session rules of R-1,
// R-3 and R-4. tsc and the tests cannot see these; check-dist.mjs checks the
// built files.
import { readdirSync, readFileSync } from "node:fs";
import { posix } from "node:path";
import ts from "typescript";

const runtime = JSON.parse(readFileSync("scripts/runtime-packages.json", "utf8"));

const RULES = [
  // Trusted Types: React reaches innerHTML only through this prop.
  [/dangerouslySetInnerHTML/, "dangerouslySetInnerHTML (HTML sink blocked by Trusted Types)"],
  [/\.(innerHTML|outerHTML)\b|insertAdjacentHTML|document\.write|createContextualFragment|\bsrcdoc\b|DOMParser/, "HTML sink"],
  [/\beval\s*\(|\bnew\s+Function\b|\bset(Timeout|Interval)\s*\(\s*["'`]/, "string-to-code (eval)"],
  [/javascript:/i, "javascript: URL"],
  // React 19 writes a javascript: URL into <form action> when given a function.
  [/\b(action|formAction)=\{/, "function form action (use onSubmit with ImeSafeForm)"],
  // Elements that inject script, style or other documents. Styles come from CSS files only.
  [/<(script|style|link|iframe|object|embed|base)\b/, "forbidden element"],
  // Session material never goes to script-readable storage (03 §3.5).
  [/\b(localStorage|sessionStorage|indexedDB)\b|document\.cookie/, "script-readable storage"],
  // WebSocket and EventSource need one-time tickets that v0.2 does not have (R-4).
  [/\b(XMLHttpRequest|WebSocket|EventSource)\b|sendBeacon/, "transport outside the API client"],
  // SC-11 is a static guide; bootstrap operations are install-host only (R-3).
  [/\/api\/v1\/bootstrap|getOnboardingStatus|bootstrapBegin|bootstrapComplete/, "bootstrap operation"],
];

// Rules with files that are the one allowed place for the pattern.
const SCOPED = [
  [/\bfetch\s*\(|globalThis\.fetch/, "fetch outside src/api/client.ts", ["src/api/client.ts"]],
  [/from\s+["'][^"']*dev-bearer/, "dev-bearer import outside src/session/index.ts", ["src/session/index.ts"]],
  // The CSP nonce for the Radix scroll-lock <style> is set in one place.
  [/["']get-nonce["']/, "get-nonce outside src/lib/csp-nonce.ts", ["src/lib/csp-nonce.ts"]],
  [/["']pretendard\//, "font import outside src/main.tsx", ["src/main.tsx"]],
  // The development API mock (dev/mock) is loaded by vite.config.ts in
  // `npm run dev:mock` only; application code never imports it.
  [/\b(from|import)\s*\(?\s*["'][^"']*\bdev\/mock\b/, "development API mock import (dev/mock)", []],
  [/\shref=/, "raw href (use <Link to={...}>)", ["src/router/Link.tsx"]],
];

const CSS_RULES = [
  [/url\(/i, "url() (fonts come from the Pretendard package; images are not used)"],
  // Tailwind CSS and its animation utilities are the only stylesheet imports.
  [/@import(?!\s+"(tailwindcss|tw-animate-css)"(\s+source\(none\))?;)/, "@import other than tailwindcss or tw-animate-css"],
  // The only web font is the bundled, self-hosted Pretendard that src/main.tsx imports.
  [/@font-face/, "@font-face (use the bundled Pretendard package)"],
  [/expression\s*\(/i, "CSS expression"],
];

// Runtime code may import only the packages in scripts/runtime-packages.json
// ("direct", the font by its one stylesheet) and project files (./, @/);
// tests may add vitest.
const RUNTIME_IMPORTS = new Set([
  ...runtime.direct.filter((name) => !runtime.fonts.includes(name)),
  "react/jsx-runtime",
  "react-dom/client",
  "pretendard/dist/web/variable/pretendardvariable-dynamic-subset.css",
]);
const TEST_IMPORTS = new Set(["vitest"]);

function walk(dir) {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const path = posix.join(dir, entry.name);
    return entry.isDirectory() ? walk(path) : [path];
  });
}

// Blanks every comment but keeps its line breaks, so a comment may name a
// forbidden construct to explain a rule while code that shares a line with a
// comment is still checked. The TypeScript parser tells comments from strings,
// regular expressions and JSX.
function withoutComments(file, text) {
  const blank = (comment) => comment.replace(/[^\n]/g, " ");
  if (file.endsWith(".css")) return text.replace(/\/\*[^]*?\*\//g, blank);
  const kind = file.endsWith(".tsx") ? ts.ScriptKind.TSX : ts.ScriptKind.TS;
  const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true, kind);
  const comments = new Map();
  const visit = (node) => {
    for (const range of [
      ...(ts.getLeadingCommentRanges(text, node.pos) ?? []),
      ...(ts.getTrailingCommentRanges(text, node.end) ?? []),
    ]) {
      comments.set(range.pos, range.end);
    }
    node.getChildren(source).forEach(visit);
  };
  visit(source);
  let result = "";
  let at = 0;
  for (const [pos, end] of [...comments].sort(([a], [b]) => a - b)) {
    result += text.slice(at, pos) + blank(text.slice(pos, end));
    at = end;
  }
  return result + text.slice(at);
}

const failures = [];
const files = [...walk("src"), ...walk("test")].filter((f) => /\.(ts|tsx|css)$/.test(f) && !f.endsWith(".d.ts"));

for (const file of files) {
  const text = readFileSync(file, "utf8");
  const isTest = file.startsWith("test/") || /\.test\.tsx?$/.test(file);
  const lines = withoutComments(file, text).split("\n");
  const report = (pattern, label) => {
    lines.forEach((line, i) => {
      if (pattern.test(line)) failures.push(`${file}:${i + 1}: ${label}`);
    });
  };
  if (file.endsWith(".css")) {
    for (const [pattern, label] of CSS_RULES) report(pattern, label);
    continue;
  }
  for (const [pattern, label] of RULES) report(pattern, label);
  for (const [pattern, label, allowed] of SCOPED) {
    if (!allowed.includes(file) && !(isTest && label.startsWith("dev-bearer"))) report(pattern, label);
  }
  for (const [, fromSpec, bareSpec] of text.matchAll(/\bfrom\s+["']([^"']+)["']|\bimport\s+["']([^"']+)["']/g)) {
    // Both `import x from "a"` and the side-effect form `import "a"`.
    const spec = fromSpec ?? bareSpec;
    if (spec === undefined || spec.startsWith(".") || spec.startsWith("@/")) continue;
    if (RUNTIME_IMPORTS.has(spec) || (isTest && TEST_IMPORTS.has(spec))) continue;
    failures.push(`${file}: imports ${spec}; runtime code may import only scripts/runtime-packages.json`);
  }
}

const html = readFileSync("index.html", "utf8");
for (const tag of html.match(/<script\b[^>]*>[^]*?<\/script>/g) ?? []) {
  if (!/^<script type="module" src="\/src\/main\.tsx"><\/script>$/.test(tag)) failures.push(`index.html: unexpected script ${tag}`);
}
if (/<style\b|\sstyle=|\son[a-z]+=|<link\b/i.test(html)) failures.push("index.html: inline style, handler or link");

if (failures.length) {
  console.error(failures.join("\n"));
  process.exit(1);
}
console.log(`source ok: ${files.length} files`);
