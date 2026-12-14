// Mock handlers for the v0.3 read-only screens: domains and tunnels (SC-12).
// Registers the tunnel and provider-account reads, which api.ts does not answer;
// listRoute/getRoute are answered by api.ts from the routes in fixtures.ts
// (shop and api: edge, wiki: the tunnel below; beta, admin, partners and static
// show pending and failed ownership, a failed and an expiring certificate, and
// DNS drift). Route states belong there, not here.
import type { Schemas } from "../../../src/api/types";
import type { RouteFn } from "../api";
import { notFound } from "../contract";
import { ID, KINDS, uid } from "../fixtures";

type S = Schemas;

const API_VERSION: S["APIVersion"] = "codename.example/v1alpha1";
const DAY = 86_400;

/** The tunnels and accounts of the demo organization (ID kind "f", numbers 0x30… and 0x40…). */
export const TUNNEL = {
  /** Carries wiki.hanbit.example (fixtures.ts routes). */
  wiki: uid(KINDS.other, 0x30),
  rotating: uid(KINDS.other, 0x31),
  lost: uid(KINDS.other, 0x32),
  gone: uid(KINDS.other, 0x33),
} as const;
export const ACCOUNT = {
  cloudflare: uid(KINDS.other, 0x40),
  tailscale: uid(KINDS.other, 0x41),
} as const;

export interface DomainsDemo {
  tunnels: S["Tunnel"][];
  accounts: S["ProviderAccount"][];
}

/** The demo data, with times relative to `now` (ms). */
export function buildDomainsDemo(now: number): DomainsDemo {
  const at = (secondsAgo: number) => new Date(now - secondsAgo * 1000).toISOString();
  const condition = (type: string, status: S["Condition"]["status"], reason: string, ago: number, message?: string): S["Condition"] => ({
    type,
    status,
    reason,
    ...(message === undefined ? {} : { message }),
    lastTransitionTime: at(ago),
  });
  const tunnel = (
    uidValue: string,
    name: string,
    groupRef: string,
    accountRef: string,
    createdAgo: number,
    generation: number,
    status: Omit<S["Tunnel"]["status"], "observedGeneration" | "conditions"> & { conditions?: S["Condition"][] },
  ): S["Tunnel"] => ({
    apiVersion: API_VERSION,
    kind: "Tunnel",
    metadata: {
      uid: uidValue,
      name,
      generation,
      resourceVersion: String(generation * 7),
      createdAt: at(createdAgo),
      updatedAt: at(5 * 60),
      org: ID.org.main,
    },
    spec: { groupRef, providerAccountRef: accountRef },
    status: { observedGeneration: generation, conditions: [], ...status },
  });
  const account = (uidValue: string, name: string, spec: S["ProviderAccount"]["spec"], status: Omit<S["ProviderAccount"]["status"], "observedGeneration" | "conditions"> & { conditions?: S["Condition"][] }): S["ProviderAccount"] => ({
    apiVersion: API_VERSION,
    kind: "ProviderAccount",
    metadata: { uid: uidValue, name, generation: 1, resourceVersion: "3", createdAt: at(90 * DAY), updatedAt: at(DAY), org: ID.org.main },
    spec,
    status: { observedGeneration: 1, conditions: [], ...status },
  });

  const tunnels: S["Tunnel"][] = [
    tunnel(TUNNEL.wiki, "k3s-prod-tunnel", ID.group.k3s, ACCOUNT.cloudflare, 60 * DAY, 2, {
      phase: "Connected",
      providerTunnelId: "7c1d3f6a-52b4-4e0a-9d8e-1f2a3b4c5d6e",
      connectorCount: 2,
      lastCheckedAt: at(70),
      conditions: [condition("ConnectorsHealthy", "True", "TwoConnectorsConnected", 3 * DAY)],
    }),
    tunnel(TUNNEL.rotating, "seoul-edge-tunnel", ID.group.seoul, ACCOUNT.cloudflare, 120 * DAY, 5, {
      phase: "Rotating",
      providerTunnelId: "2b9e8c4d-1a37-4f65-8c0b-9e7d6a5f4c3b",
      connectorCount: 3,
      lastCheckedAt: at(25),
      conditions: [
        condition("ConnectorsHealthy", "True", "NewTokenConnected", 6 * 60),
        condition("RotationProgress", "Unknown", "OldConnectionsDraining", 2 * 60, "새 연결 2개를 확인했고 이전 연결 1개를 정리하는 중입니다."),
      ],
    }),
    tunnel(TUNNEL.lost, "busan-ts-tunnel", ID.group.busan, ACCOUNT.tailscale, 30 * DAY, 1, {
      phase: "Disconnected",
      providerTunnelId: "e4a1b7c2-93d5-4860-b1f2-0c8d7e6a5b49",
      connectorCount: 0,
      lastCheckedAt: at(9 * 60),
      conditions: [condition("ConnectorsHealthy", "False", "NoConnectorConnected", 42 * 60, "연결된 커넥터가 없습니다. 마지막 연결은 42분 전에 끊겼습니다.")],
    }),
    tunnel(TUNNEL.gone, "old-lab-tunnel", ID.group.busan, ACCOUNT.cloudflare, 200 * DAY, 4, {
      phase: "Deleted",
      lastCheckedAt: at(20 * DAY),
      conditions: [],
    }),
  ];
  const accounts: S["ProviderAccount"][] = [
    account(ACCOUNT.cloudflare, "cloudflare-hanbit", { type: "cloudflare", accountId: "4f8a2c1e9b6d7035a1c2e4f6b8d0a3c5", credentialRef: uid(KINDS.other, 0x50), zoneRefs: ["hanbit.example"] }, { phase: "Ready", lastVerifiedAt: at(DAY) }),
    account(ACCOUNT.tailscale, "tailnet-hanbit", { type: "tailscale", accountId: "hanbit-labs.ts.net", credentialRef: uid(KINDS.other, 0x51), allowedTags: ["tag:codename-server"] }, { phase: "Degraded", lastVerifiedAt: at(2 * DAY), conditions: [condition("ScopeVerified", "False", "ExcessPermissions", 2 * DAY)] }),
  ];
  return { tunnels, accounts };
}

