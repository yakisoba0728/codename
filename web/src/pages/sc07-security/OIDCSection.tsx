import { Fingerprint, Plus, Trash2 } from "lucide-react";
import { useRef, useState, type FormEvent } from "react";
import { writesLocked } from "@/api/changes";
import { ApiError } from "@/api/errors";
import type { AccessStatus } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import { CheckField, TextField, TotpField } from "@/components/ActionFields";
import { AsyncContent } from "@/components/AsyncContent";
import { ImeSafeForm } from "@/components/ImeSafeForm";
import { ProblemCard } from "@/components/ProblemCard";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionNote } from "@/components/Section";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Button } from "@/components/ui/button";
import { FieldError } from "@/components/ui/field";
import { useApi } from "@/hooks/useApi";
import { useSubmission } from "@/hooks/usePlanAction";
import { useI18n } from "@/i18n/I18nProvider";
import {
  loadSettings, mappingLimit, saveSettings, validIssuer, validMappings,
  type Change, type Mapping, type Settings,
} from "./oidcSettings";

export function OIDCSection({ access }: { access: AccessStatus }) {
  const { session } = useAppContext();
  const ko = useI18n().locale === "ko";
  return (
    <Section icon={Fingerprint} title={ko ? "OIDC 로그인" : "OIDC sign-in"}
      description={ko ? "설치 전체에서 사용할 인증 제공자와 로컬 계정을 연결합니다. 이메일과 그룹은 권한 부여에 사용하지 않습니다." :
        "Connect an identity provider to local accounts across this installation. Email and group claims grant no access."}>
      {!session.csrfToken || !access.managementOrigin.startsWith("https://") ? (
        <SectionNote>{ko ? "HTTPS 관리 콘솔에 로그인하세요." : "Sign in to the HTTPS management console."}</SectionNote>
      ) : writesLocked(access) ? (
        <SectionNote>{ko ? "쓰기 잠금이 해제된 후 관리할 수 있습니다." : "Wait until the write lock is lifted."}</SectionNote>
      ) : <SettingsPanel key={session.subjectRef + "/" + access.managementOrigin} origin={access.managementOrigin} />}
    </Section>
  );
}

function SettingsPanel({ origin }: { origin: string }) {
  const { client } = useAppContext();
  const ko = useI18n().locale === "ko";
  const state = useApi((signal) => loadSettings(client, signal), [client]);
  const [mode, setMode] = useState<"edit" | "disable" | undefined>();
  if (state.status === "error" && state.error instanceof ApiError && state.error.code === "E-AUTH-002") {
    return <SectionNote>{ko ? "설치 소유 조직의 관리자만 설정할 수 있습니다." : "Only installation owner administrators can configure sign-in."}</SectionNote>;
  }
  return (
    <AsyncContent state={state}>{(settings) => (
      <div className="grid min-w-0 gap-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <strong className="text-sm">
            {settings.issuer ? (settings.available ? (ko ? "사용 중" : "Enabled") :
              (ko ? "설정 재확인 필요" : "Configuration needs review")) : (ko ? "사용 안 함" : "Off")}
          </strong>
          {!mode ? <RefreshButton onClick={state.reload} /> : null}
        </div>
        {settings.latestEmergencyAt ? (
          <p className="text-sm font-medium text-warning">{ko ? "최근 비상 로그인 " : "Last emergency sign-in "}
            <Time value={settings.latestEmergencyAt} mode="both" /></p>
        ) : null}
        {settings.issuer ? (
          <div className="grid min-w-0 gap-1 text-sm">
            <UntrustedText text={settings.issuer} source="oidc.issuer" mono />
            <p>{ko ? "비상 관리자 " : "Emergency administrator "}
              <UntrustedText text={settings.emergencyAccount ?? "—"} source="oidc.emergencyAccount" /></p>
            <p>{settings.passwordDisabled ? (ko ? "일반 암호 로그인 꺼짐" : "Password sign-in is off") :
              (ko ? "일반 암호 로그인 켜짐" : "Password sign-in is on")}</p>
          </div>
        ) : null}
        {!mode ? (
          <>
            {settings.mappings.length ? <MappingList links={settings.mappings} /> : null}
            {settings.configurable ? (
              <div className="flex flex-wrap gap-2">
                <Button type="button" variant="outline" onClick={() => setMode("edit")}>
                  {ko ? "OIDC 설정" : "Configure OIDC"}
                </Button>
                {settings.issuer ? (
                  <Button type="button" variant="outline" onClick={() => setMode("disable")}>
                    {ko ? "OIDC 해제" : "Turn off OIDC"}
                  </Button>
                ) : null}
              </div>
            ) : <SectionNote>{ko ? "직접 HTTPS를 제공하는 local 또는 lan 관리 경로에서만 변경할 수 있습니다." :
              "Changes require a private connection to a local or LAN management listener serving HTTPS directly."}</SectionNote>}
          </>
        ) : (
          <Editor key={settings.generation} settings={settings} disable={mode === "disable"}
            origin={origin} cancel={() => setMode(undefined)} />
        )}
      </div>
    )}</AsyncContent>
  );
}

