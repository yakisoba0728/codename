import { Boxes, Layers3, Pencil, ServerPlus, Trash2 } from "lucide-react";
import { useState } from "react";
import type { Cluster, Schemas, Server } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import { CheckField, SelectField, TextField } from "@/components/ActionFields";
import { IdField, NameField, PlanDialog } from "@/components/PlanDialog";
import { ProblemCard } from "@/components/ProblemCard";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { loadProjects } from "../sc02-projects/projects";

const roles: Schemas["AgentRole"][] = ["workload", "edge", "builder", "cluster-connector"];

function ServerFields({ existing }: { existing?: Server }) {
  const ko = useI18n().locale === "ko";
  const [tailscale, setTailscale] = useState(existing?.spec.network.provider === "tailscale");
  return (
    <>
      <NameField defaultValue={existing?.metadata.name} placeholder="worker-01" />
      <fieldset className="grid min-w-0 gap-2 sm:grid-cols-2">
        <legend className="mb-2 text-sm font-medium">{ko ? "서버 역할" : "Server roles"}</legend>
        {roles.map((role) =>
          <CheckField key={role} name="role" label={role} value={role}
            defaultChecked={existing ? existing.spec.roles.includes(role) : role === "workload"} />)}
      </fieldset>
      {!existing ? (
        <SelectField label={ko ? "사설망" : "Private network"} name="network" onChange={(e) => setTailscale(e.target.value === "tailscale")}>
          <option value="byo">{ko ? "기존 사설망" : "Existing private network"}</option>
          <option value="tailscale">Tailscale</option>
        </SelectField>
      ) : null}
      {tailscale ? (
        <IdField name="provider" label={ko ? "연결된 Tailscale 계정 ID" : "Linked Tailscale account ID"}
          defaultValue={existing?.status.providerAccountRef}
          hint={existing ? (ko ? "검토할 때 기존 연결과 같은지 확인합니다." :
            "Confirm the linked account when reviewing the plan.") :
            (ko ? "네트워크 가입 키는 설치 호스트에서 CLI로 수령합니다." : "Claim network enrollment credentials on the install host with the CLI.")} />
      ) : null}
      <TextField name="address" defaultValue={existing?.spec.network.privateAddress} maxLength={253}
        label={ko ? "사설 IP 주소 (선택)" : "Private IP address (optional)"} placeholder="10.0.0.12" />
    </>
  );
}

export function ServerPlanButton({ orgId, server }: { orgId: string; server?: Server }) {
  const ko = useI18n().locale === "ko";
  const labels = Object.entries(server?.metadata.labels ?? {});
  if (server && (server.metadata.org !== orgId || server.status.phase === "Decommissioned" ||
    !server.metadata.generation || labels.some(([, value]) => value.truncated))) return null;
  return (
    <PlanDialog icon={server ? Pencil : ServerPlus} primary={!server}
      title={server ? (ko ? "서버 편집" : "Edit server") : (ko ? "서버 추가" : "Add server")}
      target={server ? server.metadata.uid + "/" + server.metadata.generation : orgId}
      description={server ? server.metadata.name : ko ?
        "적용 후 설치 호스트에서 에이전트를 등록하고 가입 요청의 지문을 확인하세요." :
        "After applying, enroll the agent on the host and verify the fingerprint in its request."}
      validate={(input) => !input.all("role").length ? (ko ? "역할을 하나 이상 선택하세요." : "Choose at least one role.") : undefined}
      create={(client, input, options) => {
        const body: Schemas["ServerPlan"] = {
          name: input.get("name"), baseGeneration: server?.metadata.generation ?? 0,
          spec: {
            roles: roles.filter((role) => input.all("role").includes(role)),
            network: {
              provider: server?.spec.network.provider ?? (input.get("network") === "tailscale" ? "tailscale" : "byo"),
              privateAddress: input.get("address") || undefined,
            },
            openTailnetAccepted: server?.spec.openTailnetAccepted ?? false,
          },
          labels: server?.metadata.labels && Object.fromEntries(labels.map(([key, value]) => [key, value.text])),
          providerAccountRef: input.get("provider") || undefined,
        };
        return server
          ? client.post("/api/v1/organizations/{orgId}/servers/{serverId}/edit/plan",
            { path: { orgId, serverId: server.metadata.uid }, body, ...options })
          : client.post("/api/v1/organizations/{orgId}/servers/plan", { path: { orgId }, body, ...options });
      }}>
      <ServerFields existing={server} />
    </PlanDialog>
  );
}

