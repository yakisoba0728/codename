import { actionDigest, assertResponse, proveAction, validId } from "@/api/changes";
import type { ApiClient } from "@/api/client";
import type { Project, Schemas } from "@/api/types";
import type { WriteOptions } from "@/hooks/usePlanAction";

export type Member = Schemas["Membership"];
export type Invitation = Schemas["MemberInvitation"];
export type IssuedInvitation = Schemas["IssuedMemberInvitation"];
export type Withdrawal = { kind: "membership"; member: Member } | { kind: "invitation"; invitation: Invitation };
type Operation = "createMemberInvitation" | "acceptMemberInvitation" | "revokeMember" | "revokeMemberInvitation";

export const validCode = (value: string) => /^cdn_invite_[A-Za-z0-9_-]{42}[AEIMQUYcgkosw048]$/.test(value);
export const validGeneration = (value: number) => Number.isSafeInteger(value) && value > 0;

async function verify(
  client: ApiClient, operation: Operation, orgId: string, target: string,
  body: Record<string, string | number>, totp: string, options: WriteOptions,
) {
  assertResponse(validId(orgId) && validId(target));
  const proof = await proveAction(client, {
    operation, orgRef: orgId, targetRef: target, requestDigest: await actionDigest(body),
  }, totp, options.signal);
  options.signal.throwIfAborted();
  return { ...options, headers: { ...options.headers, "Codename-Step-Up": proof } };
}

export async function issueInvitation(
  client: ApiClient, orgId: string, project: Project, userRef: string, totp: string, options: WriteOptions,
): Promise<IssuedInvitation> {
  const { uid: projectRef, generation: baseGeneration, org } = project.metadata;
  assertResponse(org === orgId && validId(projectRef) && validGeneration(baseGeneration));
  // Exact lexical field order for the same action digest as the CLI and server.
  const body = { access: "read", baseGeneration, projectRef, role: "member", userRef } as const;
  const proof = await verify(client, "createMemberInvitation", orgId, userRef, body, totp, options);
  const issued = await client.post("/api/v1/organizations/{orgId}/member-invitations", {
    ...proof, path: { orgId }, body,
  });
  const row = issued?.invitation;
  assertResponse(validId(row?.id) && row.phase === "Pending" && row.generation === 1 &&
    row.role === "member" && row.access === "read" && row.userRef === userRef && row.projectRef === projectRef &&
    Date.parse(row.createdAt) < Date.parse(row.expiresAt) && Date.parse(row.expiresAt) > Date.now() &&
    Date.parse(row.expiresAt) - Date.parse(row.createdAt) <= 600_000 && validCode(issued.token));
  return issued;
}

export interface Acceptance {
  orgId: string;
  invitationId: string;
  projectRef: string;
  userRef: string;
  token: string;
}

export async function acceptInvitation(client: ApiClient, invite: Acceptance, totp: string, options: WriteOptions) {
  const { orgId, invitationId, projectRef, userRef, token } = invite;
  assertResponse(validId(projectRef) && validId(userRef) && validCode(token));
  const body = { baseGeneration: 1, projectRef, token };
  const proof = await verify(client, "acceptMemberInvitation", orgId, invitationId, body, totp, options);
  const member = await client.post("/api/v1/organizations/{orgId}/member-invitations/{invitationId}/accept", {
    ...proof, path: { orgId, invitationId }, body,
  });
  assertResponse(member?.userRef === userRef && member.projectRef === projectRef && member.role === "member" &&
    member.access === "read" && !member.revokedAt && member.generation === 1);
}

export async function withdraw(
  client: ApiClient, orgId: string, choice: Withdrawal, totp: string, options: WriteOptions,
) {
  if (choice.kind === "membership") {
    const { userRef: userId, role, generation, revokedAt, access, projectRef } = choice.member;
    assertResponse(!revokedAt && role === "member" && access === "read" && generation === 1 && validId(projectRef));
    const body = { baseGeneration: generation };
    const proof = await verify(client, "revokeMember", orgId, userId, body, totp, options);
    const member = await client.post("/api/v1/organizations/{orgId}/members/{userId}/revoke", {
      ...proof, path: { orgId, userId }, body,
    });
    assertResponse(member?.userRef === userId && member.role === "member" && member.projectRef === projectRef &&
      member.generation === generation + 1 && !!member.revokedAt && Number.isFinite(Date.parse(member.revokedAt)));
    return;
  }
  const row = choice.invitation;
  assertResponse(row.phase === "Pending" && row.generation === 1 && row.role === "member" && row.access === "read" &&
    validId(row.userRef) && validId(row.projectRef) && Date.parse(row.expiresAt) > Date.now());
  const body = { baseGeneration: row.generation };
  const proof = await verify(client, "revokeMemberInvitation", orgId, row.id, body, totp, options);
  const result = await client.post("/api/v1/organizations/{orgId}/member-invitations/{invitationId}/revoke", {
    ...proof, path: { orgId, invitationId: row.id }, body,
  });
  assertResponse(result?.id === row.id && result.phase === "Revoked" && result.generation === row.generation + 1 &&
    result.userRef === row.userRef && result.projectRef === row.projectRef);
}
