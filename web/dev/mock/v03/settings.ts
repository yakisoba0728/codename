// Mock handlers for the v0.3 read-only screens: settings (secrets and
// notifications). Register routes with the route() function api.ts passes in
// (same contract as the routes in api.ts) and keep this module's demo data
// here, not in fixtures.ts, so screens can be built in parallel.
//
// Demo data, all in the hanbit-labs organization (the sandbox organization has
// none, for the empty state):
// - Secrets: metadata only, like the real API. DATABASE_URL uses the secretRef
//   ID that the storefront api app declares in fixtures.ts, so the two match.
//   Every phase the screen styles is shown once: Ready, Progressing (rotating),
//   Degraded with needsReview, Pending, Decommissioned (revoked, unused).
// - Notifications: delivered, failed, never delivered, pending and a disabled
//   channel, with event lists long enough to fold.
import type { Schemas } from "../../../src/api/types";
import type { RouteFn } from "../api";
import { notFound } from "../contract";
import { ID, KINDS, uid, type World } from "../fixtures";

type S = Schemas;
type SecretRef = S["SecretRef"];
type Notification = S["NotificationSummary"];

const API_VERSION = "codename.example/v1alpha1" as const;
const DAY = 86_400;

const secretId = (n: number) => uid(KINDS.other, 0x40 + n);
/** Notification IDs: their own tail so they never collide with the world's objects. */
const notificationId = (n: number) => `00000000-0000-4000-8000-0000000a1e${n.toString(16).padStart(2, "0")}`;

interface SecretSeed {
  n: number;
  name: string;
  key: string;
  /** The narrowest scope: an environment (its project follows), a project, or the organization. */
  scope: { project?: string; environment?: string };
  version: number;
  phase: S["CommonPhase"];
  createdAgo: number;
  changedAgo: number;
  usedBy: { kind: S["SubjectRef"]["kind"]; uid: string }[];
  needsReview?: boolean;
  message?: string;
}

const SECRETS: readonly SecretSeed[] = [
  {
    n: 0,
    name: "storefront-database-url",
    key: "DATABASE_URL",
    scope: { environment: ID.env.storefrontProd },
    version: 3,
    phase: "Ready",
    createdAgo: 90 * DAY,
    changedAgo: 6 * DAY,
    usedBy: [{ kind: "Application", uid: ID.app.shopApi }],
  },
  {
    n: 1,
    name: "storefront-stripe-key",
    key: "STRIPE_API_KEY",
    scope: { environment: ID.env.storefrontProd },
    version: 2,
    phase: "Ready",
    createdAgo: 60 * DAY,
    changedAgo: 21 * DAY,
    usedBy: [
      { kind: "Application", uid: ID.app.shopApi },
      { kind: "Application", uid: ID.app.shopWeb },
    ],
  },
  {
    n: 2,
    name: "storefront-session-secret",
    key: "SESSION_SECRET",
    scope: { project: ID.project.storefront },
    version: 1,
    phase: "Ready",
    createdAgo: 120 * DAY,
    changedAgo: 120 * DAY,
    usedBy: [
      { kind: "Application", uid: ID.app.shopWeb },
      { kind: "Application", uid: ID.app.stagingWeb },
    ],
  },
  {
    n: 3,
    name: "registry-pull-token",
    key: "REGISTRY_PULL_TOKEN",
    scope: {},
    version: 5,
    phase: "Ready",
    createdAgo: 200 * DAY,
    changedAgo: 14 * DAY,
    usedBy: [{ kind: "Server", uid: ID.server.seoulApp01 }],
  },
  {
    n: 4,
    name: "tools-smtp-password",
    key: "SMTP_PASSWORD",
    scope: { environment: ID.env.toolsProd },
    version: 4,
    phase: "Degraded",
    createdAgo: 150 * DAY,
    changedAgo: 2 * DAY,
    usedBy: [{ kind: "Application", uid: ID.app.wiki }],
    needsReview: true,
    message: "배포 대상 한 곳에서 이전 버전이 아직 쓰입니다.",
  },
  {
    n: 5,
    name: "storefront-webhook-signing",
    key: "WEBHOOK_SIGNING_KEY",
    scope: { environment: ID.env.storefrontProd },
    version: 6,
    phase: "Progressing",
    createdAgo: 80 * DAY,
    changedAgo: 0.05 * DAY,
    usedBy: [{ kind: "Application", uid: ID.app.shopApi }],
    message: "새 버전을 대상에 전달하는 중입니다.",
  },
  {
    n: 6,
    name: "staging-analytics-key",
    key: "ANALYTICS_KEY",
    scope: { environment: ID.env.storefrontStaging },
    version: 1,
    phase: "Pending",
    createdAgo: 0.02 * DAY,
    changedAgo: 0.02 * DAY,
    usedBy: [],
  },
  {
    n: 7,
    name: "legacy-cdn-token",
    key: "CDN_TOKEN",
    scope: { project: ID.project.internalTools },
    version: 2,
    phase: "Decommissioned",
    createdAgo: 300 * DAY,
    changedAgo: 45 * DAY,
    usedBy: [],
  },
];