function ClusterFields({ orgId }: { orgId: string }) {
  const { client } = useAppContext();
  const ko = useI18n().locale === "ko";
  const scope = useApi((signal) => loadProjects(client, orgId, signal), [client, orgId]);
  return (
    <>
      <NameField placeholder="k3s-west" />
      {scope.status === "error" ? <ProblemCard error={scope.error} onRetry={scope.reload} /> : null}
      <SelectField required name="environment" label={ko ? "프로젝트와 환경" : "Project and environment"} defaultValue="">
        <option disabled value="">{scope.status === "loading" ? (ko ? "불러오는 중…" : "Loading…") : (ko ? "환경 선택" : "Select an environment")}</option>
        {scope.status === "ready" ? scope.data.entries.map(({ project, environments }) =>
          <optgroup label={project.metadata.name} key={project.metadata.uid}>
            {environments.items.map((env) =>
              <option key={env.metadata.uid} value={project.metadata.uid + "/" + env.metadata.uid}>{env.metadata.name}</option>)}
          </optgroup>) : null}
      </SelectField>
      <SelectField label={ko ? "배포판" : "Distribution"} name="distribution">
        <option value="k3s">k3s</option><option value="kubernetes">Kubernetes</option>
      </SelectField>
      <div className="grid gap-3 sm:grid-cols-2">
        <NameField name="namespace" label={ko ? "앱 네임스페이스" : "App namespace"} hint={null} />
        <NameField name="gatewayNamespace" label={ko ? "게이트웨이 네임스페이스" : "Gateway namespace"} hint={null} />
        <NameField name="gatewayName" label={ko ? "게이트웨이 이름" : "Gateway name"} hint={null} />
        <NameField name="listener" label={ko ? "리스너 이름" : "Listener name"} hint={null} placeholder="https" />
      </div>
    </>
  );
}

export function ConnectCluster({ orgId }: { orgId: string }) {
  const ko = useI18n().locale === "ko";
  return (
    <PlanDialog target={orgId} icon={Boxes} title={ko ? "클러스터 연결" : "Connect cluster"}
      description={ko ? "기존 클러스터의 네임스페이스와 Gateway API 리스너를 지정하세요." :
        "Choose the namespace and Gateway API listener on an existing cluster."}
      create={(client, input, options) => {
        const [projectRef = "", environmentRef = ""] = input.get("environment").split("/");
        return client.post("/api/v1/organizations/{orgId}/clusters/connect/plan", {
          path: { orgId }, body: {
            name: input.get("name"), baseGeneration: 0, projectRef, environmentRef,
            spec: { runtime: "kubernetes", distribution: input.get("distribution") === "k3s" ? "k3s" : "kubernetes" },
            namespace: input.get("namespace"), gatewayNamespace: input.get("gatewayNamespace"),
            gatewayName: input.get("gatewayName"), gatewayListener: input.get("listener"),
          }, ...options,
        });
      }}>
      <ClusterFields orgId={orgId} />
    </PlanDialog>
  );
}

function GroupFields({ servers, clusters }: { servers: readonly Server[]; clusters: readonly Cluster[] }) {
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

export function CreateGroup({ orgId, servers, clusters }: { orgId: string; servers: readonly Server[]; clusters: readonly Cluster[] }) {
  const ko = useI18n().locale === "ko";
  const eligible = (item: Server | Cluster) => item.metadata.org === orgId && item.status.phase !== "Decommissioned";
  return (
    <PlanDialog target={orgId} icon={Layers3} title={ko ? "배치 그룹 만들기" : "New placement group"}
      description={ko ? "앱을 실행할 대상을 선택하세요. 적용 후 사용할 환경에 그룹을 연결하세요." :
        "Choose where applications can run. Grant the group to an environment after applying."}
      validate={(input) => {
        const total = input.all("target").length;
        if (!total || total > 100) return ko ? "대상을 1~100개 선택하세요." : "Select between 1 and 100 targets.";
        return undefined;
      }}
      create={(client, input, options) => {
        const docker = input.get("runtime") === "docker";
        return client.post("/api/v1/organizations/{orgId}/placement-groups/plan", {
          path: { orgId }, body: { name: input.get("name"), baseGeneration: 0, spec: {
            runtime: docker ? "docker" : "kubernetes",
            region: input.get("region") || undefined, edgeServerRef: input.get("edge") || undefined,
            targetRefs: input.all("target").map((uid) => ({ kind: docker ? "Server" : "Cluster", uid })),
          } }, ...options,
        });
      }}>
      <GroupFields servers={servers.filter(eligible)} clusters={clusters.filter(eligible)} />
    </PlanDialog>
  );
}

export function RetireTarget({ target }: { target: Server | Cluster }) {
  const ko = useI18n().locale === "ko";
  const { uid, name, org: orgId, generation } = target.metadata;
  if (target.status.phase === "Decommissioned" || !generation) return null;
  return (
    <PlanDialog target={uid + "/" + generation} icon={Trash2} destructive
      title={target.kind === "Server" ? (ko ? "서버 등록 해제" : "Remove server") : (ko ? "클러스터 연결 해제" : "Disconnect cluster")}
      description={ko ? `${name}의 활성 배치와 에이전트를 먼저 정리하세요. 해제할 대상을 계획에서 확인하세요.` :
        `Clear active workloads and agents on ${name} first. Check the target in the resulting plan.`}
      create={(client, _, options) => target.kind === "Server" ?
        client.post("/api/v1/organizations/{orgId}/servers/{serverId}/remove/plan",
          { path: { orgId, serverId: uid }, body: { baseGeneration: generation }, ...options }) :
        client.post("/api/v1/organizations/{orgId}/clusters/{clusterId}/remove/plan",
          { path: { orgId, clusterId: uid }, body: { baseGeneration: generation }, ...options })} />
  );
}
