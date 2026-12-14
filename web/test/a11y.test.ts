import { describe, expect, it } from "vitest";
import { a11yViolations, knownRules } from "./a11y";

type Attrs = Record<string, string>;
type Child = Node | string;

function build(el: Element, attrs: Attrs, children: Child[]): Element {
  for (const [name, value] of Object.entries(attrs)) el.setAttribute(name, value);
  el.append(...children);
  return el;
}

function h(tag: string, attrs: Attrs = {}, ...children: Child[]): Element {
  return build(document.createElement(tag), attrs, children);
}

function svg(attrs: Attrs = {}, ...children: Child[]): Element {
  return build(document.createElementNS("http://www.w3.org/2000/svg", "svg"), attrs, children);
}

// Detached on purpose: the global afterEach hook only inspects document.body.
function dom(...nodes: Child[]): HTMLElement {
  const root = document.createElement("div");
  root.append(...nodes);
  return root;
}

function rules(...nodes: Child[]): string[] {
  return a11yViolations(dom(...nodes)).map((v) => v.split(":")[0] ?? "");
}

const table = (caption: Child | null, ...rows: Child[]) =>
  h("table", {}, ...(caption === null ? [] : [h("caption", {}, caption)]), ...rows);
const headRow = (th: Attrs) => h("thead", {}, h("tr", {}, h("th", th, "Name")));

