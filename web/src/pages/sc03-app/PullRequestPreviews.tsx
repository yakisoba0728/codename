import { useState } from "react";
import { GitPullRequest } from "lucide-react";
import type { Application, Schemas } from "@/api/types";
import { CheckField, TextField } from "@/components/ActionFields";
import { TextLink } from "@/components/TextLink";
import { ToneBadge, PhaseBadge } from "@/components/PhaseBadge";
import { PlanDialog, type Fields } from "@/components/PlanDialog";
import { ResourceField } from "@/components/ResourceFields";
import { Section, SectionNote } from "@/components/Section";
import { Time } from "@/components/Time";
import { useI18n } from "@/i18n/I18nProvider";
import { selectableGroup } from "../sc02-projects/launch";
import type { AppScope } from "./app";
import { applicationIssue } from "./plan";
import { PreviewAccessActions } from "./PreviewAccessActions";
import { previewPlan, supportsPreviews, validPreviewKeys } from "./previews";

type Props = { app: Application; scope: AppScope };

const reasons = {
  closed: ["PR 종료", "PR closed"], fork: ["포크", "Fork"], "base-branch": ["대상 브랜치 변경", "Base branch changed"],
  expired: ["기한 만료", "Expired"], disabled: ["접수 중지", "Intake paused"],
} as const;

export function PullRequestPreviews({ app, scope }: Props) {
  const { locale, formatNumber } = useI18n();
  const ko = locale === "ko";
  const group = app.status.previewGroup;
  if ((!app.spec.source?.git?.sourceRef && !group) || applicationIssue(app, scope)) return null;
  const enabled = group?.spec.enabled;
  const eligible = supportsPreviews(app);
  const active = group?.candidates.filter((c) => c.phase === "active").length ?? 0;
  return (
    <Section icon={GitPullRequest} title={ko ? "PR 미리보기" : "PR previews"}
      aside={<ToneBadge tone={enabled ? "progress" : "neutral"}>{enabled ? (ko ? "접수 중" : "Accepting PRs") :
        group ? (ko ? "일시 중지" : "Paused") : (ko ? "설정 전" : "Not configured")}</ToneBadge>}
      description={ko ? "같은 GitHub 저장소의 승인 브랜치로 향하는 PR만 다시 확인합니다." :
        "Only PRs from the same GitHub repository into the approved branch are considered."}>
      <div className="flex flex-wrap items-center gap-2">
        {group ? <span className="mr-auto text-sm tabular-nums">{ko ?
          `활성 후보 ${formatNumber(active)} / ${formatNumber(group.spec.maxActive)}개 · 유지 시간 ${formatNumber(group.spec.ttlSeconds / 3600)}시간` :
          `${formatNumber(active)} / ${formatNumber(group.spec.maxActive)} active candidates · ${formatNumber(group.spec.ttlSeconds / 3600)} hours`}</span> : null}
        {enabled ? <ToneBadge tone="neutral">{group?.spec.autoDeploy ?
          (ko ? "자동 배포" : "Auto-deploy") : (ko ? "후보만 수집" : "Intake only")}</ToneBadge> : null}
        {eligible ? <PreviewDialog app={app} scope={scope} /> : null}
        {enabled ? <PreviewDialog app={app} scope={scope} pause /> : null}
      </div>
      {!eligible && <SectionNote>{ko ?
        "별도 배치 그룹과 GitHub Dockerfile 앱이 필요합니다. HTTP 포트 하나인 복제형 웹 서비스 하나만 지원하며 볼륨과 빌드 시크릿은 제외됩니다." :
        "Use a GitHub Dockerfile app with one replicated web service, a single HTTP port, no volumes or build secrets, and a separate placement group."}</SectionNote>}
      {group ? (
        <div className="mt-3 grid gap-2">
          {group.spec.runtimeKeys?.length ? <SectionNote>
            {ko ? "미리보기 전용 파일 키" : "Preview file keys"} · <code className="break-all">{group.spec.runtimeKeys.join(", ")}</code>
          </SectionNote> : null}
          <SectionNote>{ko ? "활성은 배포 후보 상태입니다. 정리 대기 중인 PR은 계속 표시하며 그 밖의 종료 기록은 PR 번호가 큰 순서로 5건까지 표시합니다." :
            "Active PRs are deployment candidates. PRs awaiting cleanup stay visible alongside up to five other closed PRs by descending number."}</SectionNote>
          {group.candidates.length ? <ul className="divide-y">
            {group.candidates.map((row) => <Candidate key={row.number} row={row} scope={scope}
              accessGroup={enabled && group.spec.autoDeploy ? group.uid : undefined} />)}
          </ul> : <p className="text-sm text-muted-foreground">{ko ? "아직 확인된 PR이 없습니다." : "No verified PRs yet."}</p>}
        </div>
      ) : null}
    </Section>
  );
}

