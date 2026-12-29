import { describe, expect, it } from "vitest";
import { href, parseRoute } from "../router/routes";
import { navGroups, organizationTarget, routeOrganization } from "./navigation";

describe("organization navigation", () => {
  it("takes the operations filter into account without trusting arbitrary query parameters", () => {
    expect(routeOrganization(parseRoute("#/operations?org=second&app=shop"))).toBe("second");
    expect(routeOrganization(parseRoute("#/operations?org="))).toBeUndefined();
    expect(routeOrganization(parseRoute("#/orgs/first/servers?org=second"))).toBe("first");
    expect(routeOrganization(parseRoute("#/backups?org=second"))).toBeUndefined();
  });

  it("opens the corresponding section without carrying IDs or filters across organizations", () => {
    expect(href(organizationTarget("two", "infrastructure"))).toBe("#/orgs/two/servers");
    expect(href(organizationTarget("two", "approvals"))).toBe("#/orgs/two/approvals");
    expect(href(organizationTarget("two", "operations"))).toBe("#/operations?org=two");
    expect(href(organizationTarget("two", "backups"))).toBe("#/orgs/two/projects");
    expect(href(organizationTarget("two", null))).toBe("#/orgs/two/projects");
  });

  it("removes headings that would contain no usable links", () => {
    expect(navGroups(undefined).map((group) => group.heading)).toEqual([
      "nav.groupHome", "nav.operations", "nav.settings", "nav.groupHelp",
    ]);
  });
});