function secretsOf(world: World, orgId: string, now: number): SecretRef[] {
  const at = (days: number) => new Date(now - days * DAY * 1000).toISOString();
  return SECRETS.map((seed): SecretRef => {
    const environment = seed.scope.environment;
    const project = seed.scope.project ?? world.environments.find((e) => e.metadata.uid === environment)?.metadata.project;
    return {
      apiVersion: API_VERSION,
      kind: "SecretRef",
      metadata: {
        uid: secretId(seed.n),
        name: seed.name,
        generation: seed.version,
        resourceVersion: String(seed.version * 7),
        createdAt: at(seed.createdAgo / DAY),
        updatedAt: at(seed.changedAgo / DAY),
        org: orgId,
        ...(project === undefined ? {} : { project }),
        ...(environment === undefined ? {} : { environment }),
      },
      spec: { key: seed.key, version: seed.version },
      status: {
        phase: seed.phase,
        observedGeneration: seed.phase === "Progressing" || seed.phase === "Pending" ? seed.version - 1 : seed.version,
        conditions:
          seed.message === undefined
            ? []
            : [
                {
                  type: "Delivered",
                  status: seed.phase === "Degraded" ? "False" : "Unknown",
                  reason: seed.phase === "Degraded" ? "StaleVersionInUse" : "Rotating",
                  message: seed.message,
                  lastTransitionTime: at(seed.changedAgo / DAY),
                },
              ],
        version: seed.version,
        usedBy: seed.usedBy,
        ...(seed.needsReview === true ? { needsReview: true } : {}),
      },
    };
  });
}

const EVENTS = {
  release: ["example.codename.release.failed", "example.codename.release.rolled_back"],
  health: ["example.codename.app.degraded", "example.codename.server.lost"],
  backup: ["example.codename.backup.failed"],
  cert: ["example.codename.route.certificate_expiring"],
  storage: ["example.codename.storage.low"],
};

function notificationsOf(now: number): Notification[] {
  const ago = (seconds: number) => new Date(now - seconds * 1000).toISOString();
  return [
    {
      uid: notificationId(1),
      name: "ops-webhook",
      eventTypes: [...EVENTS.release, ...EVENTS.health, ...EVENTS.backup, ...EVENTS.cert, ...EVENTS.storage],
      enabled: true,
      generation: 4,
      lastDeliveryAt: ago(12 * 60),
      lastDeliveryStatus: "delivered",
    },
    {
      uid: notificationId(2),
      name: "oncall-webhook",
      eventTypes: [...EVENTS.health, ...EVENTS.backup],
      enabled: true,
      generation: 2,
      lastDeliveryAt: ago(3 * 3600),
      lastDeliveryStatus: "failed",
    },
    {
      uid: notificationId(3),
      name: "staging-webhook",
      eventTypes: EVENTS.release,
      enabled: true,
      generation: 1,
    },
    {
      uid: notificationId(4),
      name: "chat-bridge",
      eventTypes: EVENTS.health,
      enabled: true,
      generation: 3,
      lastDeliveryAt: ago(25),
      lastDeliveryStatus: "pending",
    },
    {
      uid: notificationId(5),
      name: "archive-webhook",
      eventTypes: [],
      enabled: false,
      generation: 7,
      lastDeliveryAt: ago(12 * DAY),
      lastDeliveryStatus: "delivered",
    },
  ];
}

export function register(route: RouteFn): void {
  const orgOf = (world: World, orgId: string) => {
    const org = world.orgs.find((o) => o.metadata.uid === orgId);
    if (!org) throw notFound("조직");
    return org;
  };
  /** Only the main organization has secrets and channels; the sandbox organization is empty. */
  const hasData = (orgId: string) => orgId === ID.org.main;

  route("get", "/api/v1/organizations/{orgId}/secret-refs", "listSecrets", (ctx) => {
    orgOf(ctx.world, ctx.path.orgId);
    const projectRef = ctx.query("projectRef");
    const environmentRef = ctx.query("environmentRef");
    const all = hasData(ctx.path.orgId) ? secretsOf(ctx.world, ctx.path.orgId, ctx.now()) : [];
    return ctx.page(
      all
        .filter((s) => projectRef === undefined || s.metadata.project === projectRef)
        .filter((s) => environmentRef === undefined || s.metadata.environment === environmentRef)
        .sort((a, b) => a.metadata.name.localeCompare(b.metadata.name)),
    );
  });
  route("get", "/api/v1/organizations/{orgId}/secret-refs/{secretRefId}", "getSecret", (ctx) => {
    orgOf(ctx.world, ctx.path.orgId);
    const secret = hasData(ctx.path.orgId)
      ? secretsOf(ctx.world, ctx.path.orgId, ctx.now()).find((s) => s.metadata.uid === ctx.path.secretRefId)
      : undefined;
    if (!secret) throw notFound("시크릿");
    return secret;
  });

  route("get", "/api/v1/organizations/{orgId}/notifications", "listNotification", (ctx) => {
    orgOf(ctx.world, ctx.path.orgId);
    const all = hasData(ctx.path.orgId) ? notificationsOf(ctx.now()) : [];
    return ctx.page([...all].sort((a, b) => a.name.localeCompare(b.name)));
  });
  route("get", "/api/v1/organizations/{orgId}/notifications/{notificationId}", "getNotification", (ctx) => {
    orgOf(ctx.world, ctx.path.orgId);
    const channel = hasData(ctx.path.orgId)
      ? notificationsOf(ctx.now()).find((n) => n.uid === ctx.path.notificationId)
      : undefined;
    if (!channel) throw notFound("알림 채널");
    return channel;
  });
}
