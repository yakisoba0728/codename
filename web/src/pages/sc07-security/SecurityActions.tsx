import { Ban, Bot, CheckCircle2 } from "lucide-react";
import { useState, type ReactNode } from "react";
import { actionDigest, assertResponse, proveAction, validId, writesLocked } from "@/api/changes";
import type { Organization, TokenMetadata } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import { CheckField } from "@/components/ActionFields";
import { Ident } from "@/components/Ident";
import { ImeSafeForm } from "@/components/ImeSafeForm";
import { ActionFactorField, PasskeyProblem } from "@/components/ActionFactorField";
import { passkeyFactor, validFactor, type ActionFactor } from "@/api/passkeys";
import { Section } from "@/components/Section";
import { Button } from "@/components/ui/button";
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { useSubmission, type WriteOptions } from "@/hooks/usePlanAction";
import { useI18n } from "@/i18n/I18nProvider";

interface Action {
  title: string;
  description: ReactNode;
  confirmation: string;
  mfa: boolean;
  identity: string;
  request: (totp: ActionFactor, options: WriteOptions) => Promise<void>;
  reload: () => void;
}

// These three endpoints take effect immediately and do not create change plans.
function SecurityDialog(props: Action) {
  const [open, setOpen] = useState(false);
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button size="sm" type="button" variant="outline"><Ban aria-hidden />{props.title}</Button>
      </DialogTrigger>
      {open ? <SecurityForm {...props} close={() => setOpen(false)} /> : null}
    </Dialog>
  );
}

function SecurityForm({ title, description, confirmation, mfa, identity, request, close, reload }: Action & { close: () => void }) {
  const ko = useI18n().locale === "ko";
  const [confirmed, setConfirmed] = useState(false);
  const [code, setCode] = useState<ActionFactor>("");
  const action = useSubmission<void>(() => { close(); reload(); });
  const enabled = confirmed && (!mfa || validFactor(code)) && !action.pending;
  return (
    <DialogContent className="max-h-[90dvh] overflow-y-auto">
      <DialogHeader>
        <DialogTitle>{title}</DialogTitle>
        <DialogDescription asChild><div>{description}</div></DialogDescription>
      </DialogHeader>
      <ImeSafeForm aria-label={title} aria-busy={action.pending} className="grid gap-4" onSubmit={(event) => {
        event.preventDefault();
        if (!enabled) return;
        if (code !== passkeyFactor) setCode("");
        void action.submit(identity, (options) => request(code, options));
      }}>
        <fieldset className="grid min-w-0 gap-4" disabled={action.pending}>
          <CheckField required label={confirmation} checked={confirmed} onChange={(event) => setConfirmed(event.target.checked)} />
          {mfa && <ActionFactorField value={code} onChange={setCode} />}
          {action.error ? <PasskeyProblem error={action.error} alternative={code === passkeyFactor} /> : null}
        </fieldset>
        <DialogFooter>
          <DialogClose asChild><Button type="button" variant="outline">{ko ? "닫기" : "Close"}</Button></DialogClose>
          <Button type="submit" variant="destructive" disabled={!enabled}>{action.pending ? (ko ? "처리 중…" : "Submitting…") : title}</Button>
        </DialogFooter>
      </ImeSafeForm>
    </DialogContent>
  );
}

export function RevokeToken({ org, token, reload }: { org: string; token: TokenMetadata; reload: () => void }) {
  const { client, access } = useAppContext();
  const ko = useI18n().locale === "ko";
  const tokenId = token.uid;
  // Token revocation is explicitly available during the upgrade write hold.
  if (!validId(org) || !validId(tokenId) || token.revokedAt || !(Date.parse(token.expiresAt) > Date.now()) ||
    access.restoreLocked || access.writeLockReason === "restore" || access.writeLockReason === "cp-history-regressed") return null;
  const identity = org + "/" + tokenId;
  return (
    <SecurityDialog key={identity} identity={identity} title={ko ? "토큰 폐기" : "Revoke token"} reload={reload} mfa
      description={<div className="grid gap-2">
        <span>{token.kind} · <Ident value={tokenId} /></span>
        <span>{ko ? "이 토큰을 사용하는 도구의 접근 권한이 즉시 사라집니다." :
          "Tools using this token will lose access immediately."}</span>
      </div>}
      confirmation={ko ? "토큰 ID와 폐기 영향을 확인했습니다." : "I checked the token ID and the impact of revoking it."}
      request={async (totp, options) => {
        const proof = await proveAction(client, {
          operation: "revokeToken", orgRef: org, targetRef: tokenId, requestDigest: await actionDigest({}),
        }, totp, options.signal);
        const result = await client.post("/api/v1/organizations/{orgId}/tokens/{tokenId}/revoke", {
          path: { orgId: org, tokenId }, body: {}, ...options, headers: { ...options.headers, "Codename-Step-Up": proof },
        });
        assertResponse(result.uid === tokenId && result.kind === token.kind && !!result.revokedAt &&
          Number.isFinite(Date.parse(result.revokedAt)));
      }} />
  );
}