describe("a11yViolations", () => {
  it("accepts a well-formed page", () => {
    const root = dom(
      h("h1", {}, "Title"),
      h("h2", {}, "Section"),
      h("h3", {}, "Detail"),
      h("h2", {}, "Next"),
      table("Apps", headRow({ scope: "col" }), h("tbody", {}, h("tr", {}, h("td", {}, "a")))),
      h("label", { for: "q" }, "Search"),
      h("input", { id: "q" }),
      h("button", {}, h("span", { class: "sr-only" }, "Refresh"), svg({ "aria-hidden": "true" })),
    );
    expect(a11yViolations(root)).toEqual([]);
  });

  describe("headings", () => {
    it("flags a second h1", () => {
      expect(rules(h("h1", {}, "a"), h("h1", {}, "b"))).toEqual(["multiple-h1"]);
      expect(rules(h("h1", {}, "a"), h("h2", {}, "b"))).toEqual([]);
    });

    it("flags a level jump but allows going back up and starting deeper", () => {
      expect(rules(h("h2", {}, "a"), h("h4", {}, "b"))).toEqual(["heading-level"]);
      expect(rules(h("h1", {}, "a"), h("h2", {}, "b"), h("h3", {}, "c"), h("h2", {}, "d"))).toEqual([]);
      expect(rules(h("h2", {}, "a"), h("h3", {}, "b"))).toEqual([]);
    });
  });

  describe("tables", () => {
    it("requires a non-empty caption", () => {
      expect(rules(table(null, headRow({ scope: "col" })))).toEqual(["table-caption"]);
      expect(rules(table(" "))).toEqual(["table-caption"]);
      expect(rules(table("Apps"))).toEqual([]);
    });

    it("requires scope=col on thead th", () => {
      expect(rules(table("c", headRow({})))).toEqual(["th-scope"]);
      expect(rules(table("c", headRow({ scope: "col" })))).toEqual([]);
      expect(rules(table("c", h("tbody", {}, h("tr", {}, h("th", { scope: "row" }, "a")))))).toEqual([]);
    });
  });

  describe("accessible names", () => {
    it("flags nameless buttons, links and ARIA widgets", () => {
      expect(rules(h("button"))).toEqual(["accessible-name"]);
      expect(rules(h("button", {}, svg({ "aria-hidden": "true" })))).toEqual(["accessible-name"]);
      expect(rules(h("a", { href: "#/x" }, " "))).toEqual(["accessible-name"]);
      expect(rules(h("a", {}, "no href"), h("span", { role: "button" }))).toEqual(["accessible-name"]);
      expect(rules(h("div", { role: "link" }), h("div", { role: "menuitem" }), h("div", { role: "tab" }))).toEqual([
        "accessible-name",
        "accessible-name",
        "accessible-name",
      ]);
    });

    it("accepts text, sr-only text, aria-label, aria-labelledby and title", () => {
      expect(rules(h("button", {}, "Save"))).toEqual([]);
      expect(rules(h("button", {}, h("span", { class: "sr-only" }, "Close")))).toEqual([]);
      expect(rules(h("button", { "aria-label": "Close" }))).toEqual([]);
      expect(rules(h("span", { id: "n" }, "Name"), h("button", { "aria-labelledby": "n" }))).toEqual([]);
      expect(rules(h("a", { href: "#/x", title: "Home" }))).toEqual([]);
    });

    it("does not accept an unresolvable aria-labelledby", () => {
      expect(rules(h("button", { "aria-labelledby": "nope" }))).toEqual(["accessible-name", "missing-idref"]);
    });
  });

  describe("form fields", () => {
    it("flags unlabelled input, select and textarea but not hidden inputs", () => {
      expect(rules(h("input"), h("select"), h("textarea"))).toEqual(["field-label", "field-label", "field-label"]);
      expect(rules(h("input", { type: "hidden", name: "x" }))).toEqual([]);
    });

    it("accepts for=, wrapping label, aria-label and aria-labelledby", () => {
      expect(rules(h("label", { for: "a" }, "A"), h("input", { id: "a" }))).toEqual([]);
      expect(rules(h("label", {}, "A ", h("input")))).toEqual([]);
      expect(rules(h("input", { "aria-label": "A" }))).toEqual([]);
      expect(rules(h("span", { id: "l" }, "A"), h("input", { "aria-labelledby": "l" }))).toEqual([]);
    });

    it("ignores a label whose for= points elsewhere", () => {
      expect(rules(h("label", { for: "other" }, "A"), h("input", { id: "a" }))).toEqual([
        "field-label",
        "missing-idref",
      ]);
    });

    it("names button-type inputs by value", () => {
      expect(rules(h("input", { type: "submit", value: "Go" }))).toEqual([]);
      expect(rules(h("input", { type: "submit" }))).toEqual(["accessible-name"]);
    });
  });

  describe("ids", () => {
    it("flags duplicate ids", () => {
      expect(rules(h("div", { id: "a" }), h("div", { id: "a" }))).toEqual(["duplicate-id"]);
      expect(rules(h("div", { id: "a" }), h("div", { id: "b" }))).toEqual([]);
    });

    it("flags references to missing ids", () => {
      expect(rules(h("div", { "aria-describedby": "x" }))).toEqual(["missing-idref"]);
      expect(rules(h("div", { "aria-controls": "x" }))).toEqual(["missing-idref"]);
      expect(rules(h("div", { "aria-describedby": "x y" }), h("p", { id: "x" }))).toEqual(["missing-idref"]);
      expect(rules(h("div", { "aria-describedby": "x" }), h("p", { id: "x" }))).toEqual([]);
      expect(rules(h("div", { "aria-controls": "x" }), h("p", { id: "x" }))).toEqual([]);
    });
  });

  describe("images", () => {
    it("requires alt on img (empty alt is decorative and allowed)", () => {
      expect(rules(h("img", { src: "a.png" }))).toEqual(["img-alt"]);
      expect(rules(h("img", { src: "a.png", alt: "" }), h("img", { src: "b.png", alt: "Logo" }))).toEqual([]);
    });

    it("requires svg to be hidden or role=img with a name", () => {
      expect(rules(svg())).toEqual(["svg-name"]);
      expect(rules(svg({ role: "img" }))).toEqual(["svg-name"]);
      expect(rules(svg({ role: "img", "aria-label": "Chart" }))).toEqual([]);
      expect(rules(svg({ "aria-hidden": "true" }))).toEqual([]);
      const titled = svg({ role: "img" });
      titled.append(document.createElementNS("http://www.w3.org/2000/svg", "title"));
      titled.firstElementChild!.textContent = "Chart";
      expect(rules(titled)).toEqual([]);
    });

    it("does not double-report nested svg elements", () => {
      expect(rules(svg({ role: "img", "aria-label": "x" }, svg()))).toEqual([]);
    });
  });

  describe("keyboard", () => {
    it("flags positive tabindex", () => {
      expect(rules(h("div", { tabindex: "3" }))).toEqual(["tabindex"]);
      expect(rules(h("div", { tabindex: "0" }), h("div", { tabindex: "-1" }))).toEqual([]);
    });

    it("flags aria-hidden elements that are or contain focusables", () => {
      expect(rules(h("div", { "aria-hidden": "true" }, h("button", {}, "Go")))).toEqual(["aria-hidden-focus"]);
      expect(rules(h("a", { href: "#/x", "aria-hidden": "true" }, "Go"))).toEqual(["aria-hidden-focus"]);
      expect(rules(h("div", { "aria-hidden": "true", tabindex: "0" }))).toEqual(["aria-hidden-focus"]);
      expect(
        rules(h("div", { "aria-hidden": "true" }, h("button", { disabled: "" }, "Go"), h("span", { tabindex: "-1" }))),
      ).toEqual([]);
      expect(rules(h("div", { "aria-hidden": "true" }, svg()))).toEqual([]);
    });
  });

  it("includes a selector-ish hint", () => {
    const [violation] = a11yViolations(dom(h("button", { id: "x", class: "btn big" })));
    expect(violation).toBe("accessible-name: button#x.btn.big");
  });
});

describe("knownRules", () => {
  it("returns nothing for unlisted files", () => {
    expect(knownRules("no-such.test.tsx")).toEqual([]);
  });
});
