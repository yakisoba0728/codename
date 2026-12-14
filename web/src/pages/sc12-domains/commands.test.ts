import { describe, expect, it } from "vitest";
import { domainCli, rotateBody } from "./commands";

const U = "00000000-0000-4000-8000-000000000001";
const scope = { org: U, project: U, environment: U };

describe("SC-12 CLI commands", () => {
  it("builds the plan and read commands from validated IDs", () => {
    expect(domainCli.routeSet(scope)).toBe(
      `codename route set --dry-run --from-stdin --org ${U} --project ${U} --environment ${U} < route.json`,
    );
    expect(domainCli.routeVerify(U, scope)).toBe(
      `echo '{}' | codename route verify ${U} --org-id ${U} --project-id ${U} --environment-id ${U} --from-stdin`,
    );
    expect(domainCli.routeShow(U, scope)).toBe(
      `codename route show ${U} --org-id ${U} --project-id ${U} --environment-id ${U} -o json`,
    );
    expect(domainCli.tunnelConnect(U)).toBe(`codename tunnel connect --dry-run --from-stdin --org ${U} < tunnel.json`);
    expect(domainCli.tunnelShow(U, U)).toBe(`codename tunnel show ${U} --org-id ${U} -o json`);
    expect(domainCli.tunnelRotate(U, U, 3)).toBe(
      `echo '{"baseGeneration":3,"compromised":false}' | codename tunnel rotate ${U} --org ${U} --dry-run --from-stdin`,
    );
    expect(domainCli.tunnelRotate(U, U, 3, true)).toContain('"compromised":true');
  });

  it("replaces anything that is not a UUID with its placeholder", () => {
    const evil = "x'; rm -rf / #";
    expect(domainCli.routeVerify(evil, { org: evil, project: undefined, environment: "nope" })).toBe(
      "echo '{}' | codename route verify <route-id> --org-id <org-id> --project-id <project-id> --environment-id <environment-id> --from-stdin",
    );
    expect(domainCli.tunnelRotate(evil, evil, -1)).toBe(
      `echo '{"baseGeneration":<n>,"compromised":false}' | codename tunnel rotate <tunnel-id> --org <org-id> --dry-run --from-stdin`,
    );
    expect(rotateBody(1.5, false)).toContain("<n>");
  });
});
