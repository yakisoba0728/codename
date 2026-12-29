import { Download, FileJson, Upload } from "lucide-react";
import { useState } from "react";
import { assertResponse } from "@/api/changes";
import type { Schemas } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import { CheckField, TextField } from "@/components/ActionFields";
import { PlanDialog } from "@/components/PlanDialog";
import { ProblemCard } from "@/components/ProblemCard";
import type { EnvPath } from "@/components/ResourceFields";
import { Button } from "@/components/ui/button";
import { useSubmission } from "@/hooks/usePlanAction";
import { useI18n } from "@/i18n/I18nProvider";
import { JsonDownload } from "@/router/Link";
import { ComposeImport } from "./ComposeImport";
import { bundleForImport, compareDeclarations, maxSpecBytes, parseDeclarations, type Comparison } from "./declarations";

type Scope = { path: EnvPath };
type Ready = Extract<Comparison, { state: "ready" }>;

function BundleDownload({ path }: Scope) {
  const { client } = useAppContext();
  const ko = useI18n().locale === "ko";
  const [bundle, setBundle] = useState<Schemas["Bundle"]>();
  const action = useSubmission(setBundle);
  return (
    <div className="grid justify-items-start gap-2">
      <div className="flex flex-wrap items-center gap-3">
        <Button size="sm" variant="outline" type="button" disabled={action.pending} onClick={() => {
          setBundle(undefined);
          void action.submit(path.environmentId, async ({ signal }) => {
            const result = await client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/spec/export",
              { path, signal });
            assertResponse(Boolean(parseDeclarations(JSON.stringify(result))?.requiredSecretKeys));
            return result;
          });
        }}><Download />{ko ? "현재 설정 내보내기" : "Export current configuration"}</Button>
        {bundle ? (
          <JsonDownload data={bundle} name={"environment-" + path.environmentId}>
            {ko ? "JSON 저장" : "Save JSON"} · {bundle.documents.length + (bundle.previewGroups?.length ?? 0)}{ko ? "개 선언" : " declarations"}
          </JsonDownload>
        ) : null}
      </div>
      {action.error ? <ProblemCard headingLevel={3} error={action.error} /> : null}
    </div>
  );
}

function Differences({ path, result: { file, difference } }: Scope & { result: Ready }) {
  const ko = useI18n().locale === "ko";
  const { diff, baseGenerations } = difference;
  const { documents, requiredSecretKeys } = file;
  if (!diff.length) return <p role="status">{ko ? "현재 설정과 일치합니다." : "Configuration is up to date."}</p>;
  return (
    <div className="grid min-w-0 justify-items-start gap-3">
      <p role="status" className="font-medium">{ko ? `선언 ${documents.length}개 중 ${diff.length}개 변경 예정` :
        `${diff.length} of ${documents.length} declarations would change`}</p>
      <ul className="grid max-h-64 w-full min-w-0 gap-2 overflow-y-auto rounded-md border p-3">
        {diff.map((item) => {
          const key = item.path.slice(1);
          return (
            <li key={key} className="flex flex-wrap items-baseline gap-2">
              <span className="font-medium">{item.change === "add" ? (ko ? "추가" : "Add") : (ko ? "교체" : "Replace")}</span>
              <code className="break-all">{key}</code>
              {baseGenerations[key] ? <span className="text-muted-foreground">{ko ? "현재 세대" : "Current generation"} {baseGenerations[key]}</span> : null}
            </li>
          );
        })}
      </ul>
      {requiredSecretKeys?.length ? (
        <p className="break-all text-muted-foreground">{ko ? "필요한 시크릿 키" : "Required secret keys"} · {requiredSecretKeys.join(", ")}</p>
      ) : null}
      <PlanDialog icon={Upload} title={ko ? "가져오기 계획" : "Plan import"} target={path.environmentId}
        description={ko ? "표시된 변경으로 검토할 계획을 만듭니다. 파일에 없는 리소스는 삭제하지 않습니다." :
          "Create a plan for review. Resources omitted from the file are preserved."}
        create={(client, _, options) => requiredSecretKeys ?
          client.post("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/imports/bundle/plan",
            { path, body: { bundle: bundleForImport(documents, requiredSecretKeys), baseGenerations }, ...options }) :
          client.post("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/spec/plan",
            { path, body: { documents, baseGenerations }, ...options })}>
        <CheckField name="reviewed" required label={ko ? "대상 환경과 변경 목록을 확인했습니다." : "I reviewed the target environment and changes."} />
      </PlanDialog>
    </div>
  );
}

