import { Fingerprint, Plus, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";
import { writesLocked } from "@/api/changes";
import { ApiError } from "@/api/errors";
import { isPasskeyOrigin, PasskeyError, supportsPasskeys } from "@/api/passkeys";
import type { AccessStatus } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import { PasskeyProblem } from "@/components/ActionFactorField";
import { CheckField, TextField, TotpField } from "@/components/ActionFields";
import { AsyncContent } from "@/components/AsyncContent";
import { ImeSafeForm } from "@/components/ImeSafeForm";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionNote } from "@/components/Section";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Button } from "@/components/ui/button";
import {
  Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger,
} from "@/components/ui/dialog";
import { useApi } from "@/hooks/useApi";
import { useExpiryClock } from "@/hooks/useExpiryClock";
import { useSubmission } from "@/hooks/usePlanAction";
import { useI18n } from "@/i18n/I18nProvider";
import {
  changePasskeys, keyLimit, listPasskeys, prepareRegistration, validLabel, type Change, type KeyInfo, type Registration,
} from "./passkeySettings";

export function PasskeysSection({ access }: { access: AccessStatus }) {
  const { session } = useAppContext();
  const ko = useI18n().locale === "ko";
  return (
    <Section icon={Fingerprint} title={ko ? "내 패스키" : "My passkeys"}
      description={ko ? "설치 관리자 계정에서 승인·적용 등 한 번의 작업을 확인할 때 사용합니다. 로그인에는 계속 인증 앱이나 복구 코드가 필요합니다." :
        "Installation administrators can verify individual actions such as approval and apply. Sign-in still requires an authenticator or recovery code."}>
      {!session.csrfToken || !isPasskeyOrigin(access.managementOrigin) ? (
        <SectionNote>{ko ? "HTTPS 관리 호스트 이름으로 웹 콘솔에 로그인하세요. IP 주소에서는 패스키를 사용할 수 없습니다." :
          "Sign in to the web console on its HTTPS management hostname. IP addresses cannot be used for passkeys."}</SectionNote>
      ) : writesLocked(access) ? (
        <SectionNote>{ko ? "쓰기 잠금이 해제된 후 패스키를 관리하세요." : "Manage passkeys after the write lock is lifted."}</SectionNote>
      ) : (
        <MyPasskeys key={session.subjectRef + "/" + access.managementOrigin} />
      )}
    </Section>
  );
}

function MyPasskeys() {
  const { client } = useAppContext();
  const ko = useI18n().locale === "ko";
  const state = useApi((signal) => listPasskeys(client, signal), [client]);
  if (state.status === "error" && state.error instanceof ApiError && state.error.code === "E-AUTH-002") {
    return <SectionNote>{ko ? "설치 소유 조직의 관리자만 본인 패스키를 관리할 수 있습니다." :
      "Only administrators of the installation owner organization can manage their own passkeys."}</SectionNote>;
  }
  return (
    <AsyncContent state={state}>{(items) => (
      <>
        <div className="flex flex-wrap items-center justify-between gap-3">
          <span className="text-sm text-muted-foreground">
            {ko ? `등록한 패스키 ${items.length}개 / 최대 ${keyLimit}개` : `${items.length} of ${keyLimit} passkeys registered`}
          </span>
          <div className="flex flex-wrap items-center gap-2">
            <RefreshButton onClick={state.reload} />
            {supportsPasskeys() && items.length < keyLimit ? <KeyDialog keys={items} /> : null}
          </div>
        </div>
        {items.length ? (
          <ul className="divide-y">
            {items.map((key) => (
              <li key={key.passkeyId} className="flex flex-wrap items-center justify-between gap-3 py-3">
                <div className="grid min-w-0 gap-1 text-sm">
                  <UntrustedText text={key.label} source="passkey.label" className="font-semibold" />
                  <span className="text-xs text-muted-foreground">
                    {ko ? "등록 " : "Added "}<Time value={key.createdAt} /> · {ko ? "마지막 사용 " : "Last used "}
                    {key.lastUsedAt ? <Time value={key.lastUsedAt} /> : (ko ? "사용 기록 없음" : "Never")}
                  </span>
                </div>
                <KeyDialog keys={items} revoke={key} />
              </li>
            ))}
          </ul>
        ) : null}
        {!supportsPasskeys() ? (
          <SectionNote>{ko ? "새 패스키는 WebAuthn 지원 브라우저에서 추가하세요. 기존 패스키는 인증 앱 코드로 회수할 수 있습니다." :
            "Use a WebAuthn browser to add a passkey. You can still revoke a key using an authenticator code."}</SectionNote>
        ) : null}
      </>
    )}</AsyncContent>
  );
}

type DialogProps = { keys: readonly KeyInfo[]; revoke?: KeyInfo };