function Candidate({ row, scope, accessGroup }: { row: Schemas["PreviewCandidate"]; scope: AppScope; accessGroup?: string }) {
  const ko = useI18n().locale === "ko";
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-2 py-2 text-sm">
      <strong className="tabular-nums">#{row.number}</strong>
      <ToneBadge tone={row.phase === "active" ? "progress" : "neutral"}>
        {row.phase === "active" ? (ko ? "활성 후보" : "Candidate") : (ko ? "종료" : "Retired")}
      </ToneBadge>
      <span className="text-muted-foreground">{ko ? `${row.generation}세대` : `Generation ${row.generation}`}</span>
      {row.headSha && /^[0-9a-f]{40}([0-9a-f]{24})?$/.test(row.headSha) ? <code>{row.headSha.slice(0, 12)}</code> : null}
      {row.operationRef && row.operationPhase ? (
        <TextLink to={{ name: "operation", params: { operation: row.operationRef } }}>
          <PhaseBadge phase={row.operationPhase} /> {ko ? "배포 작업" : "Deployment"}
        </TextLink>
      ) : null}
      {row.phase === "active" && row.failure ? <ToneBadge tone="warn">{({
        configuration: ko ? "설정 확인 필요" : "Check configuration",
        capacity: ko ? "빌더 또는 실행 용량 확인" : "Check builder or runtime capacity",
        blocked: ko ? "권한 또는 변경 충돌" : "Permission or change conflict",
        unavailable: ko ? "잠시 후 재시도" : "Retry pending",
      })[row.failure]}</ToneBadge> : null}
      <Cleanup row={row} />
      {accessGroup && !row.retirementGeneration && (
        <PreviewAccessActions scope={scope} groupId={accessGroup} candidate={row} />
      )}
      {row.reason ? <span>{reasons[row.reason]?.[ko ? 0 : 1]}</span> : null}
      {row.expiresAt ? <span className="ml-auto text-xs text-muted-foreground">{ko ? "만료 " : "Expires "}<Time value={row.expiresAt} /></span> : null}
    </li>
  );
}

