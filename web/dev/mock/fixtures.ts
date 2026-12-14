// Demo data for the development mock: one coherent installation, typed with
// the generated OpenAPI schemas so a contract change breaks tsc. Times are
// relative to `now` (buildWorld), so "last seen 6 seconds ago" stays true
// however long the dev server runs.
//
// IDs follow one pattern so links between screens work and are easy to read:
// 00000000-0000-4000-8000-000000000<kind><nn>, kind = one hex digit (KINDS).
// Add new objects with the next free number of their kind, and point every
// reference (org, project, environment, groupRef, revisionRef, ...) at an
// object that exists; api.test.ts checks the references.
import type { Cluster, Organization, Schemas, Server } from "../../src/api/types";

type S = Schemas;
export type Project = S["Project"];
export type Environment = S["Environment"];
export type Application = S["Application"];
export type Revision = S["Revision"];
export type Release = S["Release"];
export type Target = S["Target"];
export type PlacementGroup = S["PlacementGroup"];
export type Assignment = S["Assignment"];
export type Route = S["Route"];
export type Operation = S["Operation"];
export type OperationPhase = S["OperationPhase"];
export type ChangePlan = S["ChangePlan"];
export type UntrustedBlock = S["UntrustedBlock"];

const API_VERSION = "codename.example/v1alpha1" as const;

/** First hex digit of the last UUID group's tail, per object kind. */
export const KINDS = {
  org: "0",
  server: "1",
  cluster: "2",
  project: "3",
  environment: "4",
  application: "5",
  revision: "6",
  release: "7",
  operation: "8",
  changePlan: "9",
  assignment: "a",
  target: "b",
  placementGroup: "c",
  placement: "d",
  artifact: "e",
  other: "f", // subject, cluster nodes, routes, pods
} as const;

export function uid(kind: string, n: number): string {
  return `00000000-0000-4000-8000-000000000${kind}${n.toString(16).padStart(2, "0")}`;
}

export const ID = {
  subject: uid(KINDS.other, 0x01),
  org: { main: uid(KINDS.org, 0xa1), sandbox: uid(KINDS.org, 0xa2) },
  server: {
    seoulApp01: uid(KINDS.server, 1),
    seoulApp02: uid(KINDS.server, 2),
    seoulEdge01: uid(KINDS.server, 3),
    busanApp03: uid(KINDS.server, 4),
    labNode07: uid(KINDS.server, 5),
    newNode08: uid(KINDS.server, 6),
    gwangjuApp04: uid(KINDS.server, 7),
    oldBatch01: uid(KINDS.server, 8),
  },
  cluster: { prodK3s: uid(KINDS.cluster, 1), stagingK3s: uid(KINDS.cluster, 2), analyticsK8s: uid(KINDS.cluster, 3) },
  project: { storefront: uid(KINDS.project, 1), internalTools: uid(KINDS.project, 2), batchJobs: uid(KINDS.project, 3) },
  env: {
    storefrontProd: uid(KINDS.environment, 1),
    storefrontStaging: uid(KINDS.environment, 2),
    toolsProd: uid(KINDS.environment, 3),
    toolsStaging: uid(KINDS.environment, 4),
    batchProd: uid(KINDS.environment, 5),
  },
  app: {
    shopWeb: uid(KINDS.application, 1),
    shopApi: uid(KINDS.application, 2),
    shopAdmin: uid(KINDS.application, 3),
    stagingWeb: uid(KINDS.application, 4),
    stagingApi: uid(KINDS.application, 5),
    wiki: uid(KINDS.application, 6),
    statusPage: uid(KINDS.application, 7),
    stagingWiki: uid(KINDS.application, 8),
  },
  target: {
    seoulApp01: uid(KINDS.target, 1),
    seoulApp02: uid(KINDS.target, 2),
    busanApp03: uid(KINDS.target, 3),
    prodK3s: uid(KINDS.target, 4),
    stagingK3s: uid(KINDS.target, 5),
  },
  group: { seoul: uid(KINDS.placementGroup, 1), busan: uid(KINDS.placementGroup, 2), k3s: uid(KINDS.placementGroup, 3) },
  operation: {
    apiDeploy: uid(KINDS.operation, 1),
    webDeploy: uid(KINDS.operation, 2),
    stagingApiBuildFailed: uid(KINDS.operation, 3),
    adminRestart: uid(KINDS.operation, 4),
    wikiDeploy: uid(KINDS.operation, 5),
    serverAdd: uid(KINDS.operation, 6),
    statusPageDeploy: uid(KINDS.operation, 7),
    statusPageRollback: uid(KINDS.operation, 8),
    stagingWebDeploy: uid(KINDS.operation, 9),
    stagingApiDeploy: uid(KINDS.operation, 10),
  },
  plan: {
    apiDeploy: uid(KINDS.changePlan, 1),
    wikiFirstDeploy: uid(KINDS.changePlan, 2),
    serverRemove: uid(KINDS.changePlan, 3),
    routeSet: uid(KINDS.changePlan, 4),
    /** SC-14: the plans of the superseded, denied and approved demo approvals. */
    webSuperseded: uid(KINDS.changePlan, 5),
    edgeDenied: uid(KINDS.changePlan, 6),
    adminReady: uid(KINDS.changePlan, 7),
  },
} as const;

// ---------------------------------------------------------------------------
// Small deterministic helpers.

/** FNV-1a based hex string; stands in for digests and SHAs (format only). */
export function hex(seed: string, length: number): string {
  let out = "";
  let h = 2166136261;
  while (out.length < length) {
    for (const ch of `${seed}:${out.length}`) {
      h ^= ch.charCodeAt(0);
      h = Math.imul(h, 16777619) >>> 0;
    }
    out += h.toString(16).padStart(8, "0");
  }
  return out.slice(0, length);
}

const digest = (seed: string) => `sha256:${hex(seed, 64)}`;
const gitSha = (seed: string) => hex(`git:${seed}`, 40);

export function untrusted(source: string, text: string, truncated = false): UntrustedBlock {
  return { untrusted: true, source, text, truncated };
}

const GiB = 1024 ** 3;

// ---------------------------------------------------------------------------
// Static shape of the installation: the parts that do not depend on time.

interface EnvScope {
  org: string;
  project: string;
  environment: string;
}

const SCOPE = {
  storefrontProd: { org: ID.org.main, project: ID.project.storefront, environment: ID.env.storefrontProd },
  storefrontStaging: { org: ID.org.main, project: ID.project.storefront, environment: ID.env.storefrontStaging },
  toolsProd: { org: ID.org.main, project: ID.project.internalTools, environment: ID.env.toolsProd },
  toolsStaging: { org: ID.org.main, project: ID.project.internalTools, environment: ID.env.toolsStaging },
} as const satisfies Record<string, EnvScope>;

/** Log behaviour of one application (getAppLogs). */
export interface LogProfile {
  /** One record every periodSec seconds, at fixed slots since the epoch. */
  periodSec: number;
  /** Text of slot k. */
  line: (k: number) => { service: string; text: string; truncated?: boolean };
  /** Slots k with (k mod cycle) in [from, to) are lost upstream and reported as one gap. */
  gap?: { cycle: number; from: number; to: number };
}

/** Timeline of an operation for streamOperation: progress and log records. */
export interface OperationScript {
  steps: Array<{ phase: OperationPhase; logs?: Array<{ text: string; stream?: "build" | "runtime"; service?: string }> }>;
  /** Lines repeated while the operation is still running (live tail of a follow stream). */
  live?: string[];
}

export interface World {
  now: number;
  orgs: Organization[];
  servers: Server[];
  clusters: Cluster[];
  targets: Target[];
  groups: PlacementGroup[];
  projects: Project[];
  environments: Environment[];
  applications: Application[];
  revisions: Revision[];
  releases: Release[];
  assignments: Assignment[];
  /** Placement UIDs (ReleaseSpec.placementRefs, AssignmentSpec.placementRef) by application placement. */
  placements: Array<{ uid: string; applicationRef: string; name: string; groupRef: string }>;
  routes: Route[];
  operations: Operation[];
  changePlans: ChangePlan[];
  logs: Record<string, LogProfile>;
  scripts: Record<string, OperationScript>;
}

