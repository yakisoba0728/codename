import { useState, type ReactNode } from "react";
import type { SecretRef } from "@/api/types";
import { CheckField, SelectField, TextField } from "@/components/ActionFields";
import { Command } from "@/components/Command";
import { ResourceField, type EnvPath } from "@/components/ResourceFields";
import { useExpiryClock } from "@/hooks/useExpiryClock";
import { useI18n } from "@/i18n/I18nProvider";
import { isResourceName } from "@/lib/cli";
import { DockerTargetFields } from "./DockerTargetFields";
import { activeRuntimeSecret, postgresNameLimit, validClaim, volumeBytes } from "./dataService";
import { currentCatalog, templateCatalog, templateCommands, type Template, type TemplateResources } from "./templateCommands";

type Scope = { path: EnvPath };

export function TemplateSetup({ path }: Scope) {
  const ko = useI18n().locale === "ko";
  const [open, setOpen] = useState(false);
  return (
    <details className="min-w-0 rounded-xl border bg-card" onToggle={(event) => setOpen(event.currentTarget.open)}>
      <summary className="cursor-pointer p-4 text-sm font-medium">{ko ? "개발용 앱 템플릿" : "Development app templates"}</summary>
      {open && <ChooseTemplate key={path.orgId + path.projectId + path.environmentId} path={path} />}
    </details>
  );
}

function ChooseTemplate({ path }: Scope) {
  const ko = useI18n().locale === "ko";
  const [choice, setChoice] = useState("");
  const now = useExpiryClock([templateCatalog.issuedAt, templateCatalog.expiresAt], false);
  const item = templateCatalog.entries.find((entry) => entry.name === choice);
  return (
    <form className="grid min-w-0 gap-3 border-t p-4 text-sm" onSubmit={(event) => event.preventDefault()}>
      <p>{ko ? "단일 Linux amd64 Docker 서버용 개발 예제입니다. 공식 지원과 전체 배포 검증은 준비 중입니다." :
        "Development examples for one Linux amd64 Docker host. Official support and end-to-end deployment checks are pending."}</p>
      {currentCatalog(now) ? (
        <>
          <SelectField name="template" label={ko ? "앱 템플릿" : "App template"} value={choice}
            onChange={(event) => setChoice(event.currentTarget.value)}>
            <option value="">{ko ? "템플릿을 선택합니다" : "Select a template"}</option>
            {templateCatalog.entries.map((entry) => <option key={entry.name} value={entry.name}>{entry.title}</option>)}
          </SelectField>
          {item && <ConfigureTemplate key={item.name} path={path} item={item} now={now} />}
        </>
      ) : <p role="alert">{ko ? "카탈로그 유효기간을 확인하고 CLI와 콘솔을 같은 버전으로 업데이트합니다." :
        "Check the catalog validity period and update the CLI and console to matching versions."}</p>}
    </form>
  );
}

type Settings = Scope & { item: Template; now: number };

