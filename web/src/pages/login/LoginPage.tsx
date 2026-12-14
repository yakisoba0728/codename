import { BookOpen, ShieldAlert } from "lucide-react";
import { useId, useState, type FormEvent } from "react";
import type { ApiClient } from "@/api/client";
import type { Schemas } from "@/api/types";
import { finishLogin, startLogin } from "@/app/auth";
import { BrandMark } from "@/components/BrandMark";
import { ImeSafeForm } from "@/components/ImeSafeForm";
import { ProblemCard } from "@/components/ProblemCard";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Field, FieldDescription, FieldGroup, FieldLabel, FieldSeparator } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import { useI18n } from "@/i18n/I18nProvider";
import { Link } from "@/router/Link";
import type { Session } from "@/session/types";

interface Props {
  client: ApiClient;
  session: Session;
  /** Called after finishLogin succeeded; the app then confirms the session. */
  onSignedIn: () => void;
}

type Step = { name: "password" } | { name: "mfa"; challenge: Schemas["MFAChallenge"] };

/**
 * Password, then TOTP or recovery code (startLogin → finishLogin), laid out
 * as the shadcn login-03 block. The password is cleared from state as soon as
 * it was sent. Which credential the browser ends up holding is the session
 * transport's business, not this page's.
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
          {step.name === "password" ? (
            <ImeSafeForm onSubmit={submitPassword} noValidate>
              <FieldGroup className="gap-5">
                <Field>
                  <FieldLabel htmlFor={`${ids}-account`}>{t("login.account")}</FieldLabel>
                  <Input
                    id={`${ids}-account`}
                    name="account"
                    autoComplete="username"
                    spellCheck={false}
                    required
                    value={account}
                    onChange={(e) => setAccount(e.target.value)}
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
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                  />
                </Field>
                <Field>
                  <Button type="submit" disabled={busy}>
                    {busy ? <Spinner /> : null}
                    {t("login.continue")}
                  </Button>
                </Field>
              </FieldGroup>
            </ImeSafeForm>
          ) : (
            <ImeSafeForm onSubmit={submitMfa} noValidate>
              <FieldGroup className="gap-5">
                {step.challenge.publicExposure ? (
                  <Alert role="note" className="border-warning/40 bg-warning/10 [&>svg]:text-warning">
                    <ShieldAlert />
                    <AlertDescription className="text-foreground">{t("login.publicWarning")}</AlertDescription>
                  </Alert>
                ) : null}
                <Field>
                  <FieldLabel htmlFor={`${ids}-totp`}>{t("login.totp")}</FieldLabel>
                  <Input
                    id={`${ids}-totp`}
                    name="totp"
                    inputMode="numeric"
                    autoComplete="one-time-code"
                    pattern="[0-9]{6}"
                    className="font-mono tracking-[0.3em]"
                    value={totp}
                    onChange={(e) => setTotp(e.target.value)}
                    autoFocus
                  />
                </Field>
                <FieldSeparator className="*:data-[slot=field-separator-content]:bg-card">{t("login.or")}</FieldSeparator>
                <Field>
                  <FieldLabel htmlFor={`${ids}-recovery`}>{t("login.recoveryCode")}</FieldLabel>
                  <Input
                    id={`${ids}-recovery`}
                    name="recoveryCode"
                    autoComplete="off"
                    spellCheck={false}
                    className="font-mono"
                    value={recoveryCode}
                    onChange={(e) => setRecoveryCode(e.target.value)}
                  />
                </Field>
                <Field className="gap-2">
                  <Button type="submit" disabled={busy || (!totp.trim() && !recoveryCode.trim())}>
                    {busy ? <Spinner /> : null}
                    {t("login.verify")}
                  </Button>
                  <Button type="button" variant="ghost" onClick={restart}>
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
          <Link to={{ name: "setup" }}>
            <BookOpen />
            {t("login.setupLink")}
          </Link>
        </Button>
        {import.meta.env.DEV ? <FieldDescription className="text-xs">{t("login.devNote")}</FieldDescription> : null}
      </div>
    </div>
  );
}