const pick = <T>(items: readonly T[], k: number): T => items[((k % items.length) + items.length) % items.length] as T;

const LOGS: Record<string, LogProfile> = {
  [ID.app.shopWeb]: {
    periodSec: 3,
    line: (k) => ({
      service: "web",
      text: pick(
        [
          `GET /products/${1000 + (k % 397)} 200 ${12 + (k % 40)}ms`,
          `GET /cart 200 ${8 + (k % 15)}ms`,
          `POST /api/cart/items 201 ${30 + (k % 60)}ms`,
          `[info] 상품 목록 캐시 적중률 ${88 + (k % 11)}%`,
          `GET /search?q=%EA%B2%A8%EC%9A%B8+%EC%BD%94%ED%8A%B8 200 ${40 + (k % 90)}ms`,
          `GET /healthz 200 1ms`,
          `[warn] 이미지 CDN 응답 지연 ${600 + (k % 400)}ms (https://cdn.hanbit.example/p/${k % 50}.webp)`,
        ],
        k,
      ),
    }),
  },
  [ID.app.shopApi]: {
    periodSec: 2,
    line: (k) =>
      k % 5 === 0
        ? {
            service: "worker",
            text: `{"level":"info","msg":"주문 알림 발송","queue":"order-events","orderId":"ORD-${20261215000 + k}","attempt":1}`,
          }
        : {
            service: "api",
            text: pick(
              [
                `{"level":"info","msg":"주문 생성","orderId":"ORD-${20261215000 + k}","amount":${(k % 9) * 5000 + 12900},"ms":${20 + (k % 30)}}`,
                `{"level":"info","msg":"쿠폰 검증","coupon":"WINTER${k % 20}","valid":${k % 3 !== 0}}`,
                `{"level":"debug","msg":"db pool","active":${3 + (k % 6)},"idle":${10 - (k % 6)}}`,
                `{"level":"warn","msg":"결제사 응답 지연","provider":"pg-a","ms":${1500 + (k % 900)}}`,
              ],
              k,
            ),
          },
  },
  [ID.app.shopAdmin]: {
    periodSec: 6,
    line: (k) => ({
      service: "admin",
      ...pick<{ text: string; truncated?: boolean }>(
        [
          { text: `[info] 관리자 로그인 admin@hanbit.example (MFA)` },
          { text: `[warn] heap 사용량 ${86 + (k % 12)}% (limit 512Mi)` },
          { text: `Error: connect ECONNREFUSED 10.42.0.15:5432\n    at TCPConnectWrap.afterConnect [as oncomplete] (node:net:1611:16)` },
          { text: `[info] 정산 리포트 생성 완료 (${k % 31 + 1}일분)` },
          { text: `DATABASE_URL=postgres://admin:[REDACTED]@db.internal:5432/shop 연결 재시도` },
          { text: `<script>alert("로그는 텍스트로만 보여야 합니다")</script> https://evil.example/login` },
          {
            text: `FATAL heap out of memory\n${Array.from({ length: 40 }, (_, i) => `    at Object.<anonymous> (/app/dist/report-${i}.js:${i * 7 + 1}:${i + 3})`).join("\n")}`,
            truncated: true,
          },
        ],
        k,
      ),
    }),
  },
  [ID.app.stagingWeb]: {
    periodSec: 20,
    line: (k) => ({ service: "web", text: pick([`GET / 200 ${20 + (k % 30)}ms`, `GET /healthz 200 1ms`, `[info] 스테이징 빌드 ${k % 7}`], k) }),
  },
  [ID.app.stagingApi]: {
    periodSec: 5,
    gap: { cycle: 120, from: 60, to: 84 },
    line: (k) => ({
      service: k % 4 === 0 ? "worker" : "api",
      text: pick([`{"level":"info","msg":"health ok"}`, `{"level":"info","msg":"테스트 주문","n":${k % 100}}`, `{"level":"error","msg":"외부 API 401","provider":"sandbox-pg"}`], k),
    }),
  },
  [ID.app.wiki]: {
    periodSec: 45,
    line: (k) => ({ service: "wiki", text: pick([`[info] 문서 저장: 온보딩/${k % 12}`, `[info] 검색 색인 갱신 ${k % 300}건`, `GET /healthz 200`], k) }),
  },
  [ID.app.statusPage]: {
    periodSec: 15,
    line: (k) => ({ service: "status", text: pick([`probe shop.hanbit.example 200 ${80 + (k % 40)}ms`, `probe api.hanbit.example 200 ${60 + (k % 30)}ms`, `[warn] probe wiki 응답 없음 (timeout 5s)`], k) }),
  },
};

const BUILD_LOGS = [
  "#1 [internal] load build definition from Dockerfile",
  "#4 [deps 1/2] COPY package.json package-lock.json ./",
  "#5 [deps 2/2] RUN npm ci --omit=dev",
  "#7 [build 3/4] RUN npm run build",
  "#9 exporting to image",
];

function deployScript(service: string, until: OperationPhase, options: { build?: boolean; failAtBuild?: boolean } = {}): OperationScript {
  const order: OperationPhase[] = ["Queued", "Resolve", "Build", "Publish", "Prepare", "Verify", "Shift", "Drain", "Succeeded"];
  const logs: Partial<Record<OperationPhase, OperationScript["steps"][number]["logs"]>> = {
    Queued: [{ text: "작업 접수: 계획 digest 확인 완료" }],
    Resolve: [{ text: `소스 확인: github.com/hanbit-labs/storefront@main (${gitSha(service).slice(0, 7)})` }],
    Build: BUILD_LOGS.map((text) => ({ text, stream: "build" as const, service })),
    Publish: [{ text: `이미지 게시: registry.hanbit.example/storefront/${service}@${digest(service).slice(0, 19)}…` }],
    Prepare: [{ text: "배치 계산: seoul-docker 그룹 서버 2대" }, { text: "seoul-app-01: 이미지 받기 완료" }],
    Verify: [{ text: "readiness GET /healthz 200 (2/2)", stream: "runtime", service }],
    Shift: [{ text: "트래픽 전환: 새 릴리스 50%" }],
    Drain: [{ text: "이전 릴리스 연결 정리 (drainTimeout 30s)" }],
    Succeeded: [{ text: "배포 완료" }],
  };
  const steps: OperationScript["steps"] = [];
  for (const phase of order) {
    if (phase === "Build" && options.build === false) continue;
    if (phase === "Build" && options.failAtBuild) {
      steps.push({
        phase,
        logs: [
          ...BUILD_LOGS.slice(0, 4).map((text) => ({ text, stream: "build" as const, service })),
          { text: "src/order.ts(42,17): error TS2339: Property 'coupon' does not exist on type 'Order'.", stream: "build", service },
          { text: '#7 ERROR: process "/bin/sh -c npm run build" did not complete successfully: exit code: 2', stream: "build", service },
        ],
      });
      steps.push({ phase: "Failed", logs: [{ text: "빌드 실패: E-BUILD-001" }] });
      return { steps };
    }
    steps.push({ phase, logs: logs[phase] ?? [] });
    if (phase === until) break;
  }
  return { steps };
}

// ---------------------------------------------------------------------------

