import { describe, expect, it } from "vitest";
import { json } from "../../../test/fake-fetch";
import { APP_ID, changePlan, notification, ORG_ID, PROJECT_ID, secretRef, TARGET_ID } from "../../../test/fixtures";
import { enter, openPlan, select } from "../../../test/plan";
import { renderPage, submit } from "../../../test/render";
import { credentialChoices } from "@/components/CredentialFields";
import { ChannelActions, ChannelPlan } from "./ChannelActions";

const root = "/api/v1/organizations/" + ORG_ID;
const post = "POST " + root + "/notifications/";
const fixtures = () => secretRef(TARGET_ID, "org", "ALERTS", { versionRef: APP_ID, purpose: "notification", version: 2 });

describe("notification plans", () => {
  it("offers only usable organization credentials and sends the version ID", async () => {
    const wrongScope = fixtures();
    wrongScope.metadata.project = PROJECT_ID;
    const held = fixtures();
    held.status.needsReview = true;
    const managed = fixtures();
    managed.status.platformGenerated = true;
    expect(credentialChoices([wrongScope, managed, held], ORG_ID)).toEqual([]);
    const wrongPurpose = fixtures();
    wrongPurpose.spec.key = "OTHER_PURPOSE";
    wrongPurpose.status.purpose = "backup";
    const page = await renderPage(<ChannelPlan orgId={ORG_ID} />, { routes: {
      ["GET " + root + "/secret-refs"]: json({ items: [fixtures(), wrongPurpose, held] }),
      [post + "plan"]: json(changePlan(), 201),
    } });
    const form = await openPlan(page.container);
    expect(form.textContent).not.toContain("OTHER_PURPOSE");
    await enter(form, "name", "incidents");
    await enter(form, "endpoint", "https://example.org/inbox");
    await select(form, "credential-choice", APP_ID);
    await submit(form);
    expect(page.calls.at(-1)?.body).toMatchObject({
      name: "incidents", baseGeneration: 0, enabled: true, credentialRef: APP_ID, endpoint: "https://example.org/inbox",
      eventTypes: expect.arrayContaining(["example.codename.deployment.failed", "example.codename.backup.failed"]),
    });
  });

  it("requires explicit credential choice when replacing a channel and preserves custom subscriptions", async () => {
    const channel = notification(TARGET_ID, "old", { generation: 9, enabled: false, eventTypes: ["example.codename.custom.event"] });
    const page = await renderPage(<ChannelPlan orgId={ORG_ID} channel={channel} />, { routes: {
      ["GET " + root + "/secret-refs"]: json({ items: [] }), [post + "plan"]: json(changePlan(), 201),
    } });
    const form = await openPlan(page.container);
    await enter(form, "endpoint", "https://example.org/inbox");
    expect(form.checkValidity()).toBe(false);
    await select(form, "credential-choice", "none");
    await enter(form, "endpoint", "https://example.org/inbox?key=hidden");
    await submit(form);
    expect(page.calls).toHaveLength(1);
    expect(form.textContent).not.toContain("hidden");
    await enter(form, "endpoint", "https://example.org/inbox");
    await submit(form);
    expect(page.calls.at(-1)?.body).toEqual({
      name: "old", baseGeneration: 9, enabled: false, endpoint: "https://example.org/inbox", eventTypes: channel.eventTypes,
    });
  });

  it("sends a test plan with the generation of the selected channel", async () => {
    const channel = notification(TARGET_ID, "team", { generation: 4 });
    const page = await renderPage(<ChannelActions orgId={ORG_ID} channel={channel} />, {
      routes: { [post + TARGET_ID + "/test/plan"]: json(changePlan(), 201) },
    });
    await submit(await openPlan(page.container, "시험 전송"));
    expect(page.calls).toHaveLength(1);
    expect(page.calls[0]?.body).toEqual({ baseGeneration: 4 });
  });
});
