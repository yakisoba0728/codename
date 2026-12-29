import { validId } from "@/api/changes";
import type { Application } from "@/api/types";
import { CopyButton } from "@/components/CopyButton";
import { PhaseBadge, ToneBadge } from "@/components/PhaseBadge";
import { TextLink } from "@/components/TextLink";
import { useI18n } from "@/i18n/I18nProvider";

export function GitDeployment({ app }: { app: Application }) {
  const ko = useI18n().locale === "ko";
  if (!validId(app.spec.source?.git?.sourceRef)) return null;
  const state = app.status.gitTrigger;
  if (!state) {
    return <span className="text-xs font-normal text-muted-foreground">{ko ?
      "현재 승인 브랜치의 최신 커밋에 연결된 자동 배포 기록이 없습니다." :
      "No automatic deployment is recorded for the latest approved branch head."}</span>;
  }
  const { headSha, deferred, operationRef, phase } = state;
  if (!/^[0-9a-f]{40}([0-9a-f]{24})?$/.test(headSha) || typeof deferred !== "boolean" ||
    (deferred ? operationRef !== undefined || phase !== undefined : !validId(operationRef) || !phase)) {
    return <span className="text-xs font-normal text-muted-foreground">{ko ? "자동 배포 상태를 확인할 수 없습니다." :
      "Automatic deployment status is unavailable."}</span>;
  }
  return (
    <span className="mt-1 grid min-w-0 gap-1 text-xs font-normal">
      <span className="flex flex-wrap items-center gap-2">
        <span>{ko ? "Git 자동 배포" : "Git auto-deploy"}</span>
        {deferred ? (
          <ToneBadge tone="warn">{ko ? "선행 작업 대기" : "Waiting for prior operation"}</ToneBadge>
        ) : phase && operationRef ? (
          <>
            <PhaseBadge phase={phase} />
            <TextLink to={{ name: "operation", params: { operation: operationRef } }}>{ko ? "배포 작업 열기" : "Open deployment"}</TextLink>
          </>
        ) : null}
      </span>
      <span className="flex min-w-0 flex-wrap items-center gap-1">
        <code className="break-all font-mono">{headSha}</code>
        <CopyButton text={headSha} label={ko ? "커밋 SHA 복사" : "Copy commit SHA"} />
      </span>
      {deferred ? <span className="text-muted-foreground">{ko ?
        "선행 작업이 끝나면 최신 커밋으로 배포합니다. 새 커밋이 들어오면 대기 중인 커밋이 바뀔 수 있습니다." :
        "The latest head is used after the prior operation finishes. A new commit can replace the waiting commit."}</span> : null}
    </span>
  );
}
