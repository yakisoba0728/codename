import { KeyRound, Link2, ShieldOff } from "lucide-react";
import { useState } from "react";
import { validId } from "@/api/changes";
import type { Schemas, SecretRef } from "@/api/types";
import { SelectField, TextField } from "@/components/ActionFields";
import { PlanDialog, type Fields } from "@/components/PlanDialog";
import { ApplicationFields, EnvironmentFields, ProjectField } from "@/components/ResourceFields";
import { UntrustedText } from "@/components/UntrustedText";
import { useI18n } from "@/i18n/I18nProvider";
import { versionOf } from "./secrets";

type Purpose = Schemas["ScopedSecretValuePlan"]["purpose"];
type Props = { orgId: string; secret: SecretRef };
const keyPattern = "[A-Z_][A-Z0-9_]{0,63}";
const maxBytes = 65536;
const purposes: Record<Purpose, [string, string]> = {
  runtime: ["앱 실행", "App runtime"],
  build: ["빌드", "Build"],
  "registry-pull": ["이미지 다운로드", "Registry pull"],
  "registry-push": ["이미지 업로드", "Registry push"],
  "source-key": ["GitHub 앱 개인 키", "GitHub App private key"],
  webhook: ["GitHub 웹훅", "GitHub webhook"],
  notification: ["알림", "Notification"],
  backup: ["백업", "Backup"],
  "provider-cloudflare": ["Cloudflare", "Cloudflare"],
  "provider-tailscale": ["Tailscale", "Tailscale"],
};

function SecretFields({ orgId, existing }: { orgId: string; existing?: SecretRef }) {
  const ko = useI18n().locale === "ko";
  const [scope, setScope] = useState("environment");
  const [fromFile, setFromFile] = useState(false);
  return (
    <>
      {!existing ? (
        <>
          <TextField name="key" label={ko ? "키" : "Key"} required pattern={keyPattern} maxLength={64}
            spellCheck={false} placeholder="DATABASE_URL" hint={ko ? "대문자·숫자·밑줄로 작성하고 첫 글자에 숫자는 피하세요." : "Use uppercase letters, digits and underscores. Start with a letter or underscore."} />
          <SelectField name="scope" label={ko ? "사용 범위" : "Scope"} value={scope} onChange={(e) => setScope(e.target.value)}>
            <option value="environment">{ko ? "환경" : "Environment"}</option>
            <option value="project">{ko ? "프로젝트" : "Project"}</option>
            <option value="organization">{ko ? "조직 전체" : "Organization"}</option>
          </SelectField>
          {scope === "environment" ? <EnvironmentFields orgId={orgId} /> :
            scope === "project" ? <ProjectField orgId={orgId} /> : null}
        </>
      ) : (
        <p className="break-all font-mono text-xs">
          <UntrustedText text={existing.spec.key} source="secret-key" /> · {existing.metadata.uid} · g{existing.metadata.generation}
        </p>
      )}
      <SelectField name="purpose" label={ko ? "용도" : "Purpose"} required disabled={Boolean(existing?.status.purpose)}
        defaultValue={existing ? existing.status.purpose ?? "" : "runtime"}
        hint={existing ? (ko ? "기존과 같은 용도를 선택하세요. 키와 범위는 유지됩니다." : "Select the original purpose. The key and scope stay the same.") : undefined}>
        <option value="">{ko ? "원래 용도 선택" : "Select original purpose"}</option>
        {Object.entries(purposes).map(([id, labels]) => <option key={id} value={id}>{labels[ko ? 0 : 1]} · {id}</option>)}
      </SelectField>
      <SelectField name="input" label={ko ? "입력 방식" : "Input method"} value={fromFile ? "file" : "text"}
        onChange={(e) => setFromFile(e.target.value === "file")}>
        <option value="text">{ko ? "한 줄 입력" : "Single line"}</option>
        <option value="file">{ko ? "UTF-8 파일" : "UTF-8 file"}</option>
      </SelectField>
      {fromFile ? (
        <TextField key="file" name="file" type="file" label={ko ? "시크릿 파일" : "Secret file"} required data-private
          hint={ko ? "최대 64 KiB입니다. 줄바꿈을 포함해 파일 내용만 전송합니다." : "Up to 64 KiB. Only the contents are sent, including line breaks."} />
      ) : (
        <TextField key="value" name="value" type="password" data-private autoComplete="new-password"
          label={ko ? "새 값" : "New value"} required spellCheck={false} autoCapitalize="none" maxLength={maxBytes}
          hint={ko ? "여러 줄의 값은 파일로 입력하세요." : "Use a file for multiline values."} />
      )}
    </>
  );
}

