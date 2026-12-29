import { describe, expect, it } from "vitest";
import { createClient } from "@/api/client";
import type { Schemas } from "@/api/types";
import { createCookieSession } from "@/session/cookie";
import { fakeFetch, json } from "../../../test/fake-fetch";
import { changePlan, ORG_ID, SERVER_ID, TARGET_ID, server } from "../../../test/fixtures";
import { click, renderPage, submit, typeInto } from "../../../test/render";
import { approveEnrollment, enrollmentDigest } from "./EnrollmentDecision";
import { CreateGroup, ServerPlanButton } from "./FleetActions";

const expiresAt = "2999-01-01T00:00:00Z";
const request: Schemas["EnrollmentStatus"] = {
  uid: TARGET_ID, phase: "Pending", generation: 2, expiresAt,
  fingerprint: "sha256:" + "ab".repeat(32), targetRef: { uid: SERVER_ID, kind: "Server" },
};
const options = () => ({ signal: new AbortController().signal, headers: { "Idempotency-Key": crypto.randomUUID() } });
const path = "/api/v1/organizations/" + ORG_ID;

describe("fleet management", () => {
  it("preserves the linked Tailscale provider when editing a server", async () => {
    const existing = server(SERVER_ID, "work", "Ready");
    existing.spec.network.provider = "tailscale";
    existing.status.providerAccountRef = TARGET_ID;
    const page = await renderPage(<ServerPlanButton orgId={ORG_ID} server={existing} />, {
      routes: { ["POST " + path + "/servers/" + SERVER_ID + "/edit/plan"]: json(changePlan(), 201) },
    });
    await click(page.container.querySelector("button")!);
    await submit(document.querySelector("form")!);
    expect(page.calls[0]?.body).toMatchObject({ providerAccountRef: TARGET_ID });
  });

  it("adds a workload host without issuing enrollment credentials", async () => {
    const page = await renderPage(<ServerPlanButton orgId={ORG_ID} />, {
      routes: { ["POST " + path + "/servers/plan"]: json(changePlan(), 201) },
    });
    await click(page.container.querySelector("button")!);
    const form = document.querySelector("form")!;
    await typeInto(form.querySelector<HTMLInputElement>("input[name=name]")!, "worker-1");
    await typeInto(form.querySelector<HTMLInputElement>("input[name=address]")!, "10.0.0.21");
    await submit(form);
    expect(page.calls).toHaveLength(1);
    expect(page.calls[0]?.body).toEqual({ name: "worker-1", baseGeneration: 0, spec: {
      roles: ["workload"], network: { provider: "byo", privateAddress: "10.0.0.21" }, openTailnetAccepted: false,
    } });
  });

  it("preserves labels and generation when editing a host", async () => {
    const existing = server(SERVER_ID, "work", "Ready");
    existing.spec.network.provider = "byo";
    existing.metadata.labels = { zone: { text: "west", untrusted: true, truncated: false, source: "server-label" } };
    const page = await renderPage(<ServerPlanButton orgId={ORG_ID} server={existing} />, {
      routes: { ["POST " + path + "/servers/" + SERVER_ID + "/edit/plan"]: json(changePlan(), 201) },
    });
    await click(page.container.querySelector("button")!);
    const form = document.querySelector("form")!;
    await typeInto(form.querySelector<HTMLInputElement>("input[name=name]")!, "renamed");
    await submit(form);
    expect(page.calls[0]?.body).toMatchObject({ name: "renamed", baseGeneration: 1, labels: { zone: "west" } });
  });

  it("includes selected workload hosts only in group membership", async () => {
    const hosts = [server(SERVER_ID, "work", "Ready"), server(TARGET_ID, "old", "Decommissioned")];
    const page = await renderPage(<CreateGroup orgId={ORG_ID} servers={hosts} clusters={[]} />, {
      routes: { ["POST " + path + "/placement-groups/plan"]: json(changePlan(), 201) },
    });
    await click(page.container.querySelector("button")!);
    const form = document.querySelector("form")!;
    await typeInto(form.querySelector<HTMLInputElement>("input[name=name]")!, "group-1");
    expect(form.querySelectorAll("input[name=target]")).toHaveLength(1);
    await click(form.querySelector("input[name=target]")!);
    await submit(form);
    expect(page.calls[0]?.body).toMatchObject({ spec: { runtime: "docker", targetRefs: [{ kind: "Server", uid: SERVER_ID }] } });
  });

  it("binds fresh MFA to the CSR and refuses a changed enrollment before requesting a proof", async () => {
    const digest = await enrollmentDigest(ORG_ID, request);
    expect(digest).toBe("sha256:de66ac096a4ddf9963e9543b728ef0efbcb0b3c268d63efe7a24b59f0050f2de");
    const url = path + "/enrollments/" + request.uid;
    const fake = fakeFetch({
      ["GET " + url]: json({ ...request, generation: 3 }),
    });
    const client = createClient({ fetch: fake.fetch, session: createCookieSession() });
    await expect(approveEnrollment(client, ORG_ID, request, request.fingerprint, "123456", options())).rejects.toThrow();
    expect(fake.calls.map((c) => c.method)).toEqual(["GET"]);
  });
});
