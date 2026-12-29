import { BookOpen, CheckCircle2, ChevronRight, Info, KeyRound, LogIn, Terminal } from "lucide-react";
import { useContext, useState } from "react";
import { AppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { Command } from "@/components/Command";
import { PageHeader } from "@/components/PageHeader";
import { Section } from "@/components/Section";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useI18n } from "@/i18n/I18nProvider";
import { cli } from "@/lib/cli";
import { cn } from "@/lib/utils";
import { Link } from "@/router/Link";
import { FirstDeploymentGuide } from "./FirstDeploymentGuide";

const NEXT = ["begin", "verify", "renew", "done"] as const;
type SetupStep = (typeof NEXT)[number];

const commands: Record<SetupStep, string | undefined> = {
  begin: cli.setupBegin(),
  verify: cli.setupResume(),
  renew: cli.setupRenew(),
  done: undefined,
};

/**
 * SC-11 (ruling R-3) is a static guide. A person selects a value by hand.
 * No bootstrap API, user input containing registration data, or stored state.
 */
export function SetupGuidePage(_props: PageProps<"setup">) {
  const { t } = useI18n();
  const signedIn = useContext(AppContext) !== null;
  const [step, setStep] = useState<SetupStep | undefined>(undefined);
  const command = step && commands[step];
  return (
    <div className="flex w-full max-w-3xl flex-col gap-5">
      <PageHeader title={t("screen.setup")} screen="SC-11" icon={BookOpen} description={t("setup.intro")} />
      <Section icon={Terminal} title={t("setup.stepInit")} description={t("setup.hostHint")}>
        <Command>{cli.setupStatus()}</Command>
        <p className="text-xs leading-relaxed text-muted-foreground">{t("setup.custom")}</p>
      </Section>
      <Section icon={KeyRound} title={t("setup.stepMfa")} description={t("setup.choose")}>
        <div role="group" aria-label={t("setup.stepMfa")} className="grid grid-cols-2 gap-2 sm:grid-cols-4">
          {NEXT.map((value) => (
            <Button
              type="button"
              variant={step === value ? "default" : "outline"}
              className="h-auto min-w-0 flex-col items-start gap-1 px-3 py-2.5 text-left whitespace-normal"
              key={value}
              aria-pressed={step === value}
              onClick={() => setStep(value)}
            >
              <code className="font-mono text-sm">{value}</code>
              <span className="text-xs font-normal">{t(`setup.next.${value}`)}</span>
            </Button>
          ))}
        </div>
        <div aria-live="polite" aria-atomic="true" className="empty:hidden">
          {step ? (
            <div className={cn(
              "flex flex-col gap-3 rounded-lg border bg-muted/30 p-4",
              step === "renew" && "border-warning/40 bg-warning/5",
              step === "done" && "border-success/30 bg-success/5",
            )}>
              <p className="text-sm leading-relaxed">{t(`setup.help.${step}`)}</p>
              {command ? <Command key={step}>{command}</Command> : null}
            </div>
          ) : null}
        </div>
        <p className="text-xs leading-relaxed text-muted-foreground">{t("setup.localOnly")}</p>
      </Section>
      <Section icon={CheckCircle2} title={t("setup.finish")} description={t("setup.stepRecovery")}>
        <dl className="divide-y rounded-lg border px-4">
          {([
            ["setup.kit", "/etc/codename/recovery-master.age"],
            ["setup.codes", "/etc/codename/setup-token.recovery-codes"],
          ] as const).map(([label, path]) => (
            <div key={path} className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1 py-3 text-sm">
              <dt className="font-medium">{t(label)}</dt>
              <dd className="font-mono text-xs text-muted-foreground [overflow-wrap:anywhere] select-all">{path}</dd>
            </div>
          ))}
        </dl>
        <p className="text-sm leading-relaxed">{t("setup.stepPrivate")}</p>
      </Section>
      {step === "done" ? <FirstDeploymentGuide /> : null}
      <Alert role="note" className="border-info/30 bg-info/5 [&>svg]:text-info">
        <Info />
        <AlertDescription>{t("setup.afterLogin")}</AlertDescription>
      </Alert>
      <Button asChild className="self-start">
        {signedIn ? (
          <Link to={{ name: "overview" }}>{t("setup.overview")}<ChevronRight /></Link>
        ) : (
          <Link to={{ name: "login" }}><LogIn />{t("setup.signIn")}</Link>
        )}
      </Button>
    </div>
  );
}
