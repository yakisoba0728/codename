import { ChevronLeft, ChevronRight, RefreshCw } from "lucide-react";
import { Fragment, useEffect, useState, type ReactNode } from "react";
import { assertResponse, validId } from "@/api/changes";
import { ApiError, STABLE_CODE } from "@/api/errors";
import type { Organization } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import { AsyncContent } from "@/components/AsyncContent";
import { Ident } from "@/components/Ident";
import { ProblemCard } from "@/components/ProblemCard";
import { Button } from "@/components/ui/button";
import { useLiveApi } from "@/hooks/useLiveApi";
import { useSubmission, type WriteOptions } from "@/hooks/usePlanAction";
import { useI18n } from "@/i18n/I18nProvider";

export function useKorean() {
  return useI18n().locale === "ko";
}

// Do not retain a proxy's free-form error details after submitting a TOTP,
// a one-time invitation or a step-up proof.
export function usePrivateSubmission<T>(complete: (result: T) => void) {
  const action = useSubmission(complete);
  return {
    ...action,
    submit: (identity: string, request: (options: WriteOptions) => Promise<T>) =>
      action.submit(identity, async (options) => {
        try {
          return await request(options);
        } catch (cause) {
          throw new Error(cause instanceof ApiError && cause.code && STABLE_CODE.test(cause.code) ? cause.code : "");
        }
      }),
  };
}

export function PrivateFailure({ error }: { error: unknown }) {
  const ko = useKorean();
  if (!error) return null;
  const code = error instanceof Error && STABLE_CODE.test(error.message) ? error.message : "";
  return <p role="alert" className="text-sm text-destructive">
    {code && <code>{code} </code>}
    {code === "E-AUTH-005" ? (ko ? "이미 발급했습니다. 코드를 잃어버렸다면 초대 기록에서 취소한 뒤 다시 발급하세요." :
      "Already issued. If you lost the code, cancel the pending invitation before issuing another.") :
      (ko ? "현재 상태와 입력을 확인하고 새 인증 번호로 다시 시도하세요." :
        "Check the current state and your input, then retry with a fresh authenticator code.")}
  </p>;
}

export function IdLine({ label, value }: { label: string; value: string }) {
  return <div className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-1 text-xs text-muted-foreground">
    <span>{label}</span><Ident value={value} className="max-w-full break-all text-foreground" />
  </div>;
}

export function Reload({ onClick }: { onClick: () => void }) {
  const ko = useKorean();
  return <Button type="button" variant="outline" size="sm" onClick={onClick}>
    <RefreshCw aria-hidden />{ko ? "새로고침" : "Refresh"}
  </Button>;
}

// The shell's list can be incomplete or stale. Do not authorize from it or
// retain the last successful organization if a recheck loses the role.
export function CurrentRole({ orgId, role, children }: {
  orgId: string; role: "admin" | "member"; children: (org: Organization) => ReactNode;
}) {
  const { client, session } = useAppContext();
  const ko = useKorean();
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    const update = () => { if (!document.hidden) setRevision((n) => n + 1); };
    const timer = window.setInterval(update, 30_000);
    window.addEventListener("focus", update);
    window.addEventListener("pageshow", update);
    document.addEventListener("visibilitychange", update);
    return () => {
      window.clearInterval(timer);
      window.removeEventListener("focus", update);
      window.removeEventListener("pageshow", update);
      document.removeEventListener("visibilitychange", update);
    };
  }, []);
  const state = useLiveApi(async (signal) => {
    try {
      assertResponse(validId(orgId) && validId(session.subjectRef));
      const org = await client.get("/api/v1/organizations/{orgId}", { path: { orgId }, signal });
      assertResponse(org?.kind === "Organization" && org.metadata?.uid === orgId);
      return { ok: true, org } as const;
    } catch (error) {
      return { ok: false, error } as const;
    }
  }, [client, session.subjectRef, orgId, role], revision);

  return <AsyncContent state={state}>{(result) => {
    if (!result.ok) return <ProblemCard error={result.error} onRetry={state.reload} />;
    const { org } = result;
    const grant = org.status?.readProjectRef;
    if (org.status?.membershipRole !== role || (role === "member" ? !validId(grant) : grant !== undefined)) {
      return <div className="flex flex-wrap items-center gap-3 text-sm" role="status">
        {ko ? "이 조직의 현재 권한으로는 이 화면을 열 수 없습니다." : "Your current access does not allow this view."}
        <Reload onClick={state.reload} />
      </div>;
    }
    return <Fragment key={[session.subjectRef, orgId, role, grant].join("/")}>{children(org)}</Fragment>;
  }}</AsyncContent>;
}

export function usePager() {
  const [pages, setPages] = useState<string[]>([]);
  const cursor = pages.at(-1);
  return {
    query: { pageSize: 25, ...(cursor ? { pageToken: cursor } : {}) },
    cursor,
    reset: () => setPages([]),
    prev: () => setPages((old) => old.slice(0, -1)),
    next: (token: string) => setPages((old) => old.includes(token) ? old : [...old, token]),
    page: pages.length + 1,
  };
}

export function Pager({ pager, next, label, onMove }: {
  pager: ReturnType<typeof usePager>; next: string | undefined; label: string; onMove?: () => void;
}) {
  const ko = useKorean();
  if (!pager.cursor && !next) return null;
  return <nav aria-label={label} className="flex flex-wrap items-center justify-end gap-2 pt-2 text-sm">
    <Button type="button" size="sm" variant="outline" disabled={!pager.cursor}
      onClick={() => { onMove?.(); pager.prev(); }}><ChevronLeft aria-hidden />{ko ? "이전" : "Previous"}</Button>
    <span aria-current="page">{ko ? pager.page + "쪽" : "Page " + pager.page}</span>
    <Button type="button" size="sm" variant="outline" disabled={!next || next === pager.cursor}
      onClick={() => { if (next) { onMove?.(); pager.next(next); } }}>{ko ? "다음" : "Next"}<ChevronRight aria-hidden /></Button>
  </nav>;
}