function Cleanup({ row }: { row: Schemas["PreviewCandidate"] }) {
  const ko = useI18n().locale === "ko";
  if (row.retiredAt) return <span>{ko ? "정리 완료 " : "Cleanup completed "}<Time value={row.retiredAt} /></span>;
  const generation = row.retirementGeneration;
  if (!generation) return null;
  const waiting = row.phase === "active" && generation < row.generation;
  const held = row.retirementOperationPhase === "Held" || row.retirementBlockerPhase === "Held";
  const blocked = held || Boolean(row.retirementBlockerRef);
  return (
    <div className="flex flex-wrap items-center gap-2">
      {blocked ? <ToneBadge tone="warn">{ko ? `${generation}세대 정리 보류` : `Generation ${generation} cleanup blocked`}</ToneBadge> :
        <span className="text-muted-foreground">{waiting
        ? ko ? `${generation}세대 정리 후 배포` : `Waiting for generation ${generation} cleanup`
        : ko ? "정리 중" : "Cleaning up"}</span>}
      {row.retirementBlockerRef && row.retirementBlockerRef !== row.operationRef && (
        <TextLink to={{ name: "operation", params: { operation: row.retirementBlockerRef } }}>
          {ko ? "이전 배포 작업" : "Previous deployment"}
        </TextLink>
      )}
      {row.retirementOperationRef && row.retirementOperationPhase ? (
        <TextLink to={{ name: "operation", params: { operation: row.retirementOperationRef } }}>
          <PhaseBadge phase={row.retirementOperationPhase} /> {ko ? "정리 작업" : "Cleanup operation"}
        </TextLink>
      ) : null}
      {row.retirementFailure ? <ToneBadge tone="warn">{({
        capacity: ko ? "실행 용량 확인" : "Check runtime capacity",
        blocked: ko ? "정리 권한 또는 변경 충돌 확인" : "Check permissions or conflicting changes",
        unavailable: ko ? "정리 재시도 대기" : "Cleanup retry pending",
      })[row.retirementFailure]}</ToneBadge> : null}
      {blocked && <span className="basis-full text-xs text-muted-foreground">{held
        ? ko ? "보류된 작업에서 실행 결과와 복구 방법을 확인하세요. 정리가 끝날 때까지 용량을 사용합니다."
          : "Check the held operation for the outcome and recovery options. Capacity remains reserved until cleanup completes."
        : ko ? "정상 판정을 받지 못한 배포에 할당이 남아 있습니다. 배포 작업과 서버 상태를 확인하세요."
          : "The deployment still has an allocation without a healthy revision. Check the deployment and the host."}</span>}
    </div>
  );
}

