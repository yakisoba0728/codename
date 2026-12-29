import { describe, expect, it } from "vitest";
import { application, REV_NEW, REV_OLD, SERVER_ID } from "../../../test/fixtures";
import {
  gitFields, repositoryClaim, resolveGit, treePath, validBranch, validRepositoryClaim, type Registry, type Source,
} from "./gitSource";

const account: Source = {
  uid: REV_OLD, generation: 2, name: "acme", repositoryId: "1234",
  approvedBranch: { text: "refs/heads/main", source: "github.branch", truncated: false, untrusted: true },
};
const output: Registry = {
  uid: REV_NEW, generation: 1, name: "builds", origin: "https://registry.example", repository: "team/app",
};
const fields = { ...gitFields(), source: account.uid, registry: output.uid, repository: "acme/api" };

describe("GitHub and Dockerfile settings", () => {
  it("accepts a branch name or its heads ref and rejects malformed and oversized names", () => {
    for (const branch of ["main", "refs/heads/release/1.x", "a".repeat(244)]) expect(validBranch(branch)).toBe(true);
    for (const branch of ["", "-", "@", "refs/heads/", ".hidden", "a/", "a//b", "a..b", "x.lock/y", "x:y", "x.", "x\ny", "b".repeat(245)]) {
      expect(validBranch(branch), branch).toBe(false);
    }
  });

  it("never interprets repository input as an arbitrary URL or checkout path", () => {
    expect(repositoryClaim("https://github.com/Owner/Repo")).toBe("Owner/Repo");
    expect(repositoryClaim("https://other.test/Owner/Repo")).toBe("");
    for (const value of ["", "foo", "../api", "foo/.git", "a/b.Git", "a/b/c", "a/b#ref", "a/b?token", "user@host/api", "a/한글"]) {
      expect(validRepositoryClaim(value), value).toBe(false);
    }
    expect(treePath(".", true)).toBe(true);
    expect(treePath("서비스/Dockerfile")).toBe(true);
    expect(treePath("한".repeat(171))).toBe(false);
    expect(treePath("한".repeat(171), true)).toBe(true);
    for (const path of ["", ".", "./foo", "/root", "dir/", "dir//foo", "dir/../other", "repo/.GiT/data", "C:\\dir", "dir\nfile", "a".repeat(513)]) {
      expect(treePath(path), path).toBe(false);
    }
  });

  it("refuses stale source and registry metadata and incomplete branch values", () => {
    for (const source of [
      { ...account, generation: 0 }, { ...account, repositoryId: "9223372036854775808" },
      { ...account, approvedBranch: { ...account.approvedBranch, truncated: true } },
    ]) expect(resolveGit({ fields, sources: [source] }, [output])).toEqual({ issue: "chooseSource" });
    expect(resolveGit({ fields, sources: [account] }, [{ ...output, generation: 0 }])).toEqual({ issue: "chooseRegistry" });
    expect(resolveGit({ fields, sources: [account] }, [{ ...output, uid: SERVER_ID }])).toEqual({ issue: "chooseRegistry" });
  });

  it("retains omitted defaults, existing branch spelling, and build parameters without copying them to identity", () => {
    const spec = application().spec;
    spec.source = { git: { sourceRef: account.uid, ref: "main", url: "https://github.com/acme/api" } };
    spec.build = { strategy: "dockerfile", registryRef: output.uid, args: { ARG: "previous-not-public" } };
    const result = resolveGit({ fields: { ...fields, target: "release" }, sources: [account] }, [output], spec);
    if ("issue" in result) throw Error(result.issue);
    expect(result.source).toEqual(spec.source);
    expect(result.build).toEqual({ ...spec.build, target: "release" });
    expect(JSON.stringify(result.identity)).not.toContain("previous-not-public");
    expect(spec.build.target).toBeUndefined();
  });

  it("will not redirect existing build secrets to different code, branches or accounts", () => {
    const spec = application().spec;
    spec.source!.git!.sourceRef = account.uid;
    spec.build!.registryRef = output.uid;
    spec.build!.secrets = [SERVER_ID];
    for (const patch of [{ repository: "acme/changed" }, { dockerfile: "Other" }, { context: "app" }, { target: "new" }]) {
      expect(resolveGit({ fields: { ...fields, ...patch }, sources: [account] }, [output], spec)).toEqual({ issue: "gitProtected" });
    }
    const other = { ...account, approvedBranch: { ...account.approvedBranch, text: "release" } };
    expect(resolveGit({ fields, sources: [other] }, [output], spec)).toEqual({ issue: "gitProtected" });
    const result = resolveGit({ fields, sources: [account] }, [output], spec);
    if ("issue" in result) throw Error(result.issue);
    expect(result.build.secrets).toEqual([SERVER_ID]);
    expect(result.identity).not.toContain(SERVER_ID);
  });
});
