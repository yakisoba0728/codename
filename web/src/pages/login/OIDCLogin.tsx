import { ArrowRight, KeyRound } from "lucide-react";
import { useEffect, useId, useRef, useState, type FormEvent } from "react";
import type { ApiClient } from "@/api/client";
import { ApiError } from "@/api/errors";
import { finishOIDCLogin } from "@/app/auth";
import { BrandMark } from "@/components/BrandMark";
import { ImeSafeForm } from "@/components/ImeSafeForm";
import { Time } from "@/components/Time";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { challengeWindow } from "@/session/login";
import { authorizationAddress, takeOIDCReturn } from "@/session/oidc";
import type { Session } from "@/session/types";

interface EntryProps {
  client: ApiClient;
  disabled: boolean;
  redirecting: boolean;
  setRedirecting: (active: boolean) => void;
}

export function OIDCEntry({ client, disabled, redirecting, setRedirecting }: EntryProps) {
  const ko = useI18n().locale === "ko";
  const status = useApi((signal) => client.get("/api/v1/auth/oidc", { signal }), [client]);
  const [failed, setFailed] = useState(false);
  const pending = useRef(false);
  if (status.status !== "ready" || (!status.data?.available && !status.data?.passwordDisabled)) return null;

  const start = async () => {
    if (pending.current || disabled) return;
    pending.current = true;
    setRedirecting(true);
    setFailed(false);
    try {
      const redirect = await client.post("/api/v1/auth/oidc/start", { body: {} });
      window.location.assign(authorizationAddress(redirect, window.location.origin));
    } catch {
      setFailed(true);
    } finally {
      pending.current = false;
      setRedirecting(false);
    }
  };
  return (
    <div className="mb-5 grid gap-3 border-b pb-5">
      {status.data.available ? (
        <Button type="button" variant="outline" onClick={() => void start()} disabled={redirecting || disabled}>
          {redirecting ? <Spinner /> : <KeyRound />}
          {ko ? "OIDC로 로그인" : "Sign in with OIDC"}
          <ArrowRight />
        </Button>
      ) : null}
      {failed ? <FieldError>{ko ? "인증 제공자에 연결하지 못했습니다. 잠시 후 다시 시도하세요." :
        "Could not start sign-in with the provider. Try again shortly."}</FieldError> : null}
      {status.data.passwordDisabled && !redirecting ? (
        <FieldDescription>{ko ? "일반 암호 로그인이 꺼져 있습니다. 아래 양식은 사설 경로의 비상 관리자 전용입니다." :
          "Password sign-in is off. Only the emergency administrator on a private connection can use the form below."}</FieldDescription>
      ) : null}
    </div>
  );
}

interface Props {
  client: ApiClient;
  session: Session;
  onSignedIn: () => void;
  onBack: () => void;
}

type Challenge = { passwordRequired: boolean; deadline: number; expiresAt: string; clockMismatch: boolean };

