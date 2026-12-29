import type { ReactNode } from "react";
import { ResourceField } from "@/components/ResourceFields";
import { useI18n } from "@/i18n/I18nProvider";
import { selectableGroup } from "./launch";

type Props = {
  orgId: string;
  children: (group: string, server: string) => ReactNode;
};

/** Host choices are scoped to the current group and reset when the group changes. */
export function DockerTargetFields({ orgId, children }: Props) {
  const ko = useI18n().locale === "ko";
  return (
    <ResourceField name="group" scope={orgId} label={ko ? "Docker 배치 그룹" : "Docker placement group"}
      load={(client, pageToken, signal) => client.get("/api/v1/organizations/{orgId}/placement-groups",
        { path: { orgId }, query: { pageSize: 100, pageToken }, signal })}
      accepts={(g) => g.kind === "PlacementGroup" && g.metadata.org === orgId && g.spec.runtime === "docker" && selectableGroup(g)}>
      {(group) => (
        <ResourceField name="server" scope={group.metadata.uid} label={ko ? "그룹 내 워크로드 서버" : "Workload server in this group"}
          load={(client, pageToken, signal) => client.get("/api/v1/organizations/{orgId}/servers",
            { path: { orgId }, query: { pageSize: 100, pageToken }, signal })}
          accepts={(s) => s.kind === "Server" && s.metadata.org === orgId && s.spec.roles.includes("workload") && s.status.phase === "Ready" &&
            group.spec.targetRefs.some((target) => target.kind === "Server" && target.uid === s.metadata.uid)}>
          {(server) => children(group.metadata.uid, server.metadata.uid)}
        </ResourceField>
      )}
    </ResourceField>
  );
}
