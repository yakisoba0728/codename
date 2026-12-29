import { useState } from "react";
import { validId } from "@/api/changes";
import type { Cluster, Schemas, Server } from "@/api/types";
import { CheckField, SelectField } from "@/components/ActionFields";
import { NameField, type Fields } from "@/components/PlanDialog";
import { useI18n } from "@/i18n/I18nProvider";

export function groupSpec(input: Fields): Schemas["PlacementGroupSpec"] {
  const docker = input.get("runtime") === "docker";
  const members = new Set(input.all("target"));
  const edgeServerRef = docker ? input.get("edge") || undefined : undefined;
  // The edge is a group member even when it has no workload role.
  if (edgeServerRef) members.add(edgeServerRef);
  return {
    runtime: docker ? "docker" : "kubernetes",
    region: input.get("region") || undefined,
    edgeServerRef,
    targetRefs: [...members].map((uid) => ({ kind: docker ? "Server" : "Cluster", uid })),
  };
}

export function validateGroup(input: Fields, ko: boolean) {
  const refs = groupSpec(input).targetRefs;
  if (!input.all("target").length || refs.length > 100 || !refs.every(({ uid }) => validId(uid))) {
    return ko ? "배치 대상을 하나 이상 선택하세요. 에지를 포함해 최대 100개입니다." :
      "Choose at least one placement target and at most 100 members including the edge.";
  }
  return undefined;
}

export function eligibleGroupMember(item: Server | Cluster, orgId: string) {
  return item.metadata.org === orgId && validId(item.metadata.uid) && item.status.phase !== "Decommissioned";
}

export function GroupFields({ servers, clusters }: { servers: readonly Server[]; clusters: readonly Cluster[] }) {
  const ko = useI18n().locale === "ko";
  const [docker, setDocker] = useState(true);
  const targets = docker ? servers.filter((s) => s.spec.roles.includes("workload")) : clusters;
  return (
    <>
      <NameField placeholder="default-group" />
      <SelectField label={ko ? "런타임" : "Runtime"} name="runtime" onChange={(e) => setDocker(e.target.value === "docker")}>
        <option value="docker">Docker</option><option value="kubernetes">Kubernetes</option>
      </SelectField>
      <fieldset className="grid min-w-0 gap-2">
        <legend className="mb-2 text-sm font-medium">{ko ? "배치 대상" : "Placement targets"}</legend>
        {targets.map(({ metadata }) =>
          <CheckField name="target" key={metadata.uid} value={metadata.uid} label={metadata.name} />)}
        {targets.length ? null : <p className="text-sm text-muted-foreground">{ko ? "연결 가능한 대상이 없습니다." : "No eligible targets."}</p>}
      </fieldset>
      {docker ? (
        <SelectField label={ko ? "에지 서버" : "Edge server"} name="edge">
          <option value="">{ko ? "지정 안 함" : "None"}</option>
          {servers.filter((s) => s.spec.roles.includes("edge")).map(({ metadata }) =>
            <option value={metadata.uid} key={metadata.uid}>{metadata.name}</option>)}
        </SelectField>
      ) : null}
      <NameField label={ko ? "지역 (선택)" : "Region (optional)"} name="region" hint={null} required={false} />
    </>
  );
}
