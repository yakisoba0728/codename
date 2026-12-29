import { Cable, RefreshCw, Trash2 } from "lucide-react";
import { validId } from "@/api/changes";
import type { Tunnel } from "@/api/types";
import { CheckField } from "@/components/ActionFields";
import { NameField, PlanDialog } from "@/components/PlanDialog";
import { ResourceField } from "@/components/ResourceFields";
import { useI18n } from "@/i18n/I18nProvider";
import { ProviderField } from "./ProviderActions";
import { canRotate } from "./tunnels";

export function ConnectTunnel({ orgId }: { orgId: string }) {
  const ko = useI18n().locale === "ko";
  return (
    <PlanDialog primary title={ko ? "터널 연결" : "Connect tunnel"} icon={Cable} target={orgId}
      description={ko ? "Cloudflare 계정을 엣지 서버가 있는 Docker 배치 그룹에 연결합니다. 그룹 하나에 터널 한 개를 연결할 수 있습니다." :
        "Connect a Cloudflare account to a Docker placement group with an edge server. Each group can have one tunnel."}
      create={(client, input, options) => client.post("/api/v1/organizations/{orgId}/tunnels/connect/plan", {
        path: { orgId }, body: { name: input.get("name"), baseGeneration: 0, spec: {
          groupRef: input.get("group"), providerAccountRef: input.get("account"),
        } }, ...options,
      })}>
      <NameField placeholder="app-edge" />
      <ProviderField name="account" orgId={orgId} type="cloudflare" />
      <ResourceField name="group" scope={orgId} label={ko ? "엣지 배치 그룹" : "Edge placement group"}
        load={(client, pageToken, signal) => client.get("/api/v1/organizations/{orgId}/placement-groups", {
          path: { orgId }, query: { pageSize: 100, pageToken }, signal,
        })}
        accepts={(group) => group.kind === "PlacementGroup" && group.metadata.org === orgId &&
          group.status.phase !== "Decommissioned" && group.spec.runtime === "docker" && validId(group.spec.edgeServerRef)} />
    </PlanDialog>
  );
}

export function TunnelActions({ orgId, tunnel }: { orgId: string; tunnel: Tunnel }) {
  const ko = useI18n().locale === "ko";
  const { uid: tunnelId, generation, org, name } = tunnel.metadata;
  const { status } = tunnel;
  if (!validId(tunnelId) || org !== orgId || !Number.isSafeInteger(generation) || generation < 1 ||
      status.deleteOperationRef || ["Provisioning", "Deleted", "Deleting", "Rotating"].includes(status.phase)) return null;
  const target = [tunnelId, generation, status.phase].join(":");
  return (
    <>
      {canRotate(tunnel) && validId(status.providerTunnelId) ? (
        <PlanDialog icon={RefreshCw} target={target} title={ko ? "터널 키 교체" : "Rotate tunnel key"}
          description={<>{name} · {ko ? "교체 전에 연결된 커넥터와 영향을 받는 도메인을 확인합니다." :
            "Check connected connectors and dependent domains before rotation."}</>}
          create={(client, input, options) => client.post("/api/v1/organizations/{orgId}/tunnels/{tunnelId}/rotate/plan", {
            path: { orgId, tunnelId }, body: { baseGeneration: generation, compromised: input.checked("compromised") }, ...options,
          })}>
          <CheckField name="compromised" label={ko ? "기존 키가 유출되었습니다. 긴급 교체로 연결이 끊길 수 있습니다." :
            "The existing key is compromised. Emergency rotation may interrupt connections."} />
        </PlanDialog>
      ) : null}
      <PlanDialog destructive icon={Trash2} title={ko ? "터널 삭제" : "Delete tunnel"} target={target}
        description={<>{name} · {ko ? "이 터널을 사용하는 도메인을 먼저 분리합니다. 삭제 시 공급자 연결도 제거됩니다." :
          "Detach dependent domains first. Deletion removes the remote tunnel."}</>}
        create={(client, _, options) => client.post("/api/v1/organizations/{orgId}/tunnels/{tunnelId}/delete/plan", {
          path: { orgId, tunnelId }, body: { baseGeneration: generation }, ...options,
        })} />
    </>
  );
}