export function OrganizationAI({ org, organization, reload }: { org: string; organization: Organization; reload: () => void }) {
  const { client, access } = useAppContext();
  const ko = useI18n().locale === "ko";
  const policy = organization.status.aiWrites;
  if (organization.kind !== "Organization" || !validId(org) || organization.metadata.uid !== org || !policy ||
      !Number.isSafeInteger(policy.policyGeneration) || policy.policyGeneration < 1 || typeof policy.disabled !== "boolean") return null;
  const enable = policy.disabled;
  const body = { baseGeneration: policy.policyGeneration };
  const identity = [org, enable, body.baseGeneration].join("/");
  const title = enable ? (ko ? "AI 쓰기 재개" : "Enable AI writes") : (ko ? "AI 쓰기 중지" : "Stop AI writes");
  const effect = enable ? (ko ? "토큰과 환경별 정책이 허용한 범위 안에서 새 AI 변경을 허용합니다. 기존에 닫힌 계획은 다시 열리지 않습니다." :
    "Allow new AI changes within token and environment policies. Closed plans stay closed.") :
    (ko ? "조직의 AI 쓰기를 즉시 차단하고 대기 중인 AI 변경 계획을 닫습니다." :
      "Block AI writes across this organization immediately and close pending AI change plans.");
  return (
    <Section title={ko ? "조직 AI 쓰기" : "Organization AI writes"} icon={Bot}>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex min-w-0 flex-wrap items-center gap-2 text-sm">
          {enable ? <Ban className="size-4" aria-hidden /> : <CheckCircle2 className="size-4" aria-hidden />}
          <strong>{enable ? (ko ? "중지됨" : "Disabled") : (ko ? "허용됨" : "Enabled")}</strong>
          <span className="break-all">{organization.metadata.name} · g{body.baseGeneration}</span>
        </div>
        {writesLocked(access) ? null : (
          <SecurityDialog key={identity} identity={identity} title={title} reload={reload} mfa={enable}
            description={<>{organization.metadata.name} · {effect}</>}
            confirmation={ko ? "조직 전체에 즉시 적용합니다." : "Apply immediately across the organization."}
            request={async (totp, options) => {
              const path = { orgId: org };
              // The emergency switch deliberately does not bump policyGeneration.
              // Recheck this exact representation before lifting the hold.
              if (enable) {
                const current = await client.get("/api/v1/organizations/{orgId}", { path, signal: options.signal });
                assertResponse(current.metadata.uid === org && current.metadata.resourceVersion === organization.metadata.resourceVersion &&
                  current.status.aiWrites?.disabled === true && current.status.aiWrites.policyGeneration === body.baseGeneration);
                options.signal.throwIfAborted();
              }
              const result = enable
                ? await client.post("/api/v1/organizations/{orgId}/ai/enable", {
                  path, body, ...options, headers: { ...options.headers, "Codename-Step-Up": await proveAction(client, {
                    operation: "enableAI", orgRef: org, targetRef: org, requestDigest: await actionDigest(body),
                  }, totp, options.signal) },
                })
                : await client.post("/api/v1/organizations/{orgId}/ai/disable", { path, body, ...options });
              assertResponse(result.disabled === !enable && Number.isSafeInteger(result.policyGeneration) &&
                result.policyGeneration === body.baseGeneration);
            }} />
        )}
      </div>
    </Section>
  );
}