function ConfigureTemplate({ path, item, now }: Settings) {
  const ko = useI18n().locale === "ko";
  const [name, setName] = useState<string>(item.name);
  const [accepted, setAccepted] = useState(false);
  const max = item.name === "postgresql" ? postgresNameLimit : 63;
  const valid = isResourceName(name) && name.length <= max;
  const { cpus, memoryBytes, volumeBytes: size } = item.minimum;
  return (
    <>
      <div className="grid min-w-0 gap-1 rounded-lg bg-muted/40 p-3">
        <strong>{item.title} · {ko ? "템플릿" : "Template"} v{item.version}</strong>
        <span>{cpus} CPU · {memoryBytes / (1 << 20)} MiB RAM{size > 0 && ` · ${size / (1 << 30)} GiB ${ko ? "볼륨" : "volume"}`}</span>
        <code className="break-all text-xs">{item.digest}</code>
        <p>{item.name === "umami" ? ko ?
          "앱 내부망에서 접속 가능한 PostgreSQL 전용 계정의 DATABASE_URL과 별도 APP_SECRET이 필요합니다. 템플릿은 네트워크를 연결하지 않습니다. 배포 후 /api/heartbeat를 확인하고 초기 관리자 암호를 변경합니다." :
          "Provide DATABASE_URL for a dedicated PostgreSQL account reachable from the private app network and a separate APP_SECRET. The template does not connect networks. Check /api/heartbeat and change the initial admin password."
          : ko ? "서버에 고정된 비어 있는 볼륨을 고릅니다. 볼륨 사용 여부는 계획 단계에서 확인합니다." :
            "Choose an unused volume pinned to this host. The plan checks availability."}</p>
        {item.name === "uptime-kuma" && <p>{ko ?
          "새 볼륨의 /app/data만 실행 사용자에 맞게 준비합니다. 기존 볼륨의 소유권은 변경하지 않습니다." :
          "Only a fresh /app/data volume is initialized for the workload user. Existing ownership is preserved."}</p>}
      </div>
      <Command>{`codename template show ${item.name} -o json`}</Command>
      <CheckField name="development" checked={accepted} onChange={(event) => setAccepted(event.currentTarget.checked)}
        label={ko ? "CLI에서 버전과 digest를 대조하고 개발용 예제 사용에 동의합니다." :
          "I checked the version and digest in the CLI and accept this development example."} />
      {accepted && <>
        <TextField name="appName" label={ko ? "새 앱 이름" : "New app name"} maxLength={max} required
          spellCheck={false} value={name} onChange={(event) => setName(event.currentTarget.value)} />
        {!valid && <p role="alert">{ko ? "소문자, 숫자와 중간 하이픈만 사용합니다." :
          "Use lowercase letters and digits, with optional internal hyphens."}</p>}
        <DockerTargetFields orgId={path.orgId}>
          {(group, server) => (
            <TemplateInputs key={group + server} path={path} item={item} server={server}>
              {(input) => <Instructions commands={templateCommands(path, group, server, name, input, now)} />}
            </TemplateInputs>
          )}
        </DockerTargetFields>
      </>}
    </>
  );
}

type Inputs = Scope & { item: Template; server: string; children: (input: TemplateResources) => ReactNode };

function TemplateInputs({ path, item, server, children }: Inputs) {
  const ko = useI18n().locale === "ko";
  if (item.name === "umami") {
    return (
      <Secret path={path} field="database" label="DATABASE_URL">
        {(database, choices) => <AppSecret database={database} choices={choices}>{children}</AppSecret>}
      </Secret>
    );
  }
  return (
    <ResourceField name="volume" scope={server} label={ko ? "이 서버의 볼륨 요청" : "Volume claim on this host"}
      load={(client, pageToken, signal) => client.get(
        "/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/volume-claims",
        { path, query: { pageToken, pageSize: 100 }, signal })}
      accepts={(claim) => validClaim(claim, path) && claim.spec.serverRef === server &&
        volumeBytes(claim.spec.size) >= BigInt(item.minimum.volumeBytes)}>
      {(claim) => item.name === "postgresql" ? (
        <Secret path={path} field="password" label="POSTGRES_PASSWORD">
          {(password) => children({ template: "postgresql", volume: claim.metadata.uid, password })}
        </Secret>
      ) : children({ template: "uptime-kuma", volume: claim.metadata.uid })}
    </ResourceField>
  );
}

