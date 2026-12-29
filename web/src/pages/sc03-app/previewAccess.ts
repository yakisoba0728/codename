import { actionDigest, assertResponse, proveAction, validId } from "@/api/changes";
import type { ApiClient } from "@/api/client";
import type { ActionFactor } from "@/api/passkeys";
import type { Schemas } from "@/api/types";
import type { WriteOptions } from "@/hooks/usePlanAction";
import type { AppScope } from "./app";

export interface PreviewProps {
  scope: AppScope;
  groupId: string;
  candidate: Schemas["PreviewCandidate"];
  reader?: true;
}

export type LinkInfo = Schemas["PreviewAccessLink"];
export type AccessTarget = Schemas["PreviewAccessTarget"] & { canShare: boolean; zone: string; management: string };
export type IssuedLink = LinkInfo & { url: string };
export type PreviewRequest =
  | { kind: "open" }
  | { kind: "share"; ttlSeconds: number; factor: ActionFactor }
  | { kind: "revoke"; id: string; factor: ActionFactor };
export type PreviewReceipt =
  | { kind: "open"; url: string }
  | { kind: "share"; link: IssuedLink }
  | { kind: "revoke"; id: string };

const accessPath = "/api/v1/organizations/{orgId}/projects/{projectId}/preview-groups/{previewGroupId}/access";
const exchangePath = "/.well-known/codename/preview/exchange";
const pathFor = ({ scope, groupId }: PreviewProps) => ({
  orgId: scope.org, projectId: scope.project, previewGroupId: groupId,
});

export function eligiblePreview({ scope, groupId, candidate: c }: PreviewProps, now: number) {
  return [scope.org, scope.project, scope.env, scope.app, groupId, c.environmentRef, c.applicationRef, c.operationRef].every(validId) &&
    c.applicationRef !== scope.app && c.environmentRef !== scope.env &&
    c.phase === "active" && c.operationPhase === "Succeeded" && !c.failure && !c.retirementGeneration && !c.retiredAt && !c.reason &&
    Number.isSafeInteger(c.number) && c.number > 0 && c.number <= 2147483647 &&
    Number.isSafeInteger(c.generation) && c.generation > 0 && /^[0-9a-f]{40}([0-9a-f]{24})?$/.test(c.headSha ?? "") &&
    Date.parse(c.expiresAt ?? "") > now;
}

export function trustedManagement(expected: string, current: string) {
  try {
    const url = new URL(expected);
    return url.protocol === "https:" && (expected === url.origin || expected === url.origin + ":443") && current === url.origin;
  } catch {
    return false;
  }
}

// The only navigable URL is assembled locally from a checked DNS name, a
// fixed exchange path and the fragment alphabet. A response URL is never used.
function verifiedHost(zone: string, host: string, number: number, management: string) {
  if (typeof zone !== "string" || typeof host !== "string" || host.length > 253 || !zone.includes(".") ||
      !zone.split(".").every((name) => /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(name))) return false;
  const [label, ...suffix] = host.split(".");
  if (!label || label.length > 63 || !label.startsWith("pr-" + number + "-") ||
      !/^pr-[1-9][0-9]*-[a-z0-9](?:[a-z0-9-]*[a-z0-9])?-preview$/.test(label) || suffix.join(".") !== zone) return false;
  try {
    const target = new URL("https://" + host);
    const origin = new URL(management);
    return target.hostname === host && target.origin === "https://" + host && origin.protocol === "https:" &&
      origin.hostname !== zone && !origin.hostname.endsWith("." + zone);
  } catch {
    return false;
  }
}

export async function loadPreviewAccess(client: ApiClient, props: PreviewProps, management: string, signal: AbortSignal): Promise<AccessTarget> {
  const { scope, groupId, candidate } = props;
  assertResponse(eligiblePreview(props, Date.now()));
  const status = await client.get(accessPath, { path: pathFor(props), signal });
  signal.throwIfAborted();
  assertResponse(status?.groupRef === groupId && status.projectRef === scope.project && typeof status.canShare === "boolean" &&
    (!props.reader || !status.canShare) && Array.isArray(status.targets) && status.targets.length <= 100);
  const rows = status.targets.filter((row) => row.number === candidate.number);
  const row = rows[0];
  assertResponse(rows.length === 1 && !!row);
  assertResponse(row.generation === candidate.generation && row.headSha === candidate.headSha &&
    row.environmentRef === candidate.environmentRef && row.applicationRef === candidate.applicationRef &&
    Date.parse(row.expiresAt) === Date.parse(candidate.expiresAt ?? "") && Date.parse(row.expiresAt) > Date.now() &&
    verifiedHost(status.zone, row.host, row.number, management) && Array.isArray(row.links) && row.links.length <= 100 &&
    (status.canShare || row.links.length === 0) && new Set(row.links.map((link) => link.id)).size === row.links.length &&
    row.links.every((link) => validId(link.id) && Date.parse(link.expiresAt) <= Date.parse(row.expiresAt)));
  return { ...row, canShare: status.canShare, zone: status.zone, management };
}