export function register(route: RouteFn): void {
  const demo = (ctx: { now: () => number }) => buildDomainsDemo(ctx.now());
  const inOrg = (orgId: string): boolean => {
    if (orgId === ID.org.main) return true;
    if (orgId === ID.org.sandbox) return false;
    throw notFound("조직");
  };

  route("get", "/api/v1/organizations/{orgId}/tunnels", "listTunnel", (ctx) => {
    const groupRef = ctx.query("groupRef");
    const all = inOrg(ctx.path.orgId) ? demo(ctx).tunnels : [];
    return ctx.page(
      all.filter((t) => groupRef === undefined || t.spec.groupRef === groupRef).sort((a, b) => a.metadata.name.localeCompare(b.metadata.name)),
    );
  });
  route("get", "/api/v1/organizations/{orgId}/tunnels/{tunnelId}", "getTunnel", (ctx) => {
    const found = inOrg(ctx.path.orgId) ? demo(ctx).tunnels.find((t) => t.metadata.uid === ctx.path.tunnelId) : undefined;
    if (!found) throw notFound("터널");
    return found;
  });
  route("get", "/api/v1/organizations/{orgId}/provider-accounts", "listProviderAccount", (ctx) =>
    ctx.page(inOrg(ctx.path.orgId) ? demo(ctx).accounts : []),
  );
  route("get", "/api/v1/organizations/{orgId}/provider-accounts/{providerAccountId}", "getProviderAccount", (ctx) => {
    const found = inOrg(ctx.path.orgId) ? demo(ctx).accounts.find((a) => a.metadata.uid === ctx.path.providerAccountId) : undefined;
    if (!found) throw notFound("공급자 계정");
    return found;
  });
}