function PreviewDialog({ app, scope, pause = false }: Props & { pause?: boolean }) {
  const ko = useI18n().locale === "ko";
  const group = app.status.previewGroup;
  const settings = group?.spec;
  const path = { orgId: scope.org, projectId: scope.project, environmentId: scope.env };
  const keys = (input: Fields) => settings?.enabled ? settings.runtimeKeys ?? [] :
    input.get("runtimeKeys").split(/[\s,]+/).filter(Boolean);
  const makePlan = (input: Fields) => previewPlan(app, scope, pause ? "pause" : {
    runtimeKeys: keys(input),
    autoDeploy: settings?.enabled ? Boolean(settings.autoDeploy) : input.checked("autoDeploy"),
    ttlSeconds: Math.round(input.number("hours") * 3600), maxActive: input.number("limit"),
    placementGroupRef: settings?.enabled ? settings.placementGroupRef : input.get("placement"),
    variablesEnvironmentRef: settings?.enabled ? settings.variablesEnvironmentRef : input.get("variables"),
  });
  const title = pause ? (ko ? "접수 중지 및 정리" : "Pause and retire") : settings?.enabled ?
    (ko ? "한도 변경" : "Edit limits") : group ? (ko ? "접수 재개" : "Resume intake") : (ko ? "미리보기 설정" : "Configure previews");
  return (
    <PlanDialog title={title} destructive={pause} target={[scope.app, app.metadata.generation, group?.uid, group?.generation, pause].join("/")}
      description={pause ? (ko ? "새 PR 접수를 중지하고 모든 활성 후보의 정리 작업을 예약합니다. 재개한 후에는 새 GitHub 확인이 필요합니다." :
        "Stop new PRs and queue cleanup for every active candidate. Resuming requires a fresh GitHub observation.") :
        (ko ? "한도 변경은 새 후보부터 적용됩니다. 운영 앱과 별도인 Docker 그룹과 같은 프로젝트의 전용 변수 환경을 사용합니다." :
          "Changes apply to new candidates. Use a separate Docker group and a dedicated variables environment in this project.")}
      validate={(input) => !pause && !validPreviewKeys(keys(input)) ? (ko ?
        "키 이름을 확인하세요. 중복, 값 입력, KEY와 KEY_FILE 조합은 허용되지 않습니다." :
        "Enter unique key names only. Do not combine KEY and KEY_FILE.") : makePlan(input) ? undefined : ko ? "변경한 값과 활성 후보 수, 선택한 환경을 확인하세요." :
        "Check that values changed, the limit covers active candidates and the environment is separate."}
      create={(client, input, options) => {
        const body = makePlan(input);
        if (!body) throw new Error("Invalid preview settings");
        return client.post("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/spec/plan", { path, body, ...options });
      }}>
      {!pause && <>
        {!settings?.enabled ? <>
          <ResourceField name="placement" label={ko ? "미리보기용 Docker 배치 그룹" : "Preview Docker placement group"}
            scope={scope.app} initial={settings?.placementGroupRef}
            load={(client, pageToken, signal) => client.get("/api/v1/organizations/{orgId}/placement-groups",
              { path: { orgId: scope.org }, query: { pageSize: 100, pageToken }, signal })}
            accepts={(g) => g.kind === "PlacementGroup" && g.metadata.org === scope.org && g.spec.runtime === "docker" &&
              selectableGroup(g) && !app.spec.placements.some((p) => p.groupRef === g.metadata.uid)} />
          <ResourceField name="variables" label={ko ? "미리보기 전용 변수 환경" : "Preview variables environment"}
            scope={scope.project} initial={settings?.variablesEnvironmentRef}
            load={(client, pageToken, signal) => client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments",
              { path: { orgId: scope.org, projectId: scope.project }, query: { pageSize: 100, pageToken }, signal })}
            accepts={(e) => e.kind === "Environment" && e.metadata.org === scope.org && e.metadata.project === scope.project &&
              e.metadata.uid !== scope.env && !e.metadata.name.startsWith("preview-pr-") && e.status.phase !== "Decommissioned"} />
          <PreviewInputs initial={settings?.runtimeKeys} />
        </> : null}
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <TextField name="hours" label={ko ? "유지 시간 (시간)" : "Lifetime (hours)"} required type="number" min={1} max={720}
            step="any" defaultValue={(settings?.ttlSeconds ?? 259200) / 3600} />
          <TextField name="limit" label={ko ? "동시 활성 후보 수" : "Active candidate limit"} required type="number"
            min={Math.max(1, group?.candidates.filter((c) => c.phase === "active").length ?? 0)} max={100} step={1} defaultValue={settings?.maxActive ?? 5} />
        </div>
      </>}
    </PlanDialog>
  );
}

function PreviewInputs({ initial }: { initial?: string[] }) {
  const ko = useI18n().locale === "ko";
  const [deploy, setDeploy] = useState(false);
  return (
    <>
      <CheckField name="autoDeploy" checked={deploy} onChange={(event) => setDeploy(event.currentTarget.checked)}
        label={ko ? "이후 PR 커밋을 별도 보호 환경에서 자동으로 빌드하고 배포합니다. 운영 앱의 변수와 빌드 인자는 복사하지 않습니다." :
          "Automatically build and deploy new PR commits in isolated environments. Production variables and build arguments are excluded."} />
      {deploy ? <TextField name="runtimeKeys" label={ko ? "전용 런타임 시크릿 키 (선택)" : "Dedicated runtime secret keys (optional)"}
        autoComplete="off" spellCheck={false} maxLength={4224} defaultValue={initial?.join(", ")} placeholder="PR_API_KEY, TEST_TOKEN"
        hint={ko ? "PR 코드가 읽어도 되는 전용 키 이름만 쉼표로 구분해 최대 64개까지 입력하세요. 값은 입력하지 마세요. 앱은 KEY_FILE 경로에서 읽으며 빌드에는 전달되지 않습니다." :
          "Enter up to 64 comma-separated names that PR code may read. Never paste values. The app reads each file via KEY_FILE. Builds receive none."} /> : null}
    </>
  );
}
