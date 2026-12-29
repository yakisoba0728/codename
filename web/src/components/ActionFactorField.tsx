import { useAppContext } from "@/app/AppContext";
import { writesLocked } from "@/api/changes";
import { ApiError } from "@/api/errors";
import { isPasskeyOrigin, passkeyFactor, PasskeyError, supportsPasskeys, type ActionFactor } from "@/api/passkeys";
import { useI18n } from "@/i18n/I18nProvider";
import { SelectField, TotpField } from "./ActionFields";
import { ProblemCard } from "./ProblemCard";

export function ActionFactorField({ value, onChange }: { value: ActionFactor; onChange: (next: ActionFactor) => void }) {
  const { access, session } = useAppContext();
  const ko = useI18n().locale === "ko";
  const passkey = value === passkeyFactor;
  const available = Boolean(session.csrfToken) && !writesLocked(access) &&
    isPasskeyOrigin(access.managementOrigin) && supportsPasskeys();
  return (
    <div className="grid min-w-0 gap-3">
      {available || passkey ? (
        <SelectField label={ko ? "이번 작업의 인증 수단" : "Verification for this action"}
          name="verificationMethod" value={passkey ? "passkey" : "totp"}
          onChange={(event) => onChange(event.target.value === "passkey" ? passkeyFactor : "")}
          hint={passkey ? (ko ? "제출하면 등록한 패스키로 이번 작업을 확인합니다." :
            "When you submit, use a registered passkey to verify this action.") : undefined}>
          <option value="totp">{ko ? "인증 앱 코드" : "Authenticator code"}</option>
          <option value="passkey">{ko ? "패스키" : "Passkey"}</option>
        </SelectField>
      ) : null}
      {!passkey ? <TotpField value={value} onChange={onChange} /> : null}
    </div>
  );
}

export function PasskeyProblem({ error, alternative = false }: { error: unknown; alternative?: boolean }) {
  const ko = useI18n().locale === "ko";
  if (error instanceof PasskeyError) {
    const messages = {
      unavailable: ko ? "이 브라우저나 기기에서 패스키를 사용할 수 없습니다." : "Passkeys are unavailable on this browser or device.",
      cancelled: ko ? "패스키 확인이 취소되었거나 시간이 지났습니다." : "Passkey verification was cancelled or timed out.",
      invalid: ko ? "관리 주소와 패스키 정보를 확인하고 다시 시도하세요." : "Check the management address and passkey, then try again.",
      expired: ko ? "패스키 요청이 만료되었습니다. 처음부터 다시 시도하세요." : "The passkey request expired. Start again.",
      duplicate: ko ? "이미 등록한 패스키입니다. 다른 기기나 계정을 선택하세요." : "This passkey is already registered. Choose a different device or account.",
    };
    return <p className="text-sm text-destructive" role="alert">{messages[error.reason]}{" "}
      {alternative ? (ko ? "인증 앱 코드로 직접 전환할 수 있습니다." : "You can switch to an authenticator code.") : null}</p>;
  }
  return (
    <>
      <ProblemCard error={error} headingLevel={3} />
      {alternative && error instanceof ApiError && error.code === "E-AUTH-003" ? (
        <p className="text-sm">{ko ? "보안 설정에서 패스키를 확인하거나 인증 앱 코드로 전환하세요." :
          "Check your passkeys in Security or switch to an authenticator code."}</p>
      ) : null}
    </>
  );
}