function CompareFile({ path }: Scope) {
  const { client } = useAppContext();
  const ko = useI18n().locale === "ko";
  const [file, setFile] = useState<File>();
  const [result, setResult] = useState<Comparison | "unreadable">();
  const action = useSubmission<Comparison | "unreadable">(setResult);
  return (
    <div className="grid min-w-0 gap-3 text-sm">
      <TextField type="file" name="declarations" label={ko ? "환경 설정 JSON" : "Configuration JSON"}
        accept=".json,application/json" disabled={action.pending} onChange={(event) => {
          action.reset();
          setResult(undefined);
          setFile(event.currentTarget.files?.[0]);
        }} hint={ko ? "최대 1 MiB, 선언 50개. 시크릿은 참조만 넣으세요. 대상별 참조를 바꾸려면 CLI를 사용하세요." :
          "Up to 1 MiB and 50 declarations. Use secret references only. Use the CLI to remap references."} />
      <Button className="justify-self-start" size="sm" variant="outline" type="button" disabled={!file || action.pending} onClick={() => {
        if (!file) return;
        setResult(undefined);
        void action.submit(path.environmentId, async ({ signal }) => {
          if (file.size > maxSpecBytes) return "unreadable";
          let parsed;
          try {
            parsed = parseDeclarations(new TextDecoder("utf-8", { fatal: true }).decode(await file.arrayBuffer()));
          } catch {
            return "unreadable";
          }
          if (!parsed) return "unreadable";
          signal.throwIfAborted();
          return compareDeclarations(client, path, parsed, signal);
        });
      }}><FileJson />{action.pending ? (ko ? "비교 중…" : "Comparing…") : (ko ? "현재 환경과 비교" : "Compare with environment")}</Button>
      {action.error ? <ProblemCard error={action.error} headingLevel={3} /> : null}
      {result === "unreadable" ? <p role="alert">{ko ? "파일 크기와 JSON 형식, 중복 키, 시크릿 참조를 확인하세요." :
        "Check the file size, JSON format, duplicate keys and secret references."}</p> :
        result?.state === "invalid" ? (
          <div role="alert">
            <p>{ko ? "다음 선언을 수정하고 다시 비교하세요." : "Correct the declarations and compare again."}</p>
            <ul>{result.issues.map(({ code, path }, index) => (
              <li key={index}><code className="break-all"><bdi>{code}</bdi> · <bdi>{path}</bdi></code></li>
            ))}</ul>
          </div>
        ) : result?.state === "stale" ? (
          <p role="alert">{ko ? "파일의 기준 세대가 현재 환경과 다릅니다. 최신 설정을 받아 다시 비교하세요." :
            "The file is based on different generations. Fetch current configuration and compare again."}</p>
        ) : result ? <Differences path={path} result={result} /> : null}
    </div>
  );
}

export function EnvironmentDeclarations({ path }: Scope) {
  const ko = useI18n().locale === "ko";
  const [open, setOpen] = useState(false);
  return (
    <details className="min-w-0 rounded-xl border bg-card" onToggle={(event) => setOpen(event.currentTarget.open)}>
      <summary className="cursor-pointer p-4 text-sm font-medium">{ko ? "환경 설정 내보내기와 가져오기" : "Export and import configuration"}</summary>
      {open ? (
        <div className="grid min-w-0 gap-4 border-t p-4">
          <p className="text-sm text-muted-foreground">{ko ?
            "앱, 배치 그룹, 경로, 볼륨 요청과 시크릿 참조를 JSON으로 저장합니다. 시크릿 값과 볼륨 데이터는 포함하지 않습니다." :
            "Save applications, placement groups, routes, volume claims and secret references as JSON. Secret values and volume contents are excluded."}</p>
          <BundleDownload path={path} />
          <ComposeImport key={path.environmentId} orgId={path.orgId} />
          <CompareFile path={path} />
        </div>
      ) : null}
    </details>
  );
}