function MappingList({ links, remove }: { links: Settings["mappings"]; remove?: (id: string) => void }) {
  const ko = useI18n().locale === "ko";
  return (
    <ul className="grid divide-y">
      {links.map((link) => (
        <li className="flex min-w-0 flex-wrap items-center justify-between gap-2 py-2 text-sm" key={link.linkId}>
          <UntrustedText text={link.account} source="oidc.account" />
          <span className="text-muted-foreground">{!link.active ? (ko ? "비활성" : "Inactive") :
            link.linked ? (ko ? "연결 확인됨" : "Verified") : (ko ? "첫 로그인 대기" : "Awaiting first sign-in")}</span>
          {remove ? <Button type="button" variant="ghost" size="sm" onClick={() => remove(link.linkId)}>
            <Trash2 />{ko ? "연결 제거" : "Remove mapping"}
          </Button> : null}
        </li>
      ))}
    </ul>
  );
}

interface EditorProps {
  settings: Settings;
  origin: string;
  disable: boolean;
  cancel: () => void;
}

function Editor({ settings, origin, disable, cancel }: EditorProps) {
  const { client, session, sessionInvalidated } = useAppContext();
  const ko = useI18n().locale === "ko";
  const [issuer, setIssuer] = useState(settings.issuer);
  const [clientId, setClientId] = useState(settings.clientId);
  const [confidential, setConfidential] = useState(settings.confidential);
  const [rotate, setRotate] = useState(false);
  const [retained, setRetained] = useState(settings.mappings);
  const [added, setAdded] = useState<number[]>(settings.available ? [] : [0]);
  const next = useRef(1);
  const [passwordOff, setPasswordOff] = useState(settings.passwordDisabled);
  const [totp, setTotp] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const [invalid, setInvalid] = useState(false);
  const action = useSubmission<void>(sessionInvalidated);
  const same = settings.available && issuer === settings.issuer && clientId === settings.clientId;
  const keep = same ? retained : [];
  const replace = !disable && confidential && (rotate || !same || !settings.confidential);
  const canDisablePassword = !disable && !replace && confidential === settings.confidential &&
    keep.some((link) => link.account === settings.currentAccount && link.linked && link.active);
  const ready = confirmed && /^[0-9]{6}$/.test(totp) && !action.pending;

  const changed = () => {
    setConfirmed(false);
    setInvalid(false);
  };

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!ready) return;
    const form = event.currentTarget;
    const input = (name: string) => form.elements.namedItem(name) as HTMLInputElement;
    const mappings: Mapping[] = disable ? [] : [
      ...keep.map(({ account, linkId }) => ({ account, linkId })),
      ...added.map((id) => ({ account: input("account-" + id).value, subject: input("subject-" + id).value })),
    ];
    if (!disable && (!validIssuer(issuer) || !clientId || !validMappings(mappings) || keep.some((row) => !row.active))) {
      setInvalid(true);
      return;
    }
    const change: Change = {
      generation: settings.generation, issuer: disable ? "" : issuer, clientId: disable ? "" : clientId,
      confidential: !disable && confidential, passwordDisabled: canDisablePassword && passwordOff, mappings,
    };
    const password = input("password").value;
    const secret = replace ? input("clientSecret").value : "";
    if (!password || (replace && !secret)) return;
    input("password").value = "";
    if (replace) input("clientSecret").value = "";
    for (const id of disable ? [] : added) input("subject-" + id).value = "";
    setTotp("");
    setConfirmed(false);
    setInvalid(false);
    void action.submit(String(settings.generation), ({ signal }) =>
      saveSettings(client, session.subjectRef, change, password, secret, totp, signal));
  };

  return (
    <ImeSafeForm onSubmit={submit} aria-busy={action.pending} className="grid min-w-0 gap-4">
      <fieldset disabled={action.pending} className="grid min-w-0 gap-4">
        {disable ? (
          <SectionNote>{ko ? "모든 연결과 저장한 클라이언트 비밀을 제거하고 일반 암호 로그인을 복구합니다." :
            "This removes every mapping and the stored client secret and restores local password sign-in."}</SectionNote>
        ) : (
          <div className="grid min-w-0 gap-4" onChange={changed}>
            <SectionNote>{ko ? "인증 제공자에 등록할 리디렉션 URI " : "Register this exact redirect URI with the provider "}
              <UntrustedText text={origin + "/"} source="managementOrigin" mono />
            </SectionNote>
            <div className="grid min-w-0 gap-4 lg:grid-cols-2">
              <TextField label="Issuer" name="issuer" type="url" required maxLength={1024} value={issuer}
                placeholder="https://id.example.com/tenant" onChange={(event) => setIssuer(event.target.value)} />
              <TextField label="Client ID" name="clientId" required maxLength={255} value={clientId}
                onChange={(event) => setClientId(event.target.value)} />
            </div>
            <CheckField checked={confidential} onChange={(event) => setConfidential(event.target.checked)}
              label={ko ? "클라이언트 비밀 사용 (client_secret_basic)" : "Use a client secret (client_secret_basic)"} />
            {confidential && same && settings.confidential ? (
              <CheckField checked={rotate} onChange={(event) => setRotate(event.target.checked)}
                label={ko ? "저장한 비밀 교체" : "Replace the stored secret"} />
            ) : null}
            {replace ? <TextField type="password" name="clientSecret" required maxLength={1024} autoComplete="new-password"
              label={ko ? "새 클라이언트 비밀" : "New client secret"} /> : null}
            <SectionNote>{ko ? "활성 로컬 계정에 정확한 sub 값을 연결하세요. 저장한 sub는 다시 표시하지 않습니다. 바꾸려면 기존 연결을 제거하고 추가하세요." :
              "Use the exact sub for each active local account. Saved subjects are hidden. To change one, remove the mapping and add it again."}</SectionNote>
            {!same && settings.issuer ? <SectionNote>{ko ? "발급자 또는 클라이언트가 달라 기존 연결을 유지할 수 없습니다." :
              "Existing mappings cannot carry over to a different issuer, client or trust configuration."}</SectionNote> : null}
            {keep.length ? <MappingList links={keep} remove={(id) => {
              changed();
              setRetained(keep.filter((r) => r.linkId !== id));
            }} /> : null}
            {added.map((id) => (
              <div key={id} className="grid min-w-0 gap-3 rounded-lg border p-3 lg:grid-cols-[1fr_1fr_auto] lg:items-end">
                <TextField label={ko ? "로컬 계정" : "Local account"} name={"account-" + id} required maxLength={254}
                  defaultValue={id === 0 ? settings.currentAccount : ""} />
                <TextField label={ko ? "제공자 식별자 (sub)" : "Provider subject (sub)"} name={"subject-" + id}
                  required type="password" autoComplete="new-password" maxLength={255} />
                <Button type="button" variant="ghost" onClick={() => {
                  changed();
                  setAdded(added.filter((item) => item !== id));
                }}>
                  <Trash2 />{ko ? "삭제" : "Remove"}
                </Button>
              </div>
            ))}
            <Button type="button" variant="outline" className="justify-self-start" disabled={keep.length + added.length >= mappingLimit}
              onClick={() => {
                changed();
                setAdded([...added, next.current++]);
              }}>
              <Plus />{ko ? "계정 추가" : "Add account"}
            </Button>
            <CheckField checked={passwordOff && canDisablePassword} disabled={!canDisablePassword}
              onChange={(event) => setPasswordOff(event.target.checked)}
              label={ko ? "일반 암호 로그인 끄기" : "Turn off regular password sign-in"} />
            {!canDisablePassword ? <SectionNote>{ko ? "일반 암호 로그인을 끄려면 내 계정으로 OIDC 로그인을 먼저 확인하세요. 내 연결을 제거하거나 제공자나 비밀을 변경하면 저장할 때 일반 암호 로그인이 다시 켜집니다." :
              "Verify your own OIDC sign-in first. Removing your mapping or changing the provider or secret turns regular password sign-in back on when saved."}</SectionNote> : null}
            <SectionNote>{ko ? "저장 후 비상 관리자 " : "Emergency administrator after saving "}
              <UntrustedText text={settings.currentAccount} source="oidc.currentAccount" />.
              {ko ? " 사설 경로에서 현재 암호와 인증 앱으로만 로그인할 수 있습니다. 로그인하면 감사와 알림을 남깁니다." :
                " Sign in on a private connection using the local password and authenticator. Every emergency sign-in is audited and reported."}
            </SectionNote>
          </div>
        )}
        <TextField name="password" type="password" autoComplete="current-password" maxLength={1024} required
          label={ko ? "내 Codename 암호" : "Your Codename password"} />
        <TotpField value={totp} onChange={setTotp} />
        <CheckField required checked={confirmed} onChange={(event) => setConfirmed(event.target.checked)}
          label={ko ? "설치 전체의 설정과 계정 연결을 확인했습니다. 저장하면 모든 사용자의 세션이 종료됩니다." :
            "I reviewed the installation-wide settings and mappings. Saving signs every user out."} />
        {invalid ? <FieldError>{ko ? "HTTPS issuer와 중복 없는 활성 계정·sub를 한 개 이상 입력하세요. 비활성 연결은 제거하세요." :
          "Check the HTTPS issuer and add at least one unique active account and subject. Remove inactive mappings."}</FieldError> : null}
        {action.error ? <ProblemCard error={action.error} /> : null}
        <div className="flex flex-wrap gap-2">
          <Button type="submit" variant={disable ? "destructive" : "default"} disabled={!ready}>
            {ko ? "저장 후 로그아웃" : "Save and sign out"}
          </Button>
          <Button type="button" variant="outline" onClick={cancel}>{ko ? "취소" : "Cancel"}</Button>
        </div>
      </fieldset>
    </ImeSafeForm>
  );
}