function AppSecret({ database, choices, children }: {
  database: string;
  choices: readonly SecretRef[];
  children: Inputs["children"];
}) {
  const ko = useI18n().locale === "ko";
  const [value, setValue] = useState("");
  const remaining = choices.filter((item) => item.metadata.uid !== database);
  const selected = remaining.find((item) => item.metadata.uid === value);
  return (
    <>
      <SelectField name="appSecret" label="APP_SECRET" required value={selected?.metadata.uid ?? ""}
        onChange={(event) => setValue(event.currentTarget.value)}>
        <option value="">{remaining.length ? (ko ? "선택하세요" : "Select an item") :
          (ko ? "다른 런타임 시크릿이 필요합니다." : "A second runtime secret is required.")}</option>
        {remaining.map((item) => (
          <option key={item.metadata.uid} value={item.metadata.uid} dir="auto">
            {item.spec.key} · v{item.status.version} · {item.metadata.uid.slice(-8)}
          </option>
        ))}
      </SelectField>
      {selected && children({ template: "umami", database, secret: selected.metadata.uid })}
    </>
  );
}

type SecretProps = Scope & {
  field: string;
  label: string;
  children: (uid: string, choices: readonly SecretRef[]) => ReactNode;
};

function Secret({ path, field, label, children }: SecretProps) {
  return (
    <ResourceField name={field} scope={path.environmentId} label={label}
      load={(client, pageToken, signal) => client.get("/api/v1/organizations/{orgId}/secret-refs",
        { path: { orgId: path.orgId }, query: { pageToken, pageSize: 100 }, signal })}
      accepts={(secret) => activeRuntimeSecret(secret, path)}
      describe={(secret) => secret.spec.key + " · v" + secret.status.version}>
      {(secret, choices) => children(secret.metadata.uid, choices)}
    </ResourceField>
  );
}

function Instructions({ commands }: { commands: ReturnType<typeof templateCommands> }) {
  const ko = useI18n().locale === "ko";
  if (!commands) return null;
  return (
    <div className="grid min-w-0 gap-2 rounded-lg bg-muted/40 p-3">
      <strong>{ko ? "1. 대상 서버에서 실행" : "1. Run on the target host"}</strong>
      <p>{ko ? "NODE에 에이전트 상태 경로를 설정합니다. 새 파일에 서명한 관측치를 저장합니다." :
        "Set NODE to the agent state directory. Save the signed report in a new file."}</p>
      <Command>{commands.report}</Command>
      <strong>{ko ? "2. 관리 PC에서 계획 검토" : "2. Review the plan on the management computer"}</strong>
      <p className="break-all">{ko ? `${commands.file} 파일을 작업 폴더로 옮겨 15분 안에 실행합니다.` :
        `Transfer ${commands.file} to your working directory and run within 15 minutes.`}</p>
      <Command>{commands.plan}</Command>
      <strong>{ko ? "3. 검토한 계획으로 앱 생성" : "3. Create the app from the reviewed plan"}</strong>
      <p>{ko ? "변경 내용을 검토하고 필요한 승인을 받으세요. 위 CLI가 출력한 --plan-digest 값을 PLAN_DIGEST에, --idempotency-key 값을 REQUEST_KEY에 설정합니다. 템플릿 digest와 계획 digest는 다릅니다." :
        "Review the changes and obtain any required approval. Set PLAN_DIGEST and REQUEST_KEY to the --plan-digest and --idempotency-key values printed by the CLI. The plan digest differs from the template digest."}</p>
      <p>{ko ? "관측 파일이 만료되면 같은 서버에서 새로 받아 교체합니다. 앱 생성 후 이미지 등록과 배포는 앱 화면에서 진행합니다." :
        "If the report expires, replace it with a fresh one from the same host. Register the image and deploy separately on the app page."}</p>
      <Command>{commands.apply}</Command>
      <details>
        <summary className="cursor-pointer">{ko ? "선택 사항 · 일반 선언 JSON 비교" : "Optional · compare plain JSON declarations"}</summary>
        <p className="my-2">{ko ? "아래 환경 설정에서 비교할 파일을 만듭니다. 가져온 JSON에는 템플릿 서명과 노드 검증 결과가 포함되지 않습니다. 설치 계획은 위 명령을 사용합니다." :
          "Generate a file to compare under configuration import. Plain JSON omits template signatures and host checks. Use the plan command above for installation."}</p>
        <Command>{commands.render}</Command>
      </details>
    </div>
  );
}
