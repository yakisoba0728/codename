// A small DOM accessibility checker (NFR-014 / F-UX-004). No dependency: it only
// uses DOM APIs, so it runs against whatever the tests render. Each violation is
// "<rule>: <selector-ish hint>"; `test/setup.ts` fails the test that produced one.
import { expect } from "vitest";

export type Rule =
  | "multiple-h1"
  | "heading-level"
  | "table-caption"
  | "th-scope"
  | "accessible-name"
  | "field-label"
  | "duplicate-id"
  | "missing-idref"
  | "img-alt"
  | "svg-name"
  | "tabindex"
  | "aria-hidden-focus";

/**
 * Violations that cannot be fixed yet, keyed by test file basename. Remove an
 * entry as soon as the owner fixes it. Every entry needs a TODO(a11y) comment
 * naming the file to fix and the fix.
 */
export const KNOWN_VIOLATIONS: Readonly<Record<string, readonly Rule[]>> = {};

export function knownRules(testFile: string): readonly Rule[] {
  return KNOWN_VIOLATIONS[testFile] ?? [];
}

const NAMED_CONTROLS = 'button, a[href], [role="button"], [role="link"], [role="menuitem"], [role="tab"]';
const FOCUSABLE = [
  "a[href]",
  "button:not([disabled])",
  'input:not([disabled]):not([type="hidden"])',
  "select:not([disabled])",
  "textarea:not([disabled])",
  '[tabindex]:not([tabindex="-1"])',
  '[contenteditable="true"]',
].join(", ");
const BUTTON_INPUT_TYPES = new Set(["button", "submit", "reset", "image"]);

function hint(el: Element): string {
  const id = el.id ? `#${el.id}` : "";
  const role = el.getAttribute("role");
  const cls = el.classList.length > 0 ? `.${[...el.classList].slice(0, 2).join(".")}` : "";
  const text = (el.textContent ?? "").trim().replace(/\s+/g, " ").slice(0, 30);
  return `${el.localName}${id}${role ? `[role=${role}]` : ""}${cls}${text ? ` "${text}"` : ""}`;
}

function tokens(value: string | null): string[] {
  return (value ?? "").split(/\s+/).filter(Boolean);
}

function hasText(value: string | null): boolean {
  return (value ?? "").trim() !== "";
}

export function a11yViolations(root: ParentNode): string[] {
  const out: string[] = [];
  const add = (rule: Rule, el: Element, detail = "") => out.push(`${rule}: ${hint(el)}${detail}`);

  const ids = new Map<string, number>();
  for (const el of root.querySelectorAll("[id]")) ids.set(el.id, (ids.get(el.id) ?? 0) + 1);
  const resolve = (id: string) => root.querySelector(`[id="${CSS.escape(id)}"]`);
  const labelledText = (el: Element): boolean =>
    tokens(el.getAttribute("aria-labelledby")).some((id) => hasText(resolve(id)?.textContent ?? null));

  // Headings: one h1, no skipped level in document order.
  const headings = [...root.querySelectorAll("h1, h2, h3, h4, h5, h6")];
  for (const h of headings.filter((el) => el.localName === "h1").slice(1)) add("multiple-h1", h);
  let previous = 0;
  for (const h of headings) {
    const level = Number(h.localName.slice(1));
    if (previous > 0 && level > previous + 1) add("heading-level", h, ` (h${previous} -> h${level})`);
    previous = level;
  }

  // Tables.
  for (const table of root.querySelectorAll("table")) {
    const caption = [...table.children].find((c) => c.localName === "caption");
    if (!caption || !hasText(caption.textContent)) add("table-caption", table);
  }
  for (const th of root.querySelectorAll("thead th")) {
    if (th.getAttribute("scope") !== "col") add("th-scope", th);
  }

  // Accessible names of interactive controls.
  for (const el of root.querySelectorAll(NAMED_CONTROLS)) {
    const named =
      hasText(el.textContent) ||
      hasText(el.getAttribute("aria-label")) ||
      labelledText(el) ||
      hasText(el.getAttribute("title")) ||
      [...el.querySelectorAll("img[alt], [aria-label]")].some(
        (inner) => hasText(inner.getAttribute("alt")) || hasText(inner.getAttribute("aria-label")),
      );
    if (!named) add("accessible-name", el);
  }

  // Form fields.
  const labelFor = new Set([...root.querySelectorAll("label[for]")].map((l) => l.getAttribute("for")));
  for (const el of root.querySelectorAll("input, select, textarea")) {
    const type = el.getAttribute("type")?.toLowerCase() ?? "";
    if (type === "hidden") continue;
    if (el.localName === "input" && BUTTON_INPUT_TYPES.has(type)) {
      if (!hasText(el.getAttribute("value")) && !hasText(el.getAttribute("aria-label")) && !labelledText(el)) {
        add("accessible-name", el);
      }
      continue;
    }
    const labelled =
      (el.id !== "" && labelFor.has(el.id)) ||
      el.closest("label") !== null ||
      hasText(el.getAttribute("aria-label")) ||
      labelledText(el);
    if (!labelled) add("field-label", el);
  }

  // ids and the references to them.
  for (const [id, count] of ids) {
    if (count > 1) out.push(`duplicate-id: #${id} (${count}x)`);
  }
  const refs: [string, string][] = [
    ["[aria-labelledby]", "aria-labelledby"],
    ["[aria-describedby]", "aria-describedby"],
    ["[aria-controls]", "aria-controls"],
    ["label[for]", "for"],
  ];
  for (const [selector, attribute] of refs) {
    for (const el of root.querySelectorAll(selector)) {
      for (const id of tokens(el.getAttribute(attribute))) {
        if (!resolve(id)) add("missing-idref", el, ` ${attribute}="${id}"`);
      }
    }
  }

  // Images and svgs.
  for (const img of root.querySelectorAll("img")) {
    if (!img.hasAttribute("alt")) add("img-alt", img);
  }
  for (const svg of root.querySelectorAll("svg")) {
    if (svg.parentElement?.closest("svg") || svg.closest('[aria-hidden="true"]')) continue;
    const named =
      hasText(svg.getAttribute("aria-label")) ||
      labelledText(svg) ||
      hasText(svg.querySelector(":scope > title")?.textContent ?? null);
    if (svg.getAttribute("role") !== "img" || !named) add("svg-name", svg);
  }

  // Keyboard order.
  for (const el of root.querySelectorAll("[tabindex]")) {
    if (Number(el.getAttribute("tabindex")) > 0) add("tabindex", el, ` tabindex=${el.getAttribute("tabindex")}`);
  }
  for (const el of root.querySelectorAll('[aria-hidden="true"]')) {
    if (el.matches(FOCUSABLE) || el.querySelector(FOCUSABLE)) add("aria-hidden-focus", el);
  }

  return out;
}

/** Throws the violations of `root` that the running test file has not listed in KNOWN_VIOLATIONS. */
export function assertAccessible(root: ParentNode): void {
  const testFile = (expect.getState().testPath ?? "").split("/").pop() ?? "";
  const known = knownRules(testFile);
  const violations = a11yViolations(root).filter((v) => !known.some((rule) => v.startsWith(`${rule}:`)));
  if (violations.length > 0) {
    throw new Error(`Accessibility violations in the rendered DOM:\n${violations.map((v) => `  - ${v}`).join("\n")}`);
  }
}
