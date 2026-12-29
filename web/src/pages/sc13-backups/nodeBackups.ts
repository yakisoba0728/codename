import { validId } from "@/api/changes";
import type { Application } from "@/api/types";
import { catalogImage, databaseProfile, inEnvironment, validClaim, type Claim } from "../sc02-projects/dataService";

export type NodeKind = "postgresql" | "volume";
export type NodeSource = { environment: string; application: string; claim: string };
export interface JobSettings {
  kind: NodeKind;
  name: string;
  at: string;
  remote: boolean;
}

export function validJobName(name: string) {
  return /^[a-z][a-z0-9-]{0,31}$/.test(name);
}
export function validUTC(at: string) {
  return /^([01]\d|2[0-3]):[0-5]\d$/.test(at);
}

// These declarations help fill in IDs. Only the node can establish that
// this exact writer is live and matches its applied journal and Docker fence.
export function writerClaims(app: Application, kind: NodeKind) {
  const { org: orgId, project: projectId, environment: environmentId } = app.metadata;
  if (app.kind !== "Application" || !validId(orgId) || !validId(projectId) || !validId(environmentId) ||
      !app.spec.services || !Array.isArray(app.spec.placements)) return [];
  const scope = { orgId, projectId, environmentId };
  if (!inEnvironment(app, scope)) return [];
  const db = databaseProfile(app, scope);
  if (kind === "postgresql") return db ? [{ id: db.claim, server: db.server }] : [];
  if (db) return [];
  const claims: { id: string; server: string }[] = [];
  for (const [name, service] of Object.entries(app.spec.services)) {
    // Match the file backup exclusions enforced by the Docker adapter. Never
    // use the stopped-volume path as a fallback for a rejected database.
    if (service.availability !== "stateful" || (service.image && catalogImage(service.image)) ||
        service.ports?.some(({ port }) => [5432, 3306, 27017].includes(port)) ||
        Object.values(service.env ?? {}).some((value) => typeof value !== "string")) continue;
    const placements = app.spec.placements.filter((p) => p.service === name);
    const server = placements[0]?.scheduling?.serverRef;
    if (placements.length !== 1 || placements[0]?.replicas !== 1 || !validId(server)) continue;
    for (const mount of service.volumes ?? []) {
      if (!mount.readOnly && validId(mount.claimRef) && mount.mountPath?.startsWith("/") && !mount.mountPath.startsWith("/var/lib/postgresql")) {
        claims.push({ id: mount.claimRef, server });
      }
    }
  }
  return claims.filter((claim) => claims.filter(({ id }) => id === claim.id).length === 1);
}

export function sourceForClaim(app: Application, claim: Claim, kind: NodeKind): NodeSource | undefined {
  const { org: orgId, project: projectId, environment: environmentId } = app.metadata;
  if (!validId(orgId) || !validId(projectId) || !validId(environmentId) || !validClaim(claim, { orgId, projectId, environmentId })) return;
  const writer = writerClaims(app, kind).find(({ id }) => id === claim.metadata.uid);
  if (writer && claim.spec.serverRef === writer.server) {
    return { environment: environmentId, application: app.metadata.uid, claim: writer.id };
  }
  return undefined;
}

// Commands accept only validated identifiers, fixed enum values, canonical
// HH:MM and an instance name. Paths and credentials are never copied from API
// descriptions, environment values or user-supplied free text.
export function nodeCommands(settings: JobSettings, source?: NodeSource) {
  const { kind, name, at, remote } = settings;
  if (!validJobName(name) || !validUTC(at) || (kind !== "postgresql" && kind !== "volume")) return;
  if (source && (!validId(source.environment) || !validId(source.application) || !validId(source.claim))) return;
  const root = `/var/lib/codename-workload-backups/job-${name}`;
  const node = "--state-dir /var/lib/codename-node";
  const job = `--job-dir ${root}/schedule`;
  const keys = `--key-dir ${root}/keys`;
  const store = `--directory ${root}/store`;
  const destination = `--credential-file ${root}/s3/credentials.json`;
  const trust = `${destination} --verification-key-file ${root}/keys/signing.pub`;
  const select = `--kind ${kind} --environment-id ${source?.environment ?? '"$ENV_ID"'} --application-id ${source?.application ?? '"$APP_ID"'} --claim-id ${source?.claim ?? '"$CLAIM_ID"'}`;
  const schedule = `codename-agent backup schedule ${job} --at ${at} ${node} ${store} ${keys} ${select}${kind === "postgresql" ? " --database postgres" : ""} ${remote ? destination : "--local-only"}`;
  const archive = '--id "$ARCHIVE_ID"';
  const pin = '--destination-digest "$DESTINATION_DIGEST"';
  const restored = remote ? '--directory "$FRESH_STORE"' : store;
  const open = `${node} ${restored} ${keys} --recovery-file "$RECOVERY_FILE" ${archive}`;
  const target = kind === "postgresql" ? '--new-database "$NEW_DATABASE"' : '--new-claim-id "$NEW_CLAIM_ID"';
  const restore = `codename-agent backup restore ${open} ${select} ${target}`;
  const timer = `codename-workload-backup@${name}.timer`;
  return {
    init: `codename-agent backup init ${keys} --recovery-file "$RECOVERY_FILE"`,
    inspect: `codename-server workload-archive inspect ${store} ${trust}`,
    review: schedule + " --dry-run",
    approve: schedule + ' --confirm-plan "$SCHEDULE_PLAN"',
    run: `codename-agent backup run ${job}`,
    status: `codename-agent backup status ${job}`,
    pending: `codename-agent backup status ${job} --pending`,
    enable: `sudo systemctl enable --now ${timer}`,
    timer: `systemctl status ${timer}`,
    verifyRemote: `codename-server workload-archive verify ${store} ${trust} ${archive} ${pin}`,
    download: `codename-server workload-archive download ${restored} ${trust} ${archive} ${pin}`,
    verify: `codename-agent backup verify ${open}`,
    restoreReview: restore + " --dry-run",
    restore: restore + ' --confirm-plan "$RESTORE_PLAN"',
  };
}
