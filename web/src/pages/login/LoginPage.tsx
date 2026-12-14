import { useId, useState, type FormEvent } from "react";
import type { ApiClient } from "../../api/client";
import type { Schemas } from "../../api/types";
import { finishLogin, startLogin } from "../../app/auth";
import { ImeSafeForm } from "../../components/ImeSafeForm";
import { BrandMark, Icon } from "../../components/Icon";
import { ProblemCard } from "../../components/ProblemCard";
import { useI18n } from "../../i18n/I18nProvider";
import { Link } from "../../router/Link";
import type { Session } from "../../session/types";

interface Props {
  client: ApiClient;
  session: Session;
  /** Called after finishLogin succeeded; the app then confirms the session. */
  onSignedIn: () => void;
}

type Step = { name: "password" } | { name: "mfa"; challenge: Schemas["MFAChallenge"] };

/**
 * Password, then TOTP or recovery code (startLogin → finishLogin). The
 * password is cleared from state as soon as it was sent. Which credential the
 * browser ends up holding is the session transport's business, not this page's.
 */
export function LoginPage({ client, session, onSignedIn }: Props) {
  const { t } = useI18n();
  const ids = useId();
  const [step, setStep] = useState<Step>({ name: "password" });
  const [account, setAccount] = useState("");
  const [password, setPassword] = useState("");
  const [totp, setTotp] = useState("");
  const [recoveryCode, setRecoveryCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(undefined);

  const submitPassword = async (event: FormEvent) => {
    event.preventDefault();
    setBusy(true);
    setError(undefined);
    try {
      const challenge = await startLogin(client, { account: account.trim(), password });
      setStep({ name: "mfa", challenge });
    } catch (caught) {
      setError(caught);
    } finally {
      setPassword("");
      setBusy(false);
    }
  };

  const submitMfa = async (event: FormEvent) => {
    event.preventDefault();
    if (step.name !== "mfa") return;
    setBusy(true);
    setError(undefined);
    const code = totp.trim();
    const recovery = recoveryCode.trim();
    const input: Schemas["MFAInput"] = code
      ? { challengeToken: step.challenge.challengeToken, totp: code }
      : { challengeToken: step.challenge.challengeToken, recoveryCode: recovery };
    try {
      await finishLogin(client, session, input);
      onSignedIn();
    } catch (caught) {
      setError(caught);
      setBusy(false);
    } finally {
      setTotp("");
      setRecoveryCode("");
    }
  };

  const restart = () => {
    setStep({ name: "password" });
    setError(undefined);
  };

  return (
    <div className="auth">
      <div className="auth__head">
        <BrandMark size={40} />
        <h1 tabIndex={-1}>{t("login.title")}</h1>
        <p>{t("login.subtitle")}</p>
      </div>
      {step.name === "password" ? (
        <ImeSafeForm className="card form" onSubmit={submitPassword} noValidate>
          <div className="field">
            <label htmlFor={`${ids}-account`}>{t("login.account")}</label>
            <input
              id={`${ids}-account`}
              name="account"
              autoComplete="username"
              spellCheck={false}
              required
              value={account}
              onChange={(e) => setAccount(e.target.value)}
            />
          </div>
          <div className="field">
            <label htmlFor={`${ids}-password`}>{t("login.password")}</label>
            <input
              id={`${ids}-password`}
              name="password"
              type="password"
              autoComplete="current-password"
              required
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
          </div>
          <button type="submit" disabled={busy}>
            {t("login.continue")}
          </button>
        </ImeSafeForm>
      ) : (
        <ImeSafeForm className="card form" onSubmit={submitMfa} noValidate>
          {step.challenge.publicExposure ? (
            <p className="warning" role="note">
              <Icon name="alert" />
              {t("login.publicWarning")}
            </p>
          ) : null}
          <p className="note">{t("login.mfaHint")}</p>
          <div className="field">
            <label htmlFor={`${ids}-totp`}>{t("login.totp")}</label>
            <input
              id={`${ids}-totp`}
              name="totp"
              inputMode="numeric"
              autoComplete="one-time-code"
              pattern="[0-9]{6}"
              value={totp}
              onChange={(e) => setTotp(e.target.value)}
              autoFocus
            />
          </div>
          <div className="field">
            <label htmlFor={`${ids}-recovery`}>{t("login.recoveryCode")}</label>
            <input
              id={`${ids}-recovery`}
              name="recoveryCode"
              autoComplete="off"
              spellCheck={false}
              value={recoveryCode}
              onChange={(e) => setRecoveryCode(e.target.value)}
            />
          </div>
          <div className="actions">
            <button type="submit" disabled={busy || (!totp.trim() && !recoveryCode.trim())}>
              {t("login.verify")}
            </button>
            <button type="button" className="secondary" onClick={restart}>
              {t("login.restart")}
            </button>
          </div>
        </ImeSafeForm>
      )}
      {error !== undefined ? <ProblemCard error={error} /> : null}
      <div className="auth__links">
        <Link to={{ name: "setup" }}>{t("login.setupLink")}</Link>
        {import.meta.env.DEV ? <p className="note">{t("login.devNote")}</p> : null}
      </div>
    </div>
  );
}