/** The whole installation as seen at `now` (ms since the epoch). */
export function buildWorld(now: number): World {
  const at = (secondsAgo: number) => new Date(now - secondsAgo * 1000).toISOString();
  const DAY = 86_400;

  const installMeta = (uid: string, name: string, createdAgo: number, generation = 1) => ({
    uid,
    name,
    generation,
    resourceVersion: String(generation * 10 + 1),
    createdAt: at(createdAgo),
    updatedAt: at(Math.min(createdAgo, 6 * 3600)),
  });
  const orgMeta = (uid: string, name: string, org: string, createdAgo: number, generation = 1, updatedAgo = createdAgo) => ({
    ...installMeta(uid, name, createdAgo, generation),
    updatedAt: at(updatedAgo),
    org,
  });
  const envMeta = (uid: string, name: string, scope: EnvScope, createdAgo: number, generation = 1, updatedAgo = createdAgo) => ({
    ...orgMeta(uid, name, scope.org, createdAgo, generation, updatedAgo),
    project: scope.project,
    environment: scope.environment,
  });
  const cond = (type: string, status: "True" | "False" | "Unknown", reason: string, message: string | undefined, ago: number): S["Condition"] => ({
    type,
    status,
    reason,
    ...(message === undefined ? {} : { message }),
    lastTransitionTime: at(ago),
  });

  // --- Organizations -------------------------------------------------------
  const orgs: Organization[] = [
    { apiVersion: API_VERSION, kind: "Organization", metadata: installMeta(ID.org.main, "hanbit-labs", 120 * DAY, 3), spec: {}, status: { phase: "Ready", observedGeneration: 3, conditions: [] } },
    { apiVersion: API_VERSION, kind: "Organization", metadata: installMeta(ID.org.sandbox, "sandbox", 9 * DAY), spec: {}, status: { phase: "Ready", observedGeneration: 1, conditions: [] } },
  ];

  // --- Servers -------------------------------------------------------------
  const server = (
    uid: string,
    name: string,
    phase: Server["status"]["phase"],
    roles: Server["spec"]["roles"],
    extra: Partial<Server["status"]> & { address?: string; createdAgo?: number } = {},
  ): Server => {
    const { address, createdAgo = 60 * DAY, ...status } = extra;
    return {
      apiVersion: API_VERSION,
      kind: "Server",
      metadata: orgMeta(uid, name, ID.org.main, createdAgo, 4, 2 * 3600),
      spec: { roles, network: { provider: "tailscale", ...(address ? { privateAddress: address } : {}) }, openTailnetAccepted: false },
      status: { phase, observedGeneration: 4, conditions: [], ...status },
    };
  };
  const metrics = (cpu: number, memGiB: number, diskGiB: number, seenAgo: number): S["ResourceMetrics"] => ({
    observedAt: at(seenAgo),
    cpuMillicores: cpu,
    memoryBytes: Math.round(memGiB * GiB),
    diskBytes: Math.round(diskGiB * GiB),
    networkRxBytes: Math.round(cpu * 1_048_576),
    networkTxBytes: Math.round(cpu * 524_288),
  });
  const dockerCaps = { "isolation.standard": { supported: true, grade: "ga" } } as const;

  const servers: Server[] = [
    server(ID.server.seoulApp01, "seoul-app-01", "Ready", ["workload", "builder"], {
      address: "100.101.10.11",
      lastSeenAt: at(6),
      architecture: "amd64",
      dataReachable: true,
      metrics: metrics(1850, 6.2, 78, 6),
      capabilities: { ...dockerCaps, "build.dockerfile": { supported: true, grade: "beta" } },
      ports: [
        { port: 3000, protocol: "tcp", occupied: true, serviceRef: ID.app.shopWeb },
        { port: 8080, protocol: "tcp", occupied: true, serviceRef: ID.app.shopApi },
      ],
      conditions: [cond("AgentConnected", "True", "Heartbeat", undefined, 3 * DAY)],
    }),
    server(ID.server.seoulApp02, "seoul-app-02", "Ready", ["workload"], {
      address: "100.101.10.12",
      lastSeenAt: at(11),
      architecture: "arm64",
      dataReachable: true,
      metrics: metrics(920, 3.4, 41, 11),
      capabilities: { ...dockerCaps },
      ports: [{ port: 3000, protocol: "tcp", occupied: true, serviceRef: ID.app.shopWeb }],
      conditions: [cond("AgentConnected", "True", "Heartbeat", undefined, 5 * DAY)],
    }),
    server(ID.server.seoulEdge01, "seoul-edge-01", "Ready", ["edge"], {
      address: "100.101.10.2",
      lastSeenAt: at(4),
      architecture: "amd64",
      dataReachable: true,
      metrics: metrics(310, 0.8, 12, 4),
      capabilities: { "edge.tls": { supported: true, grade: "ga" } },
      ports: [
        { port: 80, protocol: "tcp", occupied: true },
        { port: 443, protocol: "tcp", occupied: true },
      ],
    }),
    server(ID.server.busanApp03, "busan-app-03", "Degraded", ["workload"], {
      address: "100.101.20.13",
      lastSeenAt: at(38),
      architecture: "amd64",
      dataReachable: true,
      metrics: metrics(2400, 7.1, 182, 38),
      capabilities: { ...dockerCaps },
      conditions: [
        cond("DiskPressure", "True", "DiskUsageHigh", "디스크 사용률 91% (임계값 85%)", 25 * 60),
        cond("Schedulable", "False", "DiskPressure", "새 배치에서 제외됨: 디스크 여유 공간 부족", 25 * 60),
      ],
    }),
    server(ID.server.labNode07, "lab-node-07", "Unknown", ["workload"], {
      address: "100.101.30.7",
      lastSeenAt: at(3 * 3600 + 120),
      architecture: "arm64",
      dataReachable: false,
      capabilities: { "isolation.standard": { supported: false, reason: "rootless Docker가 아님" } },
      conditions: [cond("AgentConnected", "Unknown", "HeartbeatTimeout", "3시간 넘게 하트비트가 없습니다", 3 * 3600)],
    }),
    server(ID.server.newNode08, "new-node-08", "Pending", ["workload"], {
      createdAgo: 20 * 60,
      conditions: [cond("Enrolled", "False", "AwaitingApproval", "등록 요청 승인 대기 중", 20 * 60)],
    }),
    server(ID.server.gwangjuApp04, "gwangju-app-04", "Lost", ["workload"], {
      address: "100.101.40.4",
      lastSeenAt: at(2 * DAY + 3600),
      architecture: "amd64",
      dataReachable: false,
      conditions: [cond("AgentConnected", "False", "ConnectionLost", "48시간 넘게 연결이 없습니다. 서버 상태를 확인하세요", 2 * DAY)],
    }),
    server(ID.server.oldBatch01, "old-batch-01", "Decommissioned", ["workload"], { createdAgo: 200 * DAY, lastSeenAt: at(30 * DAY) }),
  ];

  // --- Clusters ------------------------------------------------------------
  const cluster = (uid: string, name: string, phase: Cluster["status"]["phase"], distribution: Cluster["spec"]["distribution"], status: Partial<Cluster["status"]> = {}): Cluster => ({
    apiVersion: API_VERSION,
    kind: "Cluster",
    metadata: orgMeta(uid, name, ID.org.main, 45 * DAY, 2, 3 * 3600),
    spec: { runtime: "kubernetes", distribution },
    status: { phase, observedGeneration: 2, conditions: [], ...status },
  });
  const clusters: Cluster[] = [
    cluster(ID.cluster.prodK3s, "prod-k3s", "Ready", "k3s", {
      nodes: [uid(KINDS.other, 0x10), uid(KINDS.other, 0x11), uid(KINDS.other, 0x12)],
      capabilities: { "policy.vap": { supported: true, grade: "ga" }, "ingress.traefik": { supported: true, grade: "beta" } },
    }),
    cluster(ID.cluster.stagingK3s, "staging-k3s", "Progressing", "k3s", {
      nodes: [uid(KINDS.other, 0x13), uid(KINDS.other, 0x14), uid(KINDS.other, 0x15)],
      conditions: [cond("Reconciled", "False", "Progressing", "노드 2/3 준비", 15 * 60)],
    }),
    cluster(ID.cluster.analyticsK8s, "analytics-k8s", "Degraded", "kubernetes", {
      nodes: [uid(KINDS.other, 0x16)],
      capabilities: { "policy.vap": { supported: false, reason: "ValidatingAdmissionPolicy가 집행되지 않습니다 (E-RUN-002)" } },
      conditions: [cond("PolicyEnforced", "False", "VAPNotEnforced", "ValidatingAdmissionPolicy 미집행: 새 배치에서 제외됨", 2 * DAY)],
    }),
  ];

  // --- Targets and placement groups ----------------------------------------
  const target = (uid: string, name: string, spec: Target["spec"], phase: Target["status"]["phase"]): Target => ({
    apiVersion: API_VERSION,
    kind: "Target",
    metadata: orgMeta(uid, name, ID.org.main, 40 * DAY),
    spec,
    status: { phase, observedGeneration: 1, conditions: [] },
  });
  const targets: Target[] = [
    target(ID.target.seoulApp01, "seoul-app-01", { runtime: "docker", serverRef: ID.server.seoulApp01 }, "Ready"),
    target(ID.target.seoulApp02, "seoul-app-02", { runtime: "docker", serverRef: ID.server.seoulApp02 }, "Ready"),
    target(ID.target.busanApp03, "busan-app-03", { runtime: "docker", serverRef: ID.server.busanApp03 }, "Degraded"),
    target(ID.target.prodK3s, "prod-k3s", { runtime: "kubernetes", clusterRef: ID.cluster.prodK3s }, "Ready"),
    target(ID.target.stagingK3s, "staging-k3s", { runtime: "kubernetes", clusterRef: ID.cluster.stagingK3s }, "Progressing"),
  ];
  const group = (uid: string, name: string, spec: PlacementGroup["spec"], phase: PlacementGroup["status"]["phase"]): PlacementGroup => ({
    apiVersion: API_VERSION,
    kind: "PlacementGroup",
    metadata: orgMeta(uid, name, ID.org.main, 40 * DAY),
    spec,
    status: { phase, observedGeneration: 1, conditions: [] },
  });
  const groups: PlacementGroup[] = [
    group(
      ID.group.seoul,
      "seoul-docker",
      {
        runtime: "docker",
        region: "seoul",
        targetRefs: [
          { kind: "Server", uid: ID.server.seoulApp01 },
          { kind: "Server", uid: ID.server.seoulApp02 },
        ],
        edgeServerRef: ID.server.seoulEdge01,
      },
      "Ready",
    ),
    group(ID.group.busan, "busan-docker", { runtime: "docker", region: "busan", targetRefs: [{ kind: "Server", uid: ID.server.busanApp03 }] }, "Degraded"),
    group(ID.group.k3s, "prod-k3s", { runtime: "kubernetes", targetRefs: [{ kind: "Cluster", uid: ID.cluster.prodK3s }] }, "Ready"),
  ];

  // --- Projects and environments -------------------------------------------
  const project = (uid: string, name: string, createdAgo: number): Project => ({
    apiVersion: API_VERSION,
    kind: "Project",
    metadata: orgMeta(uid, name, ID.org.main, createdAgo),
    spec: {},
    status: { phase: "Ready", observedGeneration: 1, conditions: [] },
  });
  const projects: Project[] = [
    project(ID.project.storefront, "storefront", 90 * DAY),
    project(ID.project.internalTools, "internal-tools", 60 * DAY),
    project(ID.project.batchJobs, "batch-jobs", 5 * DAY),
  ];
  const environment = (uid: string, name: "production" | "staging", projectUid: string, createdAgo: number, phase: Environment["status"]["phase"] = "Ready"): Environment => ({
    apiVersion: API_VERSION,
    kind: "Environment",
    metadata: { ...orgMeta(uid, name, ID.org.main, createdAgo), project: projectUid },
    spec: {
      aiPolicy:
        name === "production"
          ? { protected: true, mutableKeys: [], confirmationTokenRisks: ["sensitive", "destructive"] }
          : { protected: false, mutableKeys: ["LOG_LEVEL", "FEATURE_*"], confirmationTokenRisks: ["destructive"] },
    },
    status: { phase, observedGeneration: 1, conditions: [] },
  });
  const environments: Environment[] = [
    environment(ID.env.storefrontProd, "production", ID.project.storefront, 90 * DAY, "Degraded"),
    environment(ID.env.storefrontStaging, "staging", ID.project.storefront, 90 * DAY),
    environment(ID.env.toolsProd, "production", ID.project.internalTools, 60 * DAY),
    environment(ID.env.toolsStaging, "staging", ID.project.internalTools, 7 * DAY, "Pending"),
    environment(ID.env.batchProd, "production", ID.project.batchJobs, 5 * DAY, "Pending"),
  ];

  // --- Applications --------------------------------------------------------
  const webService = (port: number, extra: Partial<S["ApplicationService"]> = {}): S["ApplicationService"] => ({
    type: "web",
    availability: "replicated",
    ports: [{ name: "http", port, protocol: "http" }],
    probes: { readiness: { httpGet: { path: "/healthz" }, interval: 5, timeout: 2 } },
    resources: { requests: { cpu: "250m", memory: "256Mi" }, limits: { cpu: "1", memory: "512Mi" } },
    ...extra,
  });
  const observed = (name: string, ready: number, ago: number, extra: Partial<S["ServiceObservation"]> = {}): S["ServiceObservation"] => ({
    name,
    readyReplicas: ready,
    observedAt: at(ago),
    restarts: 0,
    ...extra,
  });
  const pod = (n: number, node: string, phase: S["PodObservation"]["phase"], ready: boolean, ago: number, extra: Partial<S["PodObservation"]> = {}): S["PodObservation"] => ({
    id: uid(KINDS.other, 0x80 + n),
    nodeRef: node,
    phase,
    ready,
    observedAt: at(ago),
    ...extra,
  });
  const gitSource = (context: string) => ({ git: { url: "https://github.com/hanbit-labs/storefront", ref: "main", context } });
  const dockerBuild = { strategy: "dockerfile", dockerfile: "Dockerfile" } as const;
  const application = (
    uid: string,
    name: string,
    scope: EnvScope,
    generation: number,
    spec: Application["spec"],
    status: Omit<Application["status"], "observedGeneration">,
    createdAgo: number,
    updatedAgo: number,
  ): Application => ({
    apiVersion: API_VERSION,
    kind: "Application",
    metadata: envMeta(uid, name, scope, createdAgo, generation, updatedAgo),
    spec,
    status: { observedGeneration: generation, ...status },
  });

  const applications: Application[] = [
    application(
      ID.app.shopWeb,
      "web",
      SCOPE.storefrontProd,
      12,
      {
        source: gitSource("web"),
        build: dockerBuild,
        services: { web: webService(3000, { env: { NODE_ENV: "production", API_ORIGIN: "https://api.hanbit.example" } }) },
        placements: [{ name: "web-seoul", service: "web", groupRef: ID.group.seoul, replicas: 2, rollout: { mode: "trafficGated", minReadySeconds: 10, drainTimeout: 30 } }],
      },
      {
        phase: "Ready",
        conditions: [cond("Available", "True", "AllReplicasReady", undefined, 2 * 3600)],
        services: [
          observed("web", 2, 6, {
            pods: [pod(1, ID.server.seoulApp01, "Running", true, 6), pod(2, ID.server.seoulApp02, "Running", true, 11)],
            metrics: metrics(420, 0.6, 0.2, 6),
          }),
        ],
      },
      90 * DAY,
      2 * 3600,
    ),
    application(
      ID.app.shopApi,
      "api",
      SCOPE.storefrontProd,
      15,
      {
        source: gitSource("api"),
        build: dockerBuild,
        services: {
          api: webService(8080, { env: { DATABASE_URL: { secretRef: uid(KINDS.other, 0x40) }, FEATURE_COUPON_V2: "true" } }),
          worker: { type: "worker", availability: "replicated", resources: { requests: { cpu: "100m", memory: "128Mi" } } },
        },
        placements: [
          { name: "api-seoul", service: "api", groupRef: ID.group.seoul, replicas: 2 },
          { name: "worker-seoul", service: "worker", groupRef: ID.group.seoul, replicas: 1 },
        ],
      },
      {
        phase: "Progressing",
        conditions: [cond("Progressing", "True", "RolloutInProgress", "릴리스 api-r15 트래픽 전환 중 (50%)", 3 * 60)],
        services: [
          observed("api", 2, 5, { pods: [pod(3, ID.server.seoulApp01, "Running", true, 5), pod(4, ID.server.seoulApp02, "Running", true, 9), pod(5, ID.server.seoulApp01, "Running", false, 5)] }),
          observed("worker", 1, 5, { pods: [pod(6, ID.server.seoulApp01, "Running", true, 5)] }),
        ],
      },
      90 * DAY,
      4 * 60,
    ),
    application(
      ID.app.shopAdmin,
      "admin",
      SCOPE.storefrontProd,
      7,
      {
        source: gitSource("admin"),
        build: dockerBuild,
        services: { admin: webService(4000) },
        placements: [{ name: "admin-seoul", service: "admin", groupRef: ID.group.seoul, replicas: 2 }],
      },
      {
        phase: "Degraded",
        conditions: [cond("Available", "False", "ReplicaUnhealthy", "복제본 1/2 준비. 최근 OOMKilled로 7회 재시작", 12 * 60)],
        services: [
          observed("admin", 1, 8, {
            restarts: 7,
            lastExitCode: 137,
            oomKilled: true,
            pods: [
              pod(7, ID.server.seoulApp01, "Running", true, 8),
              pod(8, ID.server.seoulApp02, "Running", false, 8, { restarts: 7, diagnostic: untrusted("runtime", "OOMKilled: memory limit 512Mi exceeded") }),
            ],
          }),
        ],
      },
      70 * DAY,
      12 * 60,
    ),
    application(
      ID.app.stagingWeb,
      "web",
      SCOPE.storefrontStaging,
      20,
      { source: gitSource("web"), build: dockerBuild, services: { web: webService(3000) }, placements: [{ name: "web-busan", service: "web", groupRef: ID.group.busan, replicas: 1 }] },
      { phase: "Ready", conditions: [], services: [observed("web", 1, 38)] },
      80 * DAY,
      DAY,
    ),
    application(
      ID.app.stagingApi,
      "api",
      SCOPE.storefrontStaging,
      22,
      {
        source: gitSource("api"),
        build: dockerBuild,
        services: { api: webService(8080), worker: { type: "worker", availability: "replicated" } },
        placements: [
          { name: "api-busan", service: "api", groupRef: ID.group.busan, replicas: 1 },
          { name: "worker-busan", service: "worker", groupRef: ID.group.busan, replicas: 1 },
        ],
      },
      {
        phase: "Ready",
        conditions: [cond("LastOperationFailed", "True", "BuildFailed", "마지막 배포가 빌드에서 실패했습니다 (E-BUILD-001). 이전 릴리스가 계속 서비스 중", DAY)],
        services: [observed("api", 1, 38), observed("worker", 1, 38)],
      },
      80 * DAY,
      DAY,
    ),
    application(
      ID.app.wiki,
      "wiki",
      SCOPE.toolsProd,
      4,
      {
        source: { image: `ghcr.io/hanbit-labs/wiki@${digest("wiki-image")}` },
        services: {
          wiki: {
            ...webService(3000),
            availability: "stateful",
            volumes: [{ claimRef: uid(KINDS.other, 0x50), mountPath: "/var/lib/wiki" }],
          },
        },
        placements: [{ name: "wiki-k3s", service: "wiki", groupRef: ID.group.k3s, replicas: 1 }],
      },
      { phase: "Ready", conditions: [], services: [observed("wiki", 1, 20, { pods: [pod(9, uid(KINDS.other, 0x10), "Running", true, 20)] })] },
      50 * DAY,
      3 * DAY,
    ),
    application(
      ID.app.statusPage,
      "status-page",
      SCOPE.toolsProd,
      9,
      {
        source: { image: `ghcr.io/hanbit-labs/status-page@${digest("status-image")}` },
        services: { status: webService(8080) },
        placements: [
          { name: "status-seoul", service: "status", groupRef: ID.group.seoul, replicas: 1 },
          { name: "status-k3s", service: "status", groupRef: ID.group.k3s, replicas: 2 },
        ],
      },
      {
        phase: "Mixed",
        conditions: [cond("RevisionsMixed", "True", "PartiallyApplied", "배치 2개 중 1개만 새 리비전입니다", 5 * 3600)],
        services: [observed("status", 3, 15)],
      },
      30 * DAY,
      5 * 3600,
    ),
    application(
      ID.app.stagingWiki,
      "wiki",
      SCOPE.toolsStaging,
      1,
      {
        source: { image: `ghcr.io/hanbit-labs/wiki@${digest("wiki-image")}` },
        services: { wiki: { ...webService(3000), availability: "singleton" } },
        placements: [{ name: "wiki-busan", service: "wiki", groupRef: ID.group.busan, replicas: 1 }],
      },
      { phase: "Pending", conditions: [cond("Deployed", "False", "AwaitingFirstDeploy", "첫 배포 계획이 승인을 기다립니다", 40 * 60)] },
      7 * DAY,
      40 * 60,
    ),
  ];

  // --- Revisions and releases ----------------------------------------------
  const appScope = new Map(applications.map((a) => [a.metadata.uid, a.metadata]));
  const scopeOf = (appUid: string): EnvScope => {
    const m = appScope.get(appUid);
    if (!m) throw new Error(`fixture: unknown application ${appUid}`);
    return { org: m.org, project: m.project, environment: m.environment };
  };
  const revisions: Revision[] = [];
  const revision = (n: number, appUid: string, name: string, ago: number, phase: Revision["status"]["phase"] = "Ready"): string => {
    const id = uid(KINDS.revision, n);
    revisions.push({
      apiVersion: API_VERSION,
      kind: "Revision",
      metadata: envMeta(id, name, scopeOf(appUid), ago),
      spec: { applicationRef: appUid, sourceSha: gitSha(name), artifactRefs: [uid(KINDS.artifact, n)], specDigest: digest(`spec:${name}`) },
      status: { phase, observedGeneration: 1, conditions: [] },
    });
    return id;
  };
  const rev = {
    web11: revision(1, ID.app.shopWeb, "web-v11", 6 * DAY),
    web12: revision(2, ID.app.shopWeb, "web-v12", 2 * 3600),
    api14: revision(3, ID.app.shopApi, "api-v14", 3 * DAY),
    api15: revision(4, ID.app.shopApi, "api-v15", 4 * 60, "Progressing"),
    admin7: revision(5, ID.app.shopAdmin, "admin-v7", 2 * DAY, "Degraded"),
    stagingWeb20: revision(6, ID.app.stagingWeb, "web-v20", DAY),
    stagingApi21: revision(7, ID.app.stagingApi, "api-v21", 2 * DAY),
    wiki4: revision(8, ID.app.wiki, "wiki-v4", 3 * DAY),
    status8: revision(9, ID.app.statusPage, "status-v8", 3 * DAY),
    status9: revision(10, ID.app.statusPage, "status-v9", 5 * 3600),
  };

  // Placement UIDs, one per (application, placement name).
  const placementIds: Record<string, string> = {};
  const placements: World["placements"] = [];
  for (const app of applications) {
    for (const p of app.spec.placements) {
      const id = uid(KINDS.placement, placements.length + 1);
      placementIds[`${app.metadata.uid}/${p.name}`] = id;
      placements.push({ uid: id, applicationRef: app.metadata.uid, name: p.name, groupRef: p.groupRef });
    }
  }
  const placementRef = (appUid: string, name: string): string => {
    const id = placementIds[`${appUid}/${name}`];
    if (!id) throw new Error(`fixture: unknown placement ${name}`);
    return id;
  };
  // ApplicationStatus.placements: the declared placements' UIDs, in spec order.
  for (const app of applications) {
    app.status.placements = app.spec.placements.map((p) => ({ name: p.name, placementRef: placementRef(app.metadata.uid, p.name) }));
  }

  const endpoint = (targetRef: string, revisionRef: string, phase: S["ReleaseEndpoint"]["phase"], serving: boolean, ago: number): S["ReleaseEndpoint"] => ({
    targetRef,
    ready: phase === "Ready" || phase === "Shift" || phase === "Drain",
    observedAt: at(ago),
    revisionRef,
    phase,
    serving,
  });
  const releases: Release[] = [];
  const release = (
    n: number,
    appUid: string,
    name: string,
    revisionRef: string,
    placements: string[],
    phase: Release["status"]["phase"],
    ago: number,
    extra: Partial<Release["status"]> = {},
  ) => {
    const refs = placements.map((p) => placementRef(appUid, p));
    releases.push({
      apiVersion: API_VERSION,
      kind: "Release",
      metadata: envMeta(uid(KINDS.release, n), name, scopeOf(appUid), ago, 1, Math.min(ago, 60)),
      spec: { revisionRef, placementRefs: refs },
      status: {
        phase,
        observedGeneration: 1,
        conditions: [],
        placements: refs.map((placementRef) => ({ placementRef, activeRevision: revisionRef, lastHealthyRevision: revisionRef })),
        ...extra,
      },
    });
  };
  release(1, ID.app.shopWeb, "web-r11", rev.web11, ["web-seoul"], "Reconciled", 6 * DAY, { targets: [] });
  release(2, ID.app.shopWeb, "web-r12", rev.web12, ["web-seoul"], "Ready", 2 * 3600, {
    targets: [endpoint(ID.target.seoulApp01, rev.web12, "Ready", true, 6), endpoint(ID.target.seoulApp02, rev.web12, "Ready", true, 11)],
  });
  release(3, ID.app.shopApi, "api-r14", rev.api14, ["api-seoul", "worker-seoul"], "Ready", 3 * DAY, {
    targets: [endpoint(ID.target.seoulApp02, rev.api14, "Drain", true, 9)],
  });
  release(4, ID.app.shopApi, "api-r15", rev.api15, ["api-seoul", "worker-seoul"], "Progressing", 4 * 60, {
    conditions: [cond("Progressing", "True", "TrafficShift", "트래픽 50% 전환", 60)],
    placements: [
      { placementRef: placementRef(ID.app.shopApi, "api-seoul"), activeRevision: rev.api15, lastHealthyRevision: rev.api14 },
      { placementRef: placementRef(ID.app.shopApi, "worker-seoul"), activeRevision: rev.api15, lastHealthyRevision: rev.api15 },
    ],
    targets: [endpoint(ID.target.seoulApp01, rev.api15, "Shift", true, 5), endpoint(ID.target.seoulApp02, rev.api15, "Verify", false, 9)],
  });
  release(5, ID.app.shopAdmin, "admin-r7", rev.admin7, ["admin-seoul"], "Degraded", 2 * DAY, {
    conditions: [cond("Available", "False", "ReplicaUnhealthy", "seoul-app-02의 복제본이 준비되지 않았습니다", 12 * 60)],
    targets: [endpoint(ID.target.seoulApp01, rev.admin7, "Ready", true, 8), endpoint(ID.target.seoulApp02, rev.admin7, "Failed", false, 8)],
  });
  release(6, ID.app.stagingWeb, "web-r20", rev.stagingWeb20, ["web-busan"], "Ready", DAY, { targets: [endpoint(ID.target.busanApp03, rev.stagingWeb20, "Ready", true, 38)] });
  release(7, ID.app.stagingApi, "api-r21", rev.stagingApi21, ["api-busan", "worker-busan"], "Ready", 2 * DAY, {
    targets: [endpoint(ID.target.busanApp03, rev.stagingApi21, "Ready", true, 38)],
  });
  release(8, ID.app.wiki, "wiki-r4", rev.wiki4, ["wiki-k3s"], "Ready", 3 * DAY, { targets: [endpoint(ID.target.prodK3s, rev.wiki4, "Ready", true, 20)] });
  release(9, ID.app.statusPage, "status-r8", rev.status8, ["status-seoul", "status-k3s"], "Reconciled", 3 * DAY, { targets: [] });
  release(10, ID.app.statusPage, "status-r9", rev.status9, ["status-seoul", "status-k3s"], "Mixed", 5 * 3600, {
    conditions: [cond("PartiallyApplied", "True", "PlacementFailed", "status-k3s 배치가 이전 리비전에 머물러 있습니다", 5 * 3600)],
    placements: [
      { placementRef: placementRef(ID.app.statusPage, "status-seoul"), activeRevision: rev.status9, lastHealthyRevision: rev.status9 },
      { placementRef: placementRef(ID.app.statusPage, "status-k3s"), activeRevision: rev.status8, lastHealthyRevision: rev.status8 },
    ],
    targets: [endpoint(ID.target.seoulApp01, rev.status9, "Ready", true, 15), endpoint(ID.target.prodK3s, rev.status8, "Ready", true, 20)],
  });

  // --- Assignments ---------------------------------------------------------
  const assignments: Assignment[] = [];
  let assignmentN = 1;
  for (const app of applications) {
    if (app.status.phase === "Pending") continue;
    for (const p of app.spec.placements) {
      const group = groups.find((g) => g.metadata.uid === p.groupRef);
      const serverRefs = (group?.spec.targetRefs ?? []).filter((t) => t.kind === "Server").map((t) => t.uid);
      for (let slot = 0; slot < Math.min(p.replicas, serverRefs.length); slot++) {
        const assignmentUid = uid(KINDS.assignment, assignmentN++);
        assignments.push({
          apiVersion: API_VERSION,
          kind: "Assignment",
          // The real API names an assignment by its own UID and numbers slots from 1.
          metadata: envMeta(assignmentUid, assignmentUid, scopeOf(app.metadata.uid), 10 * DAY),
          spec: { placementRef: placementRef(app.metadata.uid, p.name), serverRef: serverRefs[slot] as string, slot: slot + 1, reservation: { cpu: "250m", memory: "256Mi" } },
          status: { phase: serverRefs[slot] === ID.server.busanApp03 ? "Degraded" : "Ready", observedGeneration: 1, conditions: [] },
        });
      }
    }
  }

  // --- Routes --------------------------------------------------------------
  const route = (n: number, appUid: string, host: string, service: string, spec: Partial<Route["spec"]>, status: Omit<Route["status"], "observedGeneration">): Route => ({
    apiVersion: API_VERSION,
    kind: "Route",
    metadata: envMeta(uid(KINDS.other, 0x20 + n), host.split(".")[0] ?? host, scopeOf(appUid), 30 * DAY),
    spec: {
      host,
      applicationRef: appUid,
      service,
      port: "http",
      exposure: { mode: "edge" },
      dns: { mode: "manual" },
      routing: { mode: "single", groupRefs: [ID.group.seoul] },
      ...spec,
    },
    status: { observedGeneration: 1, ...status },
  });
  const routes: Route[] = [
    route(1, ID.app.shopWeb, "shop.hanbit.example", "web", {}, {
      phase: "Ready",
      conditions: [],
      tlsTermination: "edge",
      certificateExpiresAt: at(-62 * DAY),
      lastProbeAt: at(40),
      dnsRecords: [{ phase: "Verified", observedValue: "203.0.113.10" }],
    }),
    route(2, ID.app.shopApi, "api.hanbit.example", "api", {}, {
      phase: "Ready",
      conditions: [],
      tlsTermination: "edge",
      certificateExpiresAt: at(-62 * DAY),
      lastProbeAt: at(35),
      dnsRecords: [{ phase: "Verified", observedValue: "203.0.113.10" }],
    }),
    route(3, ID.app.wiki, "wiki.hanbit.example", "wiki", { exposure: { mode: "tunnel", tunnelRef: uid(KINDS.other, 0x30) }, routing: { mode: "single", groupRefs: [ID.group.k3s] } }, {
      phase: "Ready",
      conditions: [],
      tlsTermination: "cloudflare",
      lastProbeAt: at(120),
    }),
    // SC-12 states: ownership waiting for its TXT record, ownership refused,
    // a failed certificate, and an expiring certificate with DNS drift.
    route(4, ID.app.shopWeb, "beta.hanbit.example", "web", {}, {
      phase: "Pending",
      conditions: [cond("DNSVerified", "Unknown", "OwnershipUnverified", "TXT record not observed yet", 20 * 60)],
      dnsRecords: [{ phase: "Pending" }],
      ownershipChallenge: { txtName: "_codename-challenge.beta.hanbit.example", txtValue: hex("txt-beta", 32), expiresAt: at(-6 * DAY) },
    }),
    route(5, ID.app.shopAdmin, "admin.hanbit.example", "admin", {}, {
      phase: "Degraded",
      conditions: [cond("DNSVerified", "False", "OwnershipUnverified", "the TXT record expired before it was observed", 2 * 3600)],
      tlsTermination: "edge",
      lastProbeAt: at(90),
      dnsRecords: [{ phase: "Failed", observedValue: "198.51.100.7" }],
    }),
    route(6, ID.app.shopApi, "partners.hanbit.example", "api", { dns: { mode: "managed", providerAccountRef: uid(KINDS.other, 0x40) } }, {
      phase: "Degraded",
      conditions: [
        cond("DNSVerified", "True", "ZoneVerified", undefined, 9 * DAY),
        cond("CertificateReady", "False", "ACMEChallengeFailed", "<b>urn:ietf:params:acme:error:dns</b> no valid A record", 40 * 60),
      ],
      tlsTermination: "edge",
      lastProbeAt: at(60),
      dnsRecords: [{ phase: "Verified", managedValue: "203.0.113.10", observedValue: "203.0.113.10" }],
    }),
    route(7, ID.app.shopWeb, "static.hanbit.example", "web", { dns: { mode: "managed", providerAccountRef: uid(KINDS.other, 0x40) } }, {
      phase: "Degraded",
      conditions: [cond("DNSVerified", "True", "ZoneVerified", undefined, 20 * DAY), cond("CertificateReady", "True", "Issued", undefined, 80 * DAY)],
      tlsTermination: "edge",
      certificateExpiresAt: at(-5 * DAY),
      lastProbeAt: at(45),
      dnsRecords: [{ phase: "Propagating", managedValue: "203.0.113.10", observedValue: "192.0.2.44" }],
    }),
  ];

  // --- Operations ----------------------------------------------------------
  const operation = (
    uidValue: string,
    name: string,
    type: string,
    subjectRef: S["SubjectRef"],
    scope: Partial<EnvScope>,
    createdAgo: number,
    updatedAgo: number,
    status: Omit<Operation["status"], "observedGeneration" | "conditions"> & { conditions?: S["Condition"][] },
    planRef?: string,
  ): Operation => ({
    apiVersion: API_VERSION,
    kind: "Operation",
    metadata: {
      uid: uidValue,
      name,
      generation: 1,
      resourceVersion: String(100 + createdAgo % 97),
      createdAt: at(createdAgo),
      updatedAt: at(updatedAgo),
      ...scope,
    },
    spec: { type, subjectRef, ...(planRef ? { planRef } : {}) },
    status: { observedGeneration: 1, conditions: [], ...status },
  });
  const appSubject = (uidValue: string): S["SubjectRef"] => ({ kind: "Application", uid: uidValue });
  const problemOf = (code: string, title: string, detail: string, status = 422): S["Problem"] => ({
    type: `https://docs.codename.example/problems/${code}`,
    title,
    status,
    retryable: false,
    detail,
    instance: `urn:uuid:${uid(KINDS.other, 0xf0)}`,
    code,
    requestId: uid(KINDS.other, 0xf0),
  });
  const operations: Operation[] = [
    operation(ID.operation.apiDeploy, "deploy-api-r15", "deploy", appSubject(ID.app.shopApi), SCOPE.storefrontProd, 4 * 60, 5, {
      phase: "Shift",
      step: 6,
      attempt: 1,
      releaseRef: uid(KINDS.release, 4),
    }, ID.plan.apiDeploy),
    operation(ID.operation.webDeploy, "deploy-web-r12", "deploy", appSubject(ID.app.shopWeb), SCOPE.storefrontProd, 2 * 3600 + 300, 2 * 3600, {
      phase: "Succeeded",
      step: 8,
      attempt: 1,
      releaseRef: uid(KINDS.release, 2),
    }),
    operation(ID.operation.stagingApiBuildFailed, "deploy-api-v22", "deploy", appSubject(ID.app.stagingApi), SCOPE.storefrontStaging, DAY + 400, DAY, {
      phase: "Failed",
      step: 2,
      attempt: 1,
      failureClass: "user_build",
      problem: problemOf("E-BUILD-001", "빌드 실패. 빌드 단계 실패·결과 검증 실패", "npm run build가 종료 코드 2로 끝났습니다."),
    }),
    operation(ID.operation.adminRestart, "restart-admin", "restart", appSubject(ID.app.shopAdmin), SCOPE.storefrontProd, 10 * 60, 50, {
      phase: "RetryWait",
      step: 5,
      attempt: 2,
      conditions: [cond("Retrying", "True", "ReadinessFailed", "seoul-app-02 복제본 준비 실패, 30초 뒤 재시도", 50)],
    }),
    operation(ID.operation.wikiDeploy, "deploy-wiki-r4", "deploy", appSubject(ID.app.wiki), SCOPE.toolsProd, 3 * DAY + 200, 3 * DAY, {
      phase: "Succeeded",
      step: 8,
      attempt: 1,
      releaseRef: uid(KINDS.release, 8),
    }),
    operation(ID.operation.serverAdd, "add-new-node-08", "serverAdd", { kind: "Server", uid: ID.server.newNode08 }, { org: ID.org.main }, 20 * 60, 20 * 60, {
      phase: "Queued",
      step: 0,
      attempt: 1,
    }),
    operation(ID.operation.statusPageDeploy, "deploy-status-r9", "deploy", appSubject(ID.app.statusPage), SCOPE.toolsProd, 5 * 3600 + 500, 5 * 3600, {
      phase: "PartiallyApplied",
      step: 6,
      attempt: 1,
      failureClass: "placement",
      releaseRef: uid(KINDS.release, 10),
      problem: problemOf("E-RUN-002", "실행 상태의 준비·격리·정책 검증 실패", "status-k3s: readiness가 제한 시간 안에 통과하지 않았습니다."),
    }),
    operation(ID.operation.statusPageRollback, "rollback-status-r8", "rollback", appSubject(ID.app.statusPage), SCOPE.toolsProd, 4 * 3600 + 900, 4 * 3600 + 600, {
      phase: "Cancelled",
      step: 4,
      attempt: 1,
    }),
    operation(ID.operation.stagingWebDeploy, "deploy-web-r20", "deploy", appSubject(ID.app.stagingWeb), SCOPE.storefrontStaging, DAY + 200, DAY, {
      phase: "Succeeded",
      step: 8,
      attempt: 1,
      releaseRef: uid(KINDS.release, 6),
    }),
    operation(ID.operation.stagingApiDeploy, "deploy-api-r21", "deploy", appSubject(ID.app.stagingApi), SCOPE.storefrontStaging, 2 * DAY + 300, 2 * DAY, {
      phase: "Succeeded",
      step: 8,
      attempt: 1,
      releaseRef: uid(KINDS.release, 7),
    }),
  ];

  const scripts: Record<string, OperationScript> = {
    [ID.operation.apiDeploy]: { ...deployScript("api", "Shift"), live: ["트래픽 전환: 새 릴리스 50% 유지, 오류율 0.1%", "readiness GET /healthz 200 (seoul-app-02)", "seoul-app-02: 새 복제본 준비 확인 중"] },
    [ID.operation.webDeploy]: deployScript("web", "Succeeded"),
    [ID.operation.stagingApiBuildFailed]: deployScript("api", "Failed", { failAtBuild: true }),
    [ID.operation.adminRestart]: {
      steps: [
        { phase: "Queued", logs: [{ text: "작업 접수: restart admin" }] },
        { phase: "Prepare", logs: [{ text: "seoul-app-01: 복제본 재시작" }] },
        { phase: "Verify", logs: [{ text: "seoul-app-02: readiness 실패 (OOMKilled)", stream: "runtime", service: "admin" }] },
        { phase: "RetryWait", logs: [{ text: "30초 뒤 재시도 (2/5)" }] },
      ],
      live: ["재시도 대기 중", "seoul-app-02: 메모리 사용량 498Mi / 512Mi"],
    },
    [ID.operation.wikiDeploy]: deployScript("wiki", "Succeeded", { build: false }),
    [ID.operation.serverAdd]: { steps: [{ phase: "Queued", logs: [{ text: "등록 승인 대기: new-node-08" }] }], live: ["등록 승인 대기 중"] },
    [ID.operation.statusPageDeploy]: {
      steps: [
        ...deployScript("status", "Verify", { build: false }).steps,
        { phase: "PartiallyApplied", logs: [{ text: "status-seoul 적용, status-k3s readiness 시간 초과 (E-RUN-002)" }] },
      ],
    },
    [ID.operation.statusPageRollback]: {
      steps: [
        { phase: "Queued", logs: [{ text: "작업 접수: rollback status-r8" }] },
        { phase: "Prepare" },
        { phase: "Cancelling", logs: [{ text: "운영자가 취소를 요청했습니다" }] },
        { phase: "Cancelled" },
      ],
    },
    [ID.operation.stagingWebDeploy]: deployScript("web", "Succeeded"),
    [ID.operation.stagingApiDeploy]: deployScript("api", "Succeeded"),
  };

  // --- Change plans ----------------------------------------------------------
  const plan = (
    uidValue: string,
    name: string,
    subjectRef: S["SubjectRef"],
    scope: Partial<EnvScope>,
    createdAgo: number,
    status: Omit<ChangePlan["status"], "observedGeneration" | "conditions" | "digest"> & { conditions?: S["Condition"][] },
  ): ChangePlan => ({
    apiVersion: API_VERSION,
    kind: "ChangePlan",
    metadata: { uid: uidValue, name, generation: 1, resourceVersion: "1", createdAt: at(createdAgo), updatedAt: at(Math.min(createdAgo, 300)), ...scope },
    spec: { subjectRef },
    status: { observedGeneration: 1, conditions: [], digest: digest(`plan:${name}`), ...status },
  });
  const changePlans: ChangePlan[] = [
    plan(ID.plan.apiDeploy, "deploy-api-v15", appSubject(ID.app.shopApi), SCOPE.storefrontProd, 6 * 60, {
      phase: "Applied",
      diff: [
        {
          path: "/spec/services/api/image",
          change: "replace",
          before: untrusted("plan", `registry.hanbit.example/storefront/api@${digest("api-v14")}`),
          after: untrusted("plan", `registry.hanbit.example/storefront/api@${digest("api-v15")}`),
        },
        { path: "/spec/services/api/env/FEATURE_COUPON_V2", change: "add", after: untrusted("plan", "true") },
      ],
      impact: "rolling",
      risk: "change",
      irreversible: false,
      expiresAt: at(-54 * 60),
      baseGeneration: 14,
      requiredApprovals: [],
      operationRef: ID.operation.apiDeploy,
    }),
    plan(ID.plan.wikiFirstDeploy, "first-deploy-wiki", appSubject(ID.app.stagingWiki), SCOPE.toolsStaging, 40 * 60, {
      phase: "AwaitingApproval",
      diff: [
        {
          path: "/spec/services/wiki",
          change: "add",
          after: untrusted("plan", `type: web\navailability: singleton\nimage: ghcr.io/hanbit-labs/wiki@${digest("wiki-image")}\nports:\n  - name: http\n    port: 3000`),
        },
        { path: "/spec/placements/0", change: "add", after: untrusted("plan", "name: wiki-busan\ngroup: busan-docker\nreplicas: 1") },
        { path: "/routes/wiki-staging.hanbit.example", change: "add", after: untrusted("plan", "exposure: edge\ndns: manual") },
      ],
      impact: "rolling",
      risk: "change",
      irreversible: false,
      expiresAt: at(-20 * 60),
      baseGeneration: 1,
      requiredApprovals: [
        { kind: "person", count: 1 },
        { kind: "fresh-mfa", count: 1 },
      ],
    }),
    plan(ID.plan.serverRemove, "remove-busan-app-03", { kind: "Server", uid: ID.server.busanApp03 }, { org: ID.org.main }, 5 * 3600, {
      phase: "Expired",
      diff: [
        { path: "/servers/busan-app-03", change: "remove", before: untrusted("plan", "roles: [workload]\nassignments: 3 (web-busan, api-busan, worker-busan)") },
      ],
      impact: "disruptive",
      risk: "destructive",
      irreversible: true,
      expiresAt: at(4 * 3600),
      baseGeneration: 4,
      requiredApprovals: [
        { kind: "person", count: 1 },
        { kind: "fresh-mfa", count: 1 },
      ],
      subjectName: "busan-app-03",
    }),
    plan(ID.plan.routeSet, "route-shop-www", { kind: "Route", uid: uid(KINDS.other, 0x21) }, SCOPE.storefrontProd, 15 * 60, {
      phase: "Planned",
      diff: [{ path: "/spec/host", change: "replace", before: untrusted("plan", "shop.hanbit.example"), after: untrusted("plan", "www.hanbit.example") }],
      impact: "instant",
      risk: "sensitive",
      irreversible: false,
      expiresAt: at(-45 * 60),
      baseGeneration: 1,
      requiredApprovals: [{ kind: "mfa", count: 1 }],
      ownershipChallenge: { txtName: "_codename-challenge.www.hanbit.example", txtValue: hex("txt", 32), expiresAt: at(-7 * DAY) },
    }),
    // SC-14: the plans its demo approvals are bound to (superseded, denied, approved).
    plan(ID.plan.webSuperseded, "deploy-web-r13", appSubject(ID.app.shopWeb), SCOPE.storefrontProd, 50 * 60, {
      phase: "Superseded",
      diff: [
        {
          path: "/spec/services/web/image",
          change: "replace",
          before: untrusted("plan", `registry.hanbit.example/storefront/web@sha256:${hex("web-r12", 64)}`),
          after: untrusted("plan", `registry.hanbit.example/storefront/web@sha256:${hex("web-r13", 64)}`),
        },
      ],
      impact: "rolling",
      risk: "change",
      irreversible: false,
      expiresAt: at(-30 * 60),
      baseGeneration: 12,
      requiredApprovals: [
        { kind: "person", count: 1 },
        { kind: "fresh-mfa", count: 1 },
      ],
    }),
    plan(ID.plan.edgeDenied, "rotate-edge-certificate", { kind: "Server", uid: ID.server.seoulEdge01 }, { org: ID.org.main }, 3 * 3600, {
      phase: "Denied",
      diff: [
        { path: "/spec/tls/certificate", change: "replace", before: untrusted("plan", "serial 0A:4F"), after: untrusted("plan", "serial 0B:12") },
        { path: "/spec/tls/chain", change: "replace", before: untrusted("plan", "2 certificates"), after: untrusted("plan", "3 certificates") },
      ],
      impact: "instant",
      risk: "sensitive",
      irreversible: false,
      expiresAt: at(-1 * 3600),
      baseGeneration: 3,
      requiredApprovals: [{ kind: "fresh-mfa", count: 1 }],
    }),
    plan(ID.plan.adminReady, "restart-admin-r7", appSubject(ID.app.shopAdmin), SCOPE.storefrontProd, 25 * 60, {
      phase: "Ready",
      diff: [{ path: "/spec/services/admin/replicas", change: "replace", before: untrusted("plan", "1"), after: untrusted("plan", "2") }],
      impact: "rolling",
      risk: "change",
      irreversible: false,
      expiresAt: at(-50 * 60),
      baseGeneration: 7,
      requiredApprovals: [{ kind: "person", count: 1 }],
    }),
  ];

  return {
    now,
    orgs,
    servers,
    clusters,
    targets,
    groups,
    projects,
    environments,
    applications,
    revisions,
    releases,
    assignments,
    placements,
    routes,
    operations,
    changePlans,
    logs: LOGS,
    scripts,
  };
}

/** A session subject; any account name signs in as this one. */
export const SUBJECT = ID.subject;
