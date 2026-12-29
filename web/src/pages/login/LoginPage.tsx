import { BookOpen, ShieldAlert } from "lucide-react";
import { useCallback, useEffect, useId, useRef, useState, type FormEvent } from "react";
import type { ApiClient } from "@/api/client";
import { ApiError } from "@/api/errors";
import { finishLogin, startLogin } from "@/app/auth";
import { BrandMark } from "@/components/BrandMark";
import { ImeSafeForm } from "@/components/ImeSafeForm";
import { ProblemCard } from "@/components/ProblemCard";
import { Time } from "@/components/Time";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel, FieldSeparator } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import { useI18n } from "@/i18n/I18nProvider";
import { Link } from "@/router/Link";
import { challengeWindow, passwordIssue, readFactor } from "@/session/login";
import { hasOIDCReturn } from "@/session/oidc";
import type { Session } from "@/session/types";
import { OIDCEntry, OIDCVerification } from "./OIDCLogin";
import { loginMessages, type LoginMessage } from "./messages";

interface Props {
  client: ApiClient;
  session: Session;
  /** Called after finishLogin succeeded; the app then confirms the session. */
  onSignedIn: () => void;
}

type Step =
  | { name: "password" }
  | { name: "mfa"; emergency: boolean; publicExposure: boolean; expiresAt: string; deadline: number; clockMismatch: boolean };

/**
 * Uncontrolled credential fields are cleared on dispatch. Keying the two
 * forms separately keeps the browser from reusing inputs between steps.
 */