export function SetSecret({ orgId, secret }: { orgId: string; secret?: SecretRef }) {
  const ko = useI18n().locale === "ko";
  const title = secret ? (ko ? "새 버전" : "New version") : (ko ? "시크릿 추가" : "Add secret");
  function validate(input: Fields) {
    const size = input.get("input") === "file" ? input.file("file")?.size : new TextEncoder().encode(input.raw("value")).length;
    if (!size || size > maxBytes) return ko ? "1바이트 이상 64 KiB 이하로 입력하세요." : "Use between 1 byte and 64 KiB.";
    if (!secret && input.get("scope") !== "organization" && (!validId(input.get("project")) ||
      (input.get("scope") === "environment" && !validId(input.get("environment"))))) {
      return ko ? "사용 범위를 먼저 선택하세요." : "Select the scope first.";
    }
    return undefined;
  }
  return (
    <PlanDialog title={title} primary={!secret} icon={KeyRound} sensitive validate={validate}
      target={secret ? secret.metadata.uid + ":" + secret.metadata.generation : orgId}
      description={ko ? "입력한 값은 계획을 만들 때 암호화해 보관하며 다시 표시하지 않습니다. 적용할 때 인증 앱 코드가 필요합니다." :
        "The submitted value is encrypted when staging the plan. It cannot be read back. Applying requires an authenticator code."}
      create={async (client, input, options) => {
        const file = input.file("file");
        const value = file ? new TextDecoder("utf-8", { fatal: true, ignoreBOM: true }).decode(await file.arrayBuffer()) : input.raw("value");
        options.signal.throwIfAborted();
        return client.post("/api/v1/organizations/{orgId}/secret-refs/value/plan", {
          path: { orgId }, body: {
            key: secret?.spec.key ?? input.get("key"), purpose: secret?.status.purpose ?? input.get("purpose") as Purpose, value,
            projectRef: secret ? secret.metadata.project : input.get("project") || undefined,
            environmentRef: secret ? secret.metadata.environment : input.get("environment") || undefined,
            baseGeneration: secret?.metadata.generation ?? 0,
          }, ...options,
        });
      }}>
      <SecretFields orgId={orgId} existing={secret} />
    </PlanDialog>
  );
}

function BindSecret({ orgId, secret }: Props) {
  const ko = useI18n().locale === "ko";
  const version = versionOf(secret);
  if (!version || version < 1 || secret.status.phase !== "Ready" ||
    (secret.status.purpose && secret.status.purpose !== "runtime")) return null;
  return (
    <PlanDialog title={ko ? "서비스 연결" : "Bind to service"} icon={Link2}
      target={secret.metadata.uid + ":" + version + ":" + secret.metadata.generation}
      description={<>{secret.spec.key} · v{version} — {ko ? "실행용 시크릿의 이 버전을 고정합니다. 적용 후 새 리비전을 배포하세요." :
        "Pin this runtime secret version. Deploy a new revision after applying."}</>}
      create={(client, input, options) => client.post("/api/v1/organizations/{orgId}/secret-refs/{secretRefId}/bind/plan", {
        path: { orgId, secretRefId: secret.metadata.uid },
        body: {
          applicationRef: input.get("application"), service: input.get("service"), key: input.get("key"),
          baseGeneration: input.number("generation"), version, delivery: input.get("delivery") === "compat" ? "compat" : "file",
        }, ...options,
      })}>
      <ApplicationFields orgId={orgId} projectId={secret.metadata.project} environmentId={secret.metadata.environment}>
        {(app) => <>
          <input name="generation" type="hidden" value={app.metadata.generation} />
          <SelectField name="service" required label={ko ? "서비스" : "Service"} defaultValue="">
            <option value="">{ko ? "서비스 선택" : "Select service"}</option>
            {Object.keys(app.spec.services).sort().map((name) => <option key={name} value={name}>{name}</option>)}
          </SelectField>
        </>}
      </ApplicationFields>
      <TextField name="key" label={ko ? "서비스 환경 변수 이름" : "Service variable name"} defaultValue={secret.spec.key}
        required pattern={keyPattern} maxLength={64} spellCheck={false} />
      <SelectField name="delivery" label={ko ? "전달 방식" : "Delivery"} defaultValue="file">
        <option value="file">{ko ? "파일" : "File"}</option>
        <option value="compat">{ko ? "환경 변수 호환 모드" : "Environment compatibility"}</option>
      </SelectField>
    </PlanDialog>
  );
}

export function SecretActions({ orgId, secret }: Props) {
  const ko = useI18n().locale === "ko";
  const { uid, org, project, environment, generation } = secret.metadata;
  if (secret.status.platformGenerated || !validId(uid) || org !== orgId || generation < 1 || (project !== undefined && !validId(project)) ||
    (environment !== undefined && (!validId(project) || !validId(environment))) || secret.status.phase === "Decommissioned") return null;
  return (
    <div className="flex flex-wrap gap-2">
      {secret.status.needsReview ? null : <>
        <SetSecret orgId={orgId} secret={secret} />
        <BindSecret orgId={orgId} secret={secret} />
      </>}
      <PlanDialog title={ko ? "전체 버전 회수" : "Revoke all versions"} icon={ShieldOff} destructive target={uid + ":" + generation}
        description={<>{secret.spec.key} · {uid} — {ko ? "이미 전달한 값은 실행 중인 컨테이너에 남습니다. 연결된 서비스를 먼저 확인하세요." :
          "Running containers retain delivered values. Check dependent services first."}</>}
        create={(client, _, options) => client.post("/api/v1/organizations/{orgId}/secret-refs/{secretRefId}/revoke/plan", {
          path: { orgId, secretRefId: uid }, body: { baseGeneration: generation }, ...options,
        })} />
    </div>
  );
}
