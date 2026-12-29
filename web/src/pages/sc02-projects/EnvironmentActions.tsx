import { Boxes, ShieldCheck } from "lucide-react";
import { validId } from "@/api/changes";
import type { Environment } from "@/api/types";
import { CheckField, TextField } from "@/components/ActionFields";
import { PlanDialog } from "@/components/PlanDialog";
import { useAppContext } from "@/app/AppContext";
import { useApi } from "@/hooks/useApi";
import { ProblemCard } from "@/components/ProblemCard";
import type { EnvPath } from "@/components/ResourceFields";
import { useI18n } from "@/i18n/I18nProvider";
import { eligibleGroupMember, GroupFields, groupSpec, validateGroup } from "../sc04-servers/PlacementGroupFields";
import { loadClusters, loadServers } from "../sc04-servers/servers";

function PlacementTargets({ orgId }: { orgId: string }) {
  const { client } = useAppContext();
  const ko = useI18n().locale === "ko";
  const servers = useApi((signal) => loadServers(client, orgId, signal), [client, orgId]);
  const clusters = useApi((signal) => loadClusters(client, orgId, signal), [client, orgId]);
  return (
    <>
      {servers.status === "error" && <ProblemCard error={servers.error} onRetry={servers.reload} />}
      {clusters.status === "error" && <ProblemCard error={clusters.error} onRetry={clusters.reload} />}
      {(servers.status === "loading" || clusters.status === "loading") && (
        <p role="status" className="text-sm">{ko ? "배치 대상 불러오는 중…" : "Loading placement targets…"}</p>
      )}
      {((servers.status === "ready" && !servers.data.complete) || (clusters.status === "ready" && !clusters.data.complete)) && (
        <p role="status" className="text-sm">{ko ? "대상 목록 중 일부만 표시됩니다." : "The list of targets is incomplete."}</p>
      )}
      <GroupFields
        servers={servers.status === "ready" ? servers.data.items.filter((s) => s.kind === "Server" && eligibleGroupMember(s, orgId)) : []}
        clusters={clusters.status === "ready" ? clusters.data.items.filter((c) => c.kind === "Cluster" && eligibleGroupMember(c, orgId)) : []}
      />
    </>
  );
}

const risks = ["sensitive", "destructive"] as const;
const keysOf = (value: string) => value.split(/[,\s]+/).filter(Boolean);

export function EnvironmentActions({ path, environment }: { path: EnvPath; environment: Environment }) {
  const ko = useI18n().locale === "ko";
  const { metadata: { uid, name, generation, org, project }, spec: { aiPolicy } } = environment;
  if (environment.kind !== "Environment" || uid !== path.environmentId || org !== path.orgId || project !== path.projectId ||
    !validId(uid) || !Number.isSafeInteger(generation) || generation < 1 || environment.status.phase === "Decommissioned") return null;
  const target = uid + ":" + generation;
  return (
    <div className="flex flex-wrap gap-2">
      <PlanDialog title={ko ? "환경 배치 그룹 만들기" : "New environment placement group"} icon={Boxes} target={target}
        description={<>{name} · {ko ? "새 그룹을 만들고 이 환경에 사용 권한을 부여합니다. 조직에서 사용하지 않는 이름을 지정하세요." :
          "Create a placement group and grant it to this environment. Choose a name unused in the organization."}</>}
        validate={(input) => validateGroup(input, ko)}
        create={(client, input, options) => client.post("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/spec/plan", {
          path, body: {
            documents: [{
              apiVersion: "codename.example/v1alpha1", kind: "PlacementGroup", metadata: { name: input.get("name") },
              spec: groupSpec(input),
            }],
            baseGenerations: { ["PlacementGroup/" + input.get("name")]: 0 },
          }, ...options,
        })}>
        <PlacementTargets orgId={org} />
      </PlanDialog>
      <PlanDialog title={ko ? "AI 변경 정책" : "AI change policy"} icon={ShieldCheck} target={target}
        description={<>{name} · {ko ? "환경의 보호 여부, 수정 가능한 일반 설정 키와 별도 확인이 필요한 작업을 정합니다." :
          "Review environment protection, editable configuration keys and risks requiring separate confirmation."}</>}
        validate={(input) => {
          const keys = keysOf(input.get("keys"));
          if (keys.length > 128 || new Set(keys).size !== keys.length || keys.some((key) => !/^[A-Z_][A-Z0-9_]{0,63}$/.test(key))) {
            return ko ? "대문자·숫자·밑줄로 된 키를 중복 없이 최대 128개 입력합니다." : "Use up to 128 unique variable names in uppercase.";
          }
          return undefined;
        }}
        create={(client, input, options) => client.post("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/ai-policy/plan", {
          path, body: { baseGeneration: generation, aiPolicy: {
            protected: input.checked("protected"), mutableKeys: keysOf(input.get("keys")),
            confirmationTokenRisks: risks.filter((risk) => input.checked(risk)),
          } }, ...options,
        })}>
        <CheckField name="protected" label={ko ? "환경 보호" : "Protect environment"} defaultChecked={aiPolicy.protected} />
        <TextField name="keys" label={ko ? "변경 가능한 키 (선택)" : "Mutable keys (optional)"}
          defaultValue={aiPolicy.mutableKeys?.join(", ")} spellCheck={false} maxLength={8448}
          hint={ko ? "쉼표로 구분한 키 이름만 입력합니다. 값은 입력하지 않습니다." : "Enter comma-separated key names only. Omit values."} />
        <fieldset className="grid gap-2">
          <legend className="mb-2 text-sm font-medium">{ko ? "별도 확인을 요구할 위험 등급" : "Require confirmation for"}</legend>
          {risks.map((risk) => <CheckField key={risk} name={risk} label={risk} defaultChecked={aiPolicy.confirmationTokenRisks.includes(risk)} />)}
        </fieldset>
      </PlanDialog>
    </div>
  );
}
