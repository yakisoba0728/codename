import { useState } from "react";
import { validId } from "@/api/changes";
import { TextField } from "@/components/ActionFields";
import { Command } from "@/components/Command";
import { ResourceField } from "@/components/ResourceFields";
import { Button } from "@/components/ui/button";
import { useI18n } from "@/i18n/I18nProvider";
import { isResourceName } from "@/lib/cli";
import { selectableGroup } from "./launch";

export function composeRenderCommand(name: string, group: string, server: string) {
  if (!validId(group) || !validId(server) || !isResourceName(name) || name.length > 61) return;
  return `codename compose render ${name} --group-id ${group} --server-id ${server} --spec-file codename-${name}.json`;
}

export function ComposeImport({ orgId }: { orgId: string }) {
  const ko = useI18n().locale === "ko";
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("stack");
  return (
    <div className="grid min-w-0 gap-3">
      <Button className="justify-self-start" type="button" size="sm" variant="outline"
        aria-expanded={open} onClick={() => setOpen((shown) => !shown)}>
        {ko ? "Docker Compose 가져오기" : "Import Docker Compose"}
      </Button>
      {open ? (
        <form className="grid min-w-0 gap-3 rounded-lg bg-muted/40 p-3 text-sm" onSubmit={(event) => event.preventDefault()}>
          <p>{ko ? "한 서버에서 실행할 서비스를 앱별로 변환합니다. 원본 YAML과 .env는 로컬 컴퓨터에만 남습니다." :
            "Convert each service to an app on a single server. The original YAML and .env files stay on your computer."}</p>
          <TextField name="stack" label={ko ? "스택 이름" : "Stack name"} value={name} maxLength={61} required
            autoComplete="off" spellCheck={false} onChange={(event) => setName(event.currentTarget.value)}
            hint={ko ? "앱 이름은 스택-서비스 형식이며 합쳐서 최대 63자입니다." : "App names use stack-service and may contain up to 63 characters."} />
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
                {(server) => {
                  const command = composeRenderCommand(name, group.metadata.uid, server.metadata.uid);
                  return command ? (
                    <>
                      <p>{ko ? "compose.yaml이 있는 폴더에서 실행하세요. 태그만 있는 이미지에는 --digest 서비스=sha256:… 옵션을 추가하세요." :
                        "Run in the folder with compose.yaml. Add --digest service=sha256:… for each tag-only image."}</p>
                      <Command>{command}</Command>
                      <p>{ko ? `아래에서 codename-${name}.json을 선택해 변경 사항을 비교하세요. 계획을 적용한 뒤 앱별로 이미지를 제출하고 배포합니다.` :
                        `Choose codename-${name}.json below to compare changes. After applying the plan, submit and deploy each app's image.`}</p>
                    </>
                  ) : <p role="alert">{ko ? "이름에는 소문자, 숫자와 중간 하이픈만 사용할 수 있습니다." :
                    "Use lowercase letters and digits, with optional internal hyphens."}</p>;
                }}
              </ResourceField>
            )}
          </ResourceField>
        </form>
      ) : null}
    </div>
  );
}
