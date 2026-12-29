import { describe, expect, it } from "vitest";
import type { Schemas } from "@/api/types";
import { APP_ID, ORG_ID, REV_NEW, REV_OLD, SCOPE, revision } from "../../../test/fixtures";
import { declaredImage, imageChange, imageDigests, indexVersions, revisionFields, revisionIssue } from "./versions";

const ref1 = "00000000-0000-4000-8000-0000000000e1";
const ref2 = "00000000-0000-4000-8000-0000000000e2";
const digest1 = `sha256:${"a".repeat(64)}`;
const digest2 = `sha256:${"b".repeat(64)}`;

function artifact(uid: string, digest: string): Schemas["Artifact"] {
  return { ...revision(uid, "api"), kind: "Artifact", spec: { digest, platforms: ["linux/amd64"] } };
}

function versions(images: Schemas["Artifact"][], refs: string[] = [ref2]) {
  const current = revision(REV_NEW, "v2");
  current.spec.artifactRefs = refs;
  current.spec.secretVersionRefs = ["never-search-this"];
  return indexVersions(SCOPE,
    { items: [current, revision(REV_OLD, "v1")], complete: true },
    { items: images, complete: false },
  );
}

describe("revision and image review", () => {
  it("matches registered origins without accepting credentials, arbitrary URLs or broken image pins", () => {
    expect(declaredImage(`registry.example:5000/team/hello:v2@${digest1}`)).toEqual({
      repository: "registry.example:5000/team/hello", name: "registry.example:5000/team/hello:v2", pin: digest1,
    });
    for (const image of ["https://registry.example/a", "user@registry.example/a", "registry.example:443/a",
      "registry.example/a@bad", `registry.example/a@${digest1}@${digest2}`, "registry.example/a:-tag", "registry.example/a;echo"]) {
      expect(declaredImage(image)).toBeUndefined();
    }
  });

  it("excludes duplicate version records and blocks an unready revision", () => {
    const duplicate = revision(REV_NEW, "duplicate");
    const pending = revision(REV_OLD, "pending");
    pending.status.phase = "Pending";
    const index = indexVersions(SCOPE, {
      items: [duplicate, pending, duplicate], complete: true,
    }, { items: [artifact(ref1, digest1), artifact(ref1, digest2)], complete: true });
    expect(index.revisions.has(REV_NEW)).toBe(false);
    expect(index.artifacts.size).toBe(0);
    expect(index.revisionCoverage).toBe("partial");
    expect(index.artifactCoverage).toBe("partial");
    expect(revisionIssue(index, REV_OLD, undefined)).toBe("revisionNotReady");
  });

  it("joins on artifact UID, compares actual digests and only indexes public fields", () => {
    const index = versions([artifact(ref2, digest2), artifact(ref1, digest1)]);
    expect(imageDigests(index, REV_NEW)).toEqual([digest2]);
    expect(imageChange(index, REV_OLD, REV_NEW)).toBe("changed");
    expect(revisionFields(index, REV_NEW)).toContain(digest2);
    expect(revisionFields(index, REV_NEW)).not.toContain("never-search-this");
    expect(index.artifactCoverage).toBe("partial");
    expect(imageChange(versions([artifact(ref1, digest1), artifact(ref2, digest1)]), REV_OLD, REV_NEW)).toBe("same");
  });

  it("keeps missing or invalid artifacts unknown even when spec digests and source SHAs match", () => {
    const index = versions([artifact(ref1, digest1), artifact(ref2, `sha256:${"0".repeat(64)}`)]);
    expect(imageChange(index, REV_OLD, REV_NEW)).toBe("unknown");
    expect(imageDigests(index, REV_NEW)).toBeUndefined();
    expect(imageDigests(versions([artifact(ref2, digest2)], [ref1, ref2]), REV_NEW)).toBeUndefined();
    expect(revisionIssue(index, REV_NEW, digest1)).toBe("pinUnknown");
    expect(indexVersions(SCOPE, undefined, undefined).revisionCoverage).toBe("unavailable");
  });

  it("detects invalid deployment choices without treating a pin as a rollback constraint", () => {
    const index = versions([artifact(ref2, digest2)]);
    expect(revisionIssue(index, REV_NEW, digest1)).toBe("pinMismatch");
    expect(revisionIssue(index, REV_NEW, digest2)).toBeUndefined();
    expect(revisionIssue(index, REV_NEW, undefined)).toBeUndefined();
    expect(revisionIssue(index, REV_NEW, "bad")).toBe("invalidPin");
    expect(revisionIssue(versions([], []), REV_NEW, undefined)).toBe("invalidArtifacts");
    expect(revisionIssue(versions([], [ref1, ref2]), REV_NEW, undefined)).toBe("invalidArtifacts");
  });

  it("discards other apps, foreign environments and unusable revision IDs", () => {
    const foreign = revision(REV_OLD, "same name");
    foreign.spec.applicationRef = ORG_ID;
    const wrongEnv = revision(REV_NEW, "same name");
    wrongEnv.metadata.environment = APP_ID;
    const image = artifact(ref1, digest1);
    image.metadata.project = APP_ID;
    const index = indexVersions(SCOPE, {
      items: [foreign, wrongEnv, revision("not-a-uid", "same name")], complete: true,
    }, { items: [image], complete: true });
    expect(index.names.size).toBe(0);
    expect(index.revisions.size).toBe(0);
    expect(index.artifacts.size).toBe(0);
    expect(revisionIssue(index, REV_NEW, undefined)).toBe("missingRevision");
  });
});