function KeyDialog(props: DialogProps) {
  const [open, setOpen] = useState(false);
  const { sessionInvalidated } = useAppContext();
  const committed = () => {
    setOpen(false);
    sessionInvalidated();
  };
  const ko = useI18n().locale === "ko";
  const title = props.revoke ? (ko ? "패스키 회수" : "Revoke passkey") : (ko ? "패스키 추가" : "Add passkey");
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button type="button" size="sm" variant={props.revoke ? "outline" : "default"}>
          {props.revoke ? <Trash2 aria-hidden /> : <Plus aria-hidden />}{title}
          {props.revoke ? <span className="sr-only"> · <UntrustedText text={props.revoke.label} source="passkey.label" /></span> : null}
        </Button>
      </DialogTrigger>
      {open ? (
        <DialogContent className="max-h-[90dvh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>{title}</DialogTitle>
            <DialogDescription>
              {ko ? "완료하면 이 계정의 모든 세션이 종료되고 이전에 발급한 PAT·AI·CI 토큰이 무효화됩니다. 연동 도구의 토큰을 다시 발급하세요." :
                "This ends all your sessions and invalidates existing PAT, AI and CI tokens issued by this account. Reissue tokens for connected tools."}
            </DialogDescription>
          </DialogHeader>
          {props.revoke ? <ConfirmKey change={{ revoke: props.revoke }} committed={committed} /> :
            <AddKey keys={props.keys} committed={committed} />}
        </DialogContent>
      ) : null}
    </Dialog>
  );
}

function AddKey({ keys, committed }: { keys: readonly KeyInfo[]; committed: () => void }) {
  const { client } = useAppContext();
  const ko = useI18n().locale === "ko";
  const [label, setLabel] = useState("");
  const [registration, setRegistration] = useState<Registration>();
  const [expired, setExpired] = useState(false);
  const action = useSubmission(setRegistration);
  const duplicate = keys.some((key) => key.label.toLowerCase() === label.toLowerCase());
  const enabled = validLabel(label) && !duplicate && !action.pending;
  if (registration) {
    return <ConfirmKey change={{ registration }} committed={committed}
      onExpire={() => { setRegistration(undefined); setExpired(true); }} />;
  }
  return (
    <ImeSafeForm className="grid gap-4" aria-busy={action.pending} onSubmit={(event) => {
      event.preventDefault();
      if (!enabled) return;
      setExpired(false);
      void action.submit("startPasskeyRegistration", ({ signal }) => prepareRegistration(client, label, signal));
    }}>
      <TextField label={ko ? "패스키 이름" : "Passkey name"} name="passkeyName" required disabled={action.pending}
        value={label} onChange={(event) => setLabel(event.target.value)}
        hint={ko ? "기기를 구분할 고유한 이름을 64자 이내로 입력하세요. 비밀 값은 넣지 마세요." :
          "Choose a unique name up to 64 characters. Leave out secrets."} />
      {duplicate ? <p role="alert" className="text-sm">{ko ? "같은 이름이 있습니다." : "This name is already in use."}</p> : null}
      {action.error ? <PasskeyProblem error={action.error} /> : null}
      {expired ? <PasskeyProblem error={new PasskeyError("expired")} /> : null}
      <SectionNote>{ko ? "기기에서 본인을 확인한 후, 새 인증 앱 코드로 등록을 마칩니다." :
        "Verify on your device, then finish registration with a fresh authenticator code."}</SectionNote>
      <DialogFooter>
        <Cancel />
        <Button type="submit" disabled={!enabled}>{ko ? "기기에서 확인" : "Verify on device"}</Button>
      </DialogFooter>
    </ImeSafeForm>
  );
}

function ConfirmKey({ change, committed, onExpire }: { change: Change; committed: () => void; onExpire?: () => void }) {
  const { client } = useAppContext();
  const ko = useI18n().locale === "ko";
  const [totp, setTotp] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const action = useSubmission<void>(committed);
  const expiresAt = "registration" in change ? change.registration.expiresAt : undefined;
  const now = useExpiryClock(expiresAt ? [expiresAt] : [], false);
  const expired = expiresAt !== undefined && !(Date.parse(expiresAt) > now);
  useEffect(() => {
    if (expired && !action.pending) onExpire?.();
  }, [expired, action.pending, onExpire]);
  const name = "registration" in change ? change.registration.input.label : change.revoke.label;
  const id = "registration" in change ? change.registration.input.registrationId : change.revoke.passkeyId;
  const enabled = !expired && !action.pending && confirmed && /^[0-9]{6}$/.test(totp);
  return (
    <ImeSafeForm className="grid gap-4" aria-busy={action.pending} onSubmit={(event) => {
      event.preventDefault();
      if (!enabled) return;
      setTotp("");
      void action.submit(id, ({ signal }) => changePasskeys(client, change, totp, signal));
    }}>
      <fieldset className="grid min-w-0 gap-4" disabled={action.pending || expired}>
        <div className="grid min-w-0 gap-1">
          <UntrustedText text={name} source="passkey.label" className="font-semibold" />
          {expiresAt ? <SectionNote>{ko ? "등록 기한 " : "Finish by "}<Time value={expiresAt} mode="both" /></SectionNote> : null}
        </div>
        <CheckField required checked={confirmed} onChange={(event) => setConfirmed(event.target.checked)}
          label={ko ? "패스키 이름과 세션·토큰 무효화 영향을 확인했습니다." :
            "I checked the passkey name and the impact on sessions and tokens."} />
        <TotpField value={totp} onChange={setTotp} />
        {action.error ? <PasskeyProblem error={action.error} /> : null}
      </fieldset>
      <DialogFooter>
        <Cancel />
        <Button type="submit" variant={expiresAt ? "default" : "destructive"} disabled={!enabled}>
          {expiresAt ? (ko ? "등록 후 로그아웃" : "Register and sign out") : (ko ? "회수 후 로그아웃" : "Revoke and sign out")}
        </Button>
      </DialogFooter>
    </ImeSafeForm>
  );
}

function Cancel() {
  const ko = useI18n().locale === "ko";
  return <DialogClose asChild><Button type="button" variant="outline">{ko ? "취소" : "Cancel"}</Button></DialogClose>;
}
