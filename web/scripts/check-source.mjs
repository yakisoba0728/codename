// Source rules that keep the bundle inside the CSP and Trusted Types policy of
// ruling web-ui-v02 R-2 and the session rules of R-1, R-3 and R-4. tsc and
// the tests cannot see these; check-dist.mjs checks the built files.
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";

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
  [/\shref=/, "raw href (use <Link to={...}>)", ["src/router/Link.tsx"]],
];

const CSS_RULES = [
  [/url\(\s*['"]?\s*(https?:|\/\/|data:)/i, "external or data: URL (CSP img-src/font-src 'self')"],
  [/@import\s+(url\()?\s*['"]?\s*(https?:|\/\/)/i, "external @import"],
  [/@font-face/, "web font"],
  [/expression\s*\(/i, "CSS expression"],
];

// Runtime code may import only React and project files; tests may add vitest.
const RUNTIME_IMPORTS = /^(react|react\/jsx-runtime|react-dom|react-dom\/client)$/;
const TEST_IMPORTS = /^(vitest)$/;

function walk(dir) {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const path = join(dir, entry.name);
    return entry.isDirectory() ? walk(path) : [path];
  });
}

const failures = [];
const files = [...walk("src"), ...walk("test")].filter((f) => /\.(ts|tsx|css)$/.test(f) && !f.endsWith(".d.ts"));

for (const file of files) {
  const text = readFileSync(file, "utf8");
  const isTest = file.startsWith("test/") || /\.test\.tsx?$/.test(file);
  const lines = text.split("\n");
  // Whole-line comments may name a forbidden construct to explain the rule.
  const report = (pattern, label) => {
    lines.forEach((line, i) => {
      if (!/^\s*(\/\/|\/?\*)/.test(line) && pattern.test(line)) failures.push(`${file}:${i + 1}: ${label}`);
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
  for (const [, spec] of text.matchAll(/\bfrom\s+["']([^"']+)["']|\bimport\s+["']([^"']+)["']/g)) {
    if (spec === undefined || spec.startsWith(".")) continue;
    if (RUNTIME_IMPORTS.test(spec) || (isTest && TEST_IMPORTS.test(spec))) continue;
    failures.push(`${file}: imports ${spec}; runtime code may import only react and react-dom`);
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
