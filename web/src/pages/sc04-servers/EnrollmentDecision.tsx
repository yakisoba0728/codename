import { useState } from "react";
import type { ApiClient } from "@/api/client";
import { assertResponse, proveAction, validId, writesLocked } from "@/api/changes";
import type { Schemas } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import { TextField } from "@/components/ActionFields";
import { ImeSafeForm } from "@/components/ImeSafeForm";
import { ActionFactorField, PasskeyProblem } from "@/components/ActionFactorField";
import { passkeyFactor, validFactor, type ActionFactor } from "@/api/passkeys";
import { Button } from "@/components/ui/button";
import { useExpiryClock } from "@/hooks/useExpiryClock";
import { useSubmission, type WriteOptions } from "@/hooks/usePlanAction";
import { useI18n } from "@/i18n/I18nProvider";

type Enrollment = Schemas["EnrollmentStatus"];

function pending(request: Enrollment, now: number) {
  return request?.phase === "Pending" && !request.identityQuarantine && request.generation > 0 &&
    validId(request.uid) && validId(request.targetRef?.uid) && Date.parse(request.expiresAt) > now &&
    /^sha256:(?!0{64}$)[a-f0-9]{64}$/.test(request.fingerprint);
}

// Match trust.EnrollmentApprovalDigest. The last sixteen bytes identify no
// quarantine incident. Quarantined and returning agents use the host workflow.
export async function enrollmentDigest(orgId: string, request: Enrollment) {
  assertResponse(validId(orgId) && pending(request, Date.now()));
  const prefix = new TextEncoder().encode("codename/approveEnrollment/v1\u0000");
  const bytes = new Uint8Array(prefix.length + 16 + 16 + 32 + 16);
  bytes.set(prefix);
  const hex = (request.uid + orgId).replaceAll("-", "") + request.fingerprint.slice(7);
  for (let i = 0; i < hex.length; i += 2) bytes[prefix.length + i / 2] = Number.parseInt(hex.slice(i, i + 2), 16);
  const hash = await crypto.subtle.digest("SHA-256", bytes);
  return "sha256:" + Array.from(new Uint8Array(hash), (n) => n.toString(16).padStart(2, "0")).join("");
}

export async function approveEnrollment(client: ApiClient, orgId: string, request: Enrollment, fingerprint: string, totp: ActionFactor, options: WriteOptions) {
  const { signal } = options;
  const path = { orgId, enrollmentId: request.uid };
  const same = (value: Enrollment) => value?.uid === request.uid && value.fingerprint === fingerprint &&
    value.targetRef?.uid === request.targetRef.uid && value.targetRef.kind === request.targetRef.kind && !value.identityQuarantine;
  assertResponse(validId(orgId) && pending(request, Date.now()) && fingerprint === request.fingerprint);
  const current = await client.get("/api/v1/organizations/{orgId}/enrollments/{enrollmentId}", { path, signal });
  assertResponse(same(current) && pending(current, Date.now()) && current.generation === request.generation);
  const proof = await proveAction(client, {
    operation: "approveEnrollment", orgRef: orgId, targetRef: request.uid,
    requestDigest: await enrollmentDigest(orgId, current),
  }, totp, signal);
  assertResponse(pending(current, Date.now()));
  const result = await client.post("/api/v1/organizations/{orgId}/enrollments/{enrollmentId}/approve", {
    path, signal, headers: { ...options.headers, "Codename-Step-Up": proof },
    body: { fingerprint, baseGeneration: current.generation },
  });
  assertResponse(same(result) && result.phase === "Approved");
  return result;
}

export function EnrollmentDecision({ org, request, reload }: { org: string; request: Enrollment; reload: () => void }) {
  const { client, access } = useAppContext();
  const ko = useI18n().locale === "ko";
  const [open, setOpen] = useState(false);
  const [fingerprint, setFingerprint] = useState("");
  const [totp, setTotp] = useState<ActionFactor>("");
  const action = useSubmission<Enrollment>(reload);
  const now = useExpiryClock([request.expiresAt]);
  if (!pending(request, now) || writesLocked(access)) return null;
  if (!open) return <Button className="mt-2" type="button" size="sm" variant="outline" onClick={() => setOpen(true)}>
    {ko ? "등록 검토" : "Review enrollment"}
  </Button>;
  const enabled = fingerprint === request.fingerprint && validFactor(totp) && !action.pending;
  return (
    <ImeSafeForm className="mt-3 grid min-w-64 gap-2" aria-busy={action.pending} onSubmit={(event) => {
      event.preventDefault();
      if (!enabled) return;
      if (totp !== passkeyFactor) setTotp("");
      void action.submit(request.uid, (options) => approveEnrollment(client, org, request, fingerprint, totp, options));
    }}>
      <fieldset className="grid gap-3" disabled={action.pending}>
        <TextField label={ko ? "대상 호스트에서 확인한 지문" : "Fingerprint from the target host"} required
          placeholder="sha256:…" name="fingerprint" spellCheck={false} value={fingerprint}
          onChange={(e) => setFingerprint(e.target.value.trim())}
          hint={fingerprint && fingerprint !== request.fingerprint ? (ko ? "지문이 일치하지 않습니다." : "Fingerprint mismatch.") : null} />
        <ActionFactorField value={totp} onChange={setTotp} />
        {action.error ? <PasskeyProblem error={action.error} alternative={totp === passkeyFactor} /> : null}
        <div className="flex gap-2">
          <Button size="sm" type="submit" disabled={!enabled}>{ko ? "등록 승인" : "Approve enrollment"}</Button>
          <Button size="sm" type="button" variant="outline" onClick={() => {
            setTotp("");
            setFingerprint("");
            setOpen(false);
            action.reset();
          }}>{ko ? "취소" : "Cancel"}</Button>
        </div>
      </fieldset>
    </ImeSafeForm>
  );
}
