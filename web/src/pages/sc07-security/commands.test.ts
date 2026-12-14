import { describe, expect, it } from "vitest";
import { securityCli } from "./commands";

const ORG = "00000000-0000-4000-8000-0000000000a1";
const TOKEN = "00000000-0000-4000-8000-00000000a001";

describe("SC-07 CLI commands", () => {
  it("builds the token commands the CLI has", () => {
    expect(securityCli.status()).toBe("codename status");
    expect(securityCli.tokenList(ORG)).toBe(`codename token list --org-id ${ORG}`);
    expect(securityCli.tokenList(ORG, "ai")).toBe(`codename token list --org-id ${ORG} --kind ai`);
    expect(securityCli.tokenCreate(ORG, "ai")).toBe(
      `codename token create --kind ai --org-id ${ORG} --credential-file token.txt --from-stdin < request.json`,
    );
    expect(securityCli.tokenRevoke(TOKEN, ORG)).toBe(`codename token revoke ${TOKEN} --org-id ${ORG}`);
    expect(securityCli.aiDisable(ORG)).toBe(`codename ai disable --org-id ${ORG} --from-stdin < request.json`);
  });

  it("never lets a token value or a created secret into a command", () => {
    expect(securityCli.tokenCreate(ORG, "pat")).toContain("--credential-file");
    expect(securityCli.tokenCreate(ORG, "pat")).not.toMatch(/cdn_/);
  });

  it("turns values with the wrong shape into placeholders", () => {
    expect(securityCli.tokenRevoke("x; rm -rf /", "$(id)")).toBe("codename token revoke <token-id> --org-id <org-id>");
    expect(securityCli.tokenList("nope", "a b")).toBe("codename token list --org-id <org-id>");
    expect(securityCli.aiDisable(undefined)).toContain("--org-id <org-id>");
  });

  it("carries only safe audit filters", () => {
    expect(securityCli.auditList(ORG)).toBe(`codename audit list --org-id ${ORG}`);
    expect(securityCli.auditList(ORG, { action: "createToken", from: "2026-12-01T00:00:00Z", until: "2026-12-02T00:00:00Z" })).toBe(
      `codename audit list --org-id ${ORG} --action createToken --from 2026-12-01T00:00:00Z --until 2026-12-02T00:00:00Z`,
    );
    expect(securityCli.auditList(ORG, { action: "a;b", from: "2026-12-01", until: "$(id)" })).toBe(
      `codename audit list --org-id ${ORG} --action <action> --from <from> --until <until>`,
    );
  });
});