async function verifiedOptions(client: ApiClient, props: PreviewProps, operation: "sharePreview" | "revokePreview",
  body: Record<string, string | number>, factor: ActionFactor, options: WriteOptions) {
  const proof = await proveAction(client, {
    operation, orgRef: props.scope.org, projectRef: props.scope.project, targetRef: props.groupId,
    requestDigest: await actionDigest(body),
  }, factor, options.signal);
  options.signal.throwIfAborted();
  assertResponse(eligiblePreview(props, Date.now()));
  return { ...options, headers: { ...options.headers, "Codename-Step-Up": proof } };
}

export async function changePreviewAccess(
  client: ApiClient, props: PreviewProps, target: AccessTarget, request: PreviewRequest, options: WriteOptions,
): Promise<PreviewReceipt> {
  const { generation, headSha, number, host } = target;
  const { scope, groupId, candidate } = props;
  const path = pathFor(props);
  options.signal.throwIfAborted();
  assertResponse(eligiblePreview(props, Date.now()) && verifiedHost(target.zone, host, number, target.management) && target.generation === candidate.generation &&
    headSha === candidate.headSha && number === candidate.number && target.environmentRef === candidate.environmentRef &&
    target.applicationRef === candidate.applicationRef && Date.parse(target.expiresAt) === Date.parse(candidate.expiresAt ?? "") &&
    (request.kind === "open" || (!props.reader && target.canShare)));
  if (request.kind === "revoke") {
    assertResponse(validId(request.id) && target.links.some((link) => link.id === request.id));
    const body = { generation, headSha, linkRef: request.id, number };
    const proof = await verifiedOptions(client, props, "revokePreview", body, request.factor, options);
    const result = await client.post(`${accessPath}/revoke`, { ...proof, path, body });
    options.signal.throwIfAborted();
    assertResponse(result?.id === request.id && Number.isFinite(Date.parse(result.revokedAt)));
    return { kind: "revoke", id: result.id };
  }
  let issued: Schemas["IssuedPreviewAccess"];
  if (request.kind === "share") {
    assertResponse(Number.isSafeInteger(request.ttlSeconds) && request.ttlSeconds > 0 && request.ttlSeconds <= 604800);
    // This lexical key order matches the CLI and the typed Go request.
    const body = { generation, headSha, number, ttlSeconds: request.ttlSeconds };
    const proof = await verifiedOptions(client, props, "sharePreview", body, request.factor, options);
    issued = await client.post(`${accessPath}/share`, { ...proof, path, body });
  } else {
    issued = await client.post(`${accessPath}/open`, { ...options, path, body: { generation, headSha, number } });
  }
  options.signal.throwIfAborted();
  const now = Date.now();
  const expires = Date.parse(issued?.expiresAt);
  const exchange = Date.parse(issued?.exchangeBefore);
  assertResponse(validId(issued?.id) && issued.groupRef === groupId && issued.projectRef === scope.project &&
    issued.number === number && issued.generation === generation && issued.headSha === headSha && issued.host === host &&
    issued.environmentRef === candidate.environmentRef && now < exchange && exchange <= expires &&
    expires <= Date.parse(target.expiresAt) && typeof issued.token === "string" && issued.token.length <= 4096 &&
    /^[A-Za-z0-9_-]+[.][A-Za-z0-9_-]{86}$/.test(issued.token) &&
    (request.kind === "open" ? exchange <= now + 65_000 && expires <= now + 43_205_000 :
      exchange === expires && expires <= now + request.ttlSeconds * 1000 + 5_000));
  const url = "https://" + host + exchangePath + "#" + issued.token;
  return request.kind === "open" ? { kind: "open", url } :
    { kind: "share", link: { id: issued.id, expiresAt: issued.expiresAt, url } };
}
