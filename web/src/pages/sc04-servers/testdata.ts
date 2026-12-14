// Test-only builders on top of test/fixtures.ts for the SC-04 pages: the shared
// builders cover phase and roles; these add the detail fields.
import type { Cluster, Condition, Server } from "../../api/types";
import { cluster, ORG_ID, server } from "../../../test/fixtures";

export { ORG_ID };

export function condition(type: string, status: Condition["status"], reason: string, message?: string): Condition {
  return {
    type,
    status,
    reason,
    ...(message === undefined ? {} : { message }),
    lastTransitionTime: "2026-12-14T02:00:00Z",
  };
}

export function serverWith(
  uid: string,
  name: string,
  phase: Server["status"]["phase"],
  status: Partial<Server["status"]> = {},
  roles: Server["spec"]["roles"] = ["workload"],
): Server {
  const base = server(uid, name, phase, { roles });
  return { ...base, spec: { ...base.spec, network: { provider: "tailscale", privateAddress: "100.64.0.9" } }, status: { ...base.status, ...status } };
}

export function clusterWith(
  uid: string,
  name: string,
  phase: Cluster["status"]["phase"],
  status: Partial<Cluster["status"]> = {},
): Cluster {
  const base = cluster(uid, name, phase);
  return { ...base, status: { ...base.status, ...status } };
}