export function OIDCVerification({ client, session, onSignedIn, onBack }: Props) {
  const { locale, t } = useI18n();
  const ko = locale === "ko";
  const id = useId();
  const pending = useRef(false);
  const token = useRef<string | undefined>(undefined);
  const [challenge, setChallenge] = useState<Challenge>();
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const [retry, setRetry] = useState(false);
  const stop = () => {
    token.current = undefined;
    setFailed(true);
    setChallenge(undefined);
  };

  useEffect(() => {
    if (!challenge) return;
    const timer = window.setTimeout(stop, Math.max(0, challenge.deadline - Date.now()));
    return () => window.clearTimeout(timer);
  }, [challenge]);

  const exchange = async () => {
    if (pending.current) return;
    const input = takeOIDCReturn();
    if (!input) return stop();
    pending.current = true;
    setBusy(true);
    try {
      const reply = await client.post("/api/v1/auth/oidc/callback", { body: input });
      if (!reply?.challengeToken || !Number.isFinite(Date.parse(reply.expiresAt))) return stop();
      token.current = reply.challengeToken;
      setChallenge({
        passwordRequired: reply.passwordRequired,
        expiresAt: reply.expiresAt,
        ...challengeWindow(reply.expiresAt, Date.now()),
      });
    } catch {
      stop();
    } finally {
      pending.current = false;
      setBusy(false);
    }
  };

  const verify = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (pending.current) return;
    if (!token.current || !challenge || challenge.deadline <= Date.now()) return stop();
    const fields = event.currentTarget.elements;
    const password = fields.namedItem("password") as HTMLInputElement | null;
    const totp = fields.namedItem("totp") as HTMLInputElement;
    const code = totp.value.replace(/\s/g, "");
    if (!/^[0-9]{6}$/.test(code)) {
      setRetry(true);
      totp.focus();
      return;
    }
    pending.current = true;
    setBusy(true);
    setRetry(false);
    try {
      const request = finishOIDCLogin(client, session, {
        challengeToken: token.current, totp: code, ...(password ? { password: password.value } : {}),
      });
      totp.value = "";
      if (password) password.value = "";
      await request;
      token.current = undefined;
      onSignedIn();
    } catch (error) {
      if (error instanceof ApiError && error.code === "E-AUTH-003") {
        setRetry(true);
        totp.focus();
      } else stop();
      pending.current = false;
      setBusy(false);
    }
  };

  return (
    <div className="w-full max-w-sm">
      <Card>
        <CardHeader className="justify-items-center text-center">
          <BrandMark className="mb-2 size-10 rounded-xl" />
          <CardTitle className="text-xl"><h1>{ko ? "OIDC 로그인" : "OIDC sign-in"}</h1></CardTitle>
          <CardDescription>
            {failed ? (ko ? "로그인을 마칠 수 없습니다. 처음부터 다시 시도하거나 관리자에게 연결 상태를 확인하세요." :
              "Sign-in could not be completed. Start again or ask an administrator to check the mapping.") :
              challenge ? (challenge.passwordRequired ? (ko ? "첫 연결입니다. Codename의 현재 암호와 인증 앱 코드를 입력하세요." :
                "Confirm this first link with your current Codename password and authenticator code.") :
                (ko ? "Codename 인증 앱의 일회용 코드를 입력하세요." : "Enter the code from your Codename authenticator.")) :
                (ko ? "이 브라우저에서 직접 시작한 로그인이라면 계속하세요." :
                  "Continue only if you started this sign-in in this browser.")}
          </CardDescription>
        </CardHeader>
        <CardContent className="grid gap-3">
          {challenge ? (
            <ImeSafeForm onSubmit={verify} aria-busy={busy}>
              <FieldGroup className="gap-4">
                {!challenge.clockMismatch ? (
                  <FieldDescription>{ko ? "만료 시각 " : "Expires "}<Time value={challenge.expiresAt} /></FieldDescription>
                ) : null}
                {challenge.passwordRequired ? (
                  <Field>
                    <FieldLabel htmlFor={id + "-password"}>{t("login.password")}</FieldLabel>
                    <Input id={id + "-password"} name="password" type="password" autoComplete="current-password" required readOnly={busy} />
                  </Field>
                ) : null}
                <Field>
                  <FieldLabel htmlFor={id + "-totp"}>{t("login.totp")}</FieldLabel>
                  <Input id={id + "-totp"} name="totp" inputMode="numeric" autoComplete="one-time-code" required readOnly={busy}
                    aria-invalid={retry} className="font-mono tracking-[0.3em]" />
                  {retry ? <FieldError>{ko ? "인증 앱의 새 6자리 코드를 입력하세요." : "Enter a fresh six-digit code."}</FieldError> : null}
                </Field>
                <Button type="submit" disabled={busy}>{busy ? <Spinner /> : null}{t("login.continue")}</Button>
              </FieldGroup>
            </ImeSafeForm>
          ) : !failed ? (
            <Button type="button" disabled={busy} onClick={() => void exchange()}>{busy ? <Spinner /> : null}{t("login.continue")}</Button>
          ) : null}
          <Button type="button" variant="ghost" disabled={busy} onClick={() => {
            takeOIDCReturn();
            token.current = undefined;
            onBack();
          }}>{ko ? "로그인 화면으로 돌아가기" : "Back to sign-in"}</Button>
        </CardContent>
      </Card>
    </div>
  );
}
