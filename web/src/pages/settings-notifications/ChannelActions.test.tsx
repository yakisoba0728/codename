import { describe, expect, it } from "vitest";
import { json, problem } from "../../../test/fake-fetch";
import { APP_ID, changePlan, notification, ORG_ID, PROJECT_ID, secretRef, TARGET_ID } from "../../../test/fixtures";
import { closePlan, enter, openPlan, select } from "../../../test/plan";
import { click, renderPage, submit } from "../../../test/render";
import { credentialChoices } from "@/components/CredentialFields";
import { I18nProvider } from "@/i18n/I18nProvider";
import { ChannelActions, ChannelPlan } from "./ChannelActions";

const root = "/api/v1/organizations/" + ORG_ID;
const post = "POST " + root + "/notifications/";
const fixtures = () => secretRef(TARGET_ID, "org", "ALERTS", { versionRef: APP_ID, purpose: "notification", version: 2 });

describe("notification plans", () => {
  it("creates a Discord plan with the selected organization notification version and no external request", async () => {
    const other = fixtures();
    other.status.purpose = "runtime";
    other.spec.key = "UNRELATED";
    const page = await renderPage(<I18nProvider locale="en"><ChannelPlan orgId={ORG_ID} /></I18nProvider>, { routes: {
      ["GET " + root + "/secret-refs"]: json({ items: [fixtures(), other] }), [post + "plan"]: json(changePlan(), 201),
    } });
    const form = await openPlan(page.container);
    await enter(form, "name", "chat-alerts");
    await enter(form, "endpoint", "https://example.org/old");
    await select(form, "credential-choice", APP_ID);
    await select(form, "receiver", "discord");
    expect(form.textContent).toContain("Discord channel ID");
    expect(form.textContent).not.toContain("UNRELATED");
    expect(form.textContent).not.toContain("No credential");
    expect(form.elements.namedItem("endpoint")).toBeNull();
    expect(form.elements.namedItem("credential")).toBeNull();
    await enter(form, "discordChannel", "1234567890123456789");
    expect(form.checkValidity()).toBe(false);
    await select(form, "discordCredential-choice", APP_ID);
    const holds = Array.from(form.querySelectorAll<HTMLInputElement>('input[name="events"][value$=".held"]'));
    expect(holds).toHaveLength(4);
    expect(holds.every((input) => !input.checked)).toBe(true);
    await click(holds.find((input) => input.value === "example.codename.deployment.held")!);
    await submit(form);
    expect(page.calls.map(({ method, path }) => method + " " + path)).toEqual(["GET " + root + "/secret-refs", post + "plan"]);
    expect(page.calls[1]?.body).toEqual({
      name: "chat-alerts", baseGeneration: 0, enabled: true, credentialRef: APP_ID,
      endpoint: "https://discord.com/api/v10/channels/1234567890123456789/messages",
      eventTypes: expect.arrayContaining(["example.codename.deployment.failed", "example.codename.backup.failed", "example.codename.deployment.held"]),
    });
    expect(JSON.stringify(page.calls[1]?.body)).not.toContain("example.org");
    expect(JSON.stringify(page.calls[1]?.body)).not.toContain("example.codename.operation.held");
  });

  it("rejects token-bearing URLs, invalid IDs and credential carryover between methods", async () => {
    const page = await renderPage(<ChannelPlan orgId={ORG_ID} />, { routes: {
      ["GET " + root + "/secret-refs"]: json({ items: [fixtures()] }),
    } });
    const form = await openPlan(page.container);
    await enter(form, "name", "team");
    await enter(form, "endpoint", "https://discord.com/api/webhooks/42/private");
    await submit(form);
    expect(form.textContent).toContain("Discord는 전송 방식에서 선택");
    await select(form, "receiver", "discord");
    await select(form, "discordCredential-choice", APP_ID);
    await enter(form, "discordChannel", "18446744073709551616");
    await submit(form);
    expect(form.textContent).toContain("올바른 숫자 채널 ID");
    await select(form, "receiver", "webhook");
    expect(form.elements.namedItem("discordCredential")).toBeNull();
    expect((form.elements.namedItem("endpoint") as HTMLInputElement).value).toBe("");
    expect(form.textContent).not.toContain("private");
    expect(page.calls).toHaveLength(1);
    await closePlan(form);
  });

  it("preserves reviewed generation and enabled state for Discord edits and hides echoed error details", async () => {
    const channel = notification(TARGET_ID, "incidents", { generation: 5, enabled: false, eventTypes: ["example.codename.route.failed"] });
    const page = await renderPage(<ChannelPlan orgId={ORG_ID} channel={channel} />, { routes: {
      ["GET " + root + "/secret-refs"]: json({ items: [] }),
      [post + "plan"]: problem(409, "E-PLAN-003", "reflected-private-input"),
    } });
    const form = await openPlan(page.container);
    await select(form, "receiver", "discord");
    await enter(form, "discordChannel", "1234567890123456789");
    await select(form, "discordCredential-choice", "manual");
    await enter(form, "discordCredential", APP_ID);
    await submit(form);
    expect(page.calls[1]?.body).toEqual({
      name: "incidents", baseGeneration: 5, enabled: false, eventTypes: channel.eventTypes, credentialRef: APP_ID,
      endpoint: "https://discord.com/api/v10/channels/1234567890123456789/messages",
    });
    expect(form.textContent).toContain("E-PLAN-003");
    expect(form.textContent).not.toContain("reflected-private-input");
    await closePlan(form);
  });

  it("blocks tests during delivery or when disabled, and asks the reader to check an uncertain receipt", async () => {
    for (const state of [{ enabled: false }, { lastDeliveryStatus: "pending" as const }]) {
      const channel = notification(TARGET_ID, "ops", { generation: 2, ...state });
      const page = await renderPage(<ChannelActions orgId={ORG_ID} channel={channel} />, { routes: {} });
      expect(Array.from(page.container.querySelectorAll("button")).find((b) => b.textContent === "시험 전송")?.disabled).toBe(true);
      expect(page.calls).toHaveLength(0);
    }
    const channel = notification(TARGET_ID, "ops", {
      generation: 2, lastDeliveryStatus: "pending", recentDeliveries: [{
        eventId: APP_ID, eventType: "example.codename.notification.test", attempt: 1, status: "pending",
        attemptedAt: "2026-12-14T22:00:00Z", failureCode: "result-unknown",
      }],
    });
    const page = await renderPage(<ChannelActions orgId={ORG_ID} channel={channel} />, {
      routes: { [post + TARGET_ID + "/test/plan"]: json(changePlan(), 201) },
    });
    const form = await openPlan(page.container, "시험 전송");
    await submit(form);
    expect(page.calls).toHaveLength(0);
    await click(form.querySelector("[name=checkedReceipt]")!);
    await submit(form);
    expect(page.calls).toHaveLength(1);
    expect(page.calls[0]?.body).toEqual({ baseGeneration: 2 });
  });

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