export function LoginPage({ client, session, onSignedIn }: Props) {
  const { t, locale } = useI18n();
  const copy = loginMessages[locale];
  const ids = useId();
  const [step, setStep] = useState<Step>({ name: "password" });
  const oidc = session.kind === "cookie" && window.location.protocol === "https:";
  const [returning, setReturning] = useState(hasOIDCReturn);
  const [redirecting, setRedirecting] = useState(false);
  const [account, setAccount] = useState("");
  const challengeToken = useRef<string | undefined>(undefined);
  const pending = useRef(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(undefined);
  const [notice, setNotice] = useState<LoginMessage>();
  const noticeId = `${ids}-notice`;
  const clearFeedback = () => {
    setNotice(undefined);
    setError(undefined);
  };

  const restart = useCallback((reason?: LoginMessage) => {
    if (pending.current) return;
    challengeToken.current = undefined;
    setStep({ name: "password" });
    setError(undefined);
    setNotice(reason);
  }, []);

  useEffect(() => {
    if (step.name !== "mfa" || busy) return;
    const check = () => {
      if (Date.now() >= step.deadline) restart("expired");
    };
    const timeout = setTimeout(() => restart("expired"), Math.max(0, step.deadline - Date.now()));
    document.addEventListener("visibilitychange", check);
    window.addEventListener("pageshow", check);
    return () => {
      clearTimeout(timeout);
      document.removeEventListener("visibilitychange", check);
      window.removeEventListener("pageshow", check);
    };
  }, [step, busy, restart]);

  const submitPassword = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (pending.current || redirecting || step.name !== "password") return;
    const form = event.currentTarget;
    const user = form.elements.namedItem("account") as HTMLInputElement;
    const password = form.elements.namedItem("password") as HTMLInputElement;
    const issue = passwordIssue(user.value, password.value);
    clearFeedback();
    if (issue) {
      setNotice(issue);
      (issue === "account" ? user : password).focus();
      return;
    }
    pending.current = true;
    setBusy(true);
    try {
      const name = user.value.trim();
      const request = startLogin(client, { account: name, password: password.value });
      password.value = "";
      const challenge = await request;
      if (!challenge?.challengeToken || !Number.isFinite(Date.parse(challenge.expiresAt))) {
        throw new ApiError("protocol", 200, "Invalid login challenge");
      }
      challengeToken.current = challenge.challengeToken;
      setAccount(name);
      setStep({
        name: "mfa",
        emergency: challenge.emergencyLogin === true,
        publicExposure: challenge.publicExposure,
        expiresAt: challenge.expiresAt,
        ...challengeWindow(challenge.expiresAt, Date.now()),
      });
    } catch (caught) {
      password.value = "";
      setError(caught);
      if (caught instanceof ApiError) {
        if (caught.status === 429) setNotice("limited");
        else if (caught.code === "E-AUTH-002") setNotice("origin");
      }
      password.focus();
    } finally {
      pending.current = false;
      setBusy(false);
    }
  };

  const submitMfa = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (pending.current || step.name !== "mfa") return;
    const token = challengeToken.current;
    if (!token || Date.now() >= step.deadline) return restart("expired");
    const form = event.currentTarget;
    const totp = form.elements.namedItem("totp") as HTMLInputElement;
    const recovery = form.elements.namedItem("recoveryCode") as HTMLInputElement | null;
    const result = readFactor(totp.value, recovery?.value ?? "");
    clearFeedback();
    if ("issue" in result) {
      setNotice(result.issue);
      (result.issue === "recovery" ? recovery : totp)?.focus();
      return;
    }
    const recovering = "recoveryCode" in result.factor;
    pending.current = true;
    setBusy(true);
    totp.value = "";
    if (recovery) recovery.value = "";
    try {
      await finishLogin(client, session, { challengeToken: token, ...result.factor });
      challengeToken.current = undefined;
      onSignedIn();
    } catch (caught) {
      pending.current = false;
      setBusy(false);
      if (caught instanceof ApiError) {
        if (caught.status === 401) restart("rejected");
        else if (caught.status === 429) setNotice("limited");
        else if (caught.code === "E-AUTH-002") setNotice("origin");
        else if (caught.code === "E-AUTH-003") setNotice(recovering ? "retryRecovery" : "retryTotp");
        else if (recovering && (caught.kind === "network" || caught.kind === "protocol" || caught.status >= 500)) restart("uncertain");
      }
      setError(caught);
      (recovering ? recovery : totp)?.focus();
    }
  };

  if (oidc && returning) {
    return <OIDCVerification client={client} session={session} onSignedIn={onSignedIn} onBack={() => setReturning(false)} />;
  }

  const feedback = notice ? <FieldError id={noticeId}>{copy[notice]}</FieldError> : null;
  const totpInvalid = notice === "both" || notice === "totp" || notice === "missing" || notice === "retryTotp";
  const recoveryInvalid = notice === "both" || notice === "recovery" || notice === "retryRecovery";

  return (
    <div className="flex w-full max-w-sm flex-col gap-6">
      <Card>
        <CardHeader className="justify-items-center text-center">
          <BrandMark className="mb-2 size-10 rounded-xl" />
          <CardTitle className="text-xl">
            <h1 tabIndex={-1} className="outline-none">
              {t("login.title")}
            </h1>
          </CardTitle>
          <CardDescription>{step.name === "password" ? t("login.subtitle") : t("login.mfaHint")}</CardDescription>
        </CardHeader>
        <CardContent>
          {oidc && step.name === "password" ? (
            <OIDCEntry client={client} disabled={busy} redirecting={redirecting} setRedirecting={setRedirecting} />
          ) : null}
          {redirecting ? null : step.name === "password" ? (
            <ImeSafeForm key="password" onSubmit={submitPassword} onInput={clearFeedback} aria-busy={busy} noValidate>
              <FieldGroup className="gap-5">
                <Field>
                  <FieldLabel htmlFor={`${ids}-account`}>{t("login.account")}</FieldLabel>
                  <Input
                    id={`${ids}-account`}
                    name="account"
                    autoComplete="username"
                    autoCapitalize="none"
                    autoCorrect="off"
                    spellCheck={false}
                    required
                    defaultValue={account}
                    readOnly={busy}
                    aria-invalid={notice === "account"}
                    aria-describedby={notice === "account" ? noticeId : undefined}
                  />
                </Field>
                <Field>
                  <FieldLabel htmlFor={`${ids}-password`}>{t("login.password")}</FieldLabel>
                  <Input
                    id={`${ids}-password`}
                    name="password"
                    type="password"
                    autoComplete="current-password"
                    required
                    autoFocus={Boolean(account)}
                    readOnly={busy}
                    aria-invalid={notice === "password"}
                    aria-describedby={notice && notice !== "account" ? noticeId : undefined}
                  />
                </Field>
                {feedback}
                <Field>
                  <Button type="submit" disabled={busy}>
                    {busy ? <Spinner /> : null}
                    {t("login.continue")}
                  </Button>
                </Field>
              </FieldGroup>
            </ImeSafeForm>
          ) : (
            <ImeSafeForm key="mfa" onSubmit={submitMfa} onInput={clearFeedback} aria-busy={busy} noValidate>
              <FieldGroup className="gap-5">
                {step.emergency ? (
                  <Alert role="note" className="border-warning/40 bg-warning/10">
                    <ShieldAlert />
                    <AlertDescription>{locale === "ko" ? "비상 로그인에는 인증 앱 코드가 필요합니다. 로그인하면 감사 기록과 관리자 알림이 남습니다." :
                      "Emergency sign-in requires an authenticator code. It will be audited and administrators will be notified."}</AlertDescription>
                  </Alert>
                ) : null}
                {step.publicExposure ? (
                  <Alert role="note" className="border-warning/40 bg-warning/10 [&>svg]:text-warning">
                    <ShieldAlert />
                    <AlertDescription className="text-foreground">{t("login.publicWarning")}</AlertDescription>
                  </Alert>
                ) : null}
                <FieldDescription>
                  {step.clockMismatch ? copy.clock : <>{copy.expires} <Time value={step.expiresAt} /></>}
                </FieldDescription>
                <Field>
                  <FieldLabel htmlFor={`${ids}-totp`}>{t("login.totp")}</FieldLabel>
                  <Input
                    id={`${ids}-totp`}
                    name="totp"
                    inputMode="numeric"
                    autoComplete="one-time-code"
                    readOnly={busy}
                    aria-invalid={totpInvalid}
                    aria-describedby={totpInvalid ? noticeId : undefined}
                    className="font-mono tracking-[0.3em]"
                    autoFocus
                  />
                </Field>
                {!step.emergency ? (
                  <>
                    <FieldSeparator className="*:data-[slot=field-separator-content]:bg-card">{t("login.or")}</FieldSeparator>
                    <Field>
                      <FieldLabel htmlFor={`${ids}-recovery`}>{t("login.recoveryCode")}</FieldLabel>
                      <Input
                        id={`${ids}-recovery`}
                        name="recoveryCode"
                        type="password"
                        autoComplete="off"
                        autoCapitalize="none"
                        autoCorrect="off"
                        spellCheck={false}
                        className="font-mono"
                        readOnly={busy}
                        aria-invalid={recoveryInvalid}
                        aria-describedby={`${ids}-recovery-hint${recoveryInvalid ? ` ${noticeId}` : ""}`}
                      />
                      <FieldDescription id={`${ids}-recovery-hint`}>{copy.recoveryHint}</FieldDescription>
                    </Field>
                  </>
                ) : null}
                {feedback}
                <Field className="gap-2">
                  <Button type="submit" disabled={busy}>
                    {busy ? <Spinner /> : null}
                    {t("login.verify")}
                  </Button>
                  <Button type="button" variant="ghost" onClick={() => restart()} disabled={busy}>
                    {t("login.restart")}
                  </Button>
                </Field>
              </FieldGroup>
            </ImeSafeForm>
          )}
        </CardContent>
      </Card>
      {error !== undefined ? <ProblemCard error={error} /> : null}
      <div className="flex flex-col items-center gap-2 text-center">
        <Button asChild variant="link" size="sm" className="text-muted-foreground">
          <Link to={{ name: "setup" }} aria-disabled={busy || redirecting} onClick={(event) => {
            if (pending.current || redirecting) event.preventDefault();
          }}>
            <BookOpen />
            {t("login.setupLink")}
          </Link>
        </Button>
        {import.meta.env.DEV ? <FieldDescription className="text-xs">{t("login.devNote")}</FieldDescription> : null}
      </div>
    </div>
  );
}
