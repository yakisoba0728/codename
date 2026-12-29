import { FolderPlus, Plus } from "lucide-react";
import { CheckField } from "@/components/ActionFields";
import { NameField, PlanDialog } from "@/components/PlanDialog";
import { useI18n } from "@/i18n/I18nProvider";

export function CreateProject({ orgId, name }: { orgId: string; name: string }) {
  const ko = useI18n().locale === "ko";
  return (
    <PlanDialog target={orgId} title={ko ? "프로젝트 추가" : "New project"} icon={FolderPlus} primary
      description={ko ? `${name} 조직에 앱과 환경을 관리할 프로젝트를 만듭니다.` : `Create a project for applications and environments in ${name}.`}
      create={(client, input, options) => client.post("/api/v1/organizations/{orgId}/projects/plan", {
        path: { orgId }, body: { name: input.get("name"), baseGeneration: 0 }, ...options,
      })}>
      <NameField placeholder="storefront" />
    </PlanDialog>
  );
}

export function CreateEnvironment({ orgId, projectId, name }: { orgId: string; projectId: string; name: string }) {
  const ko = useI18n().locale === "ko";
  return (
    <PlanDialog target={projectId} title={ko ? "환경 추가" : "New environment"} icon={Plus}
      description={ko ? `${name} 프로젝트에 앱을 배포할 환경을 만듭니다.` : `Add a deployment environment to ${name}.`}
      create={(client, input, options) => client.post("/api/v1/organizations/{orgId}/projects/{projectId}/environments/plan", {
        path: { orgId, projectId },
        body: { name: input.get("name"), baseGeneration: 0, protected: input.checked("protected") }, ...options,
      })}>
      <NameField placeholder="production" />
      <CheckField name="protected" defaultChecked
        label={ko ? "보호 환경으로 만들고 AI 변경에 사람의 승인을 요구합니다." : "Protect this environment and require human approval for AI changes."} />
    </PlanDialog>
  );
}
