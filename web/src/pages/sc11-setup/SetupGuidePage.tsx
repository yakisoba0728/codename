import { BookOpen, Info, LogIn } from "lucide-react";
import { useContext } from "react";
import { AppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { Command } from "@/components/Command";
import { PageHeader } from "@/components/PageHeader";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { useI18n } from "@/i18n/I18nProvider";
import type { MessageKey } from "@/i18n/messages";
import { cli } from "@/lib/cli";
import { Link } from "@/router/Link";

const STEPS: readonly { text: MessageKey; command?: string }[] = [
  { text: "setup.stepInit", command: cli.serverInit() },
  { text: "setup.stepMfa" },
  { text: "setup.stepRecovery" },
  { text: "setup.stepPrivate" },
];

/**
 * SC-11 as a static guide (ruling web-ui-v02 R-3). It must not call any API:
 * the bootstrap operations exist only on the install host's Unix socket, and
 * a web request before the first admin exists has no authenticated subject.
 * Status after sign-in comes from getAccess in the shell, not from here.
 */
export function SetupGuidePage(_props: PageProps<"setup">) {
  const { t } = useI18n();
  // Signed in, the shell already shows the access state; the sign-in link is for visitors.
  const signedIn = useContext(AppContext) !== null;
  return (
    <div className="flex w-full max-w-3xl flex-col gap-6">
      <PageHeader title={t("screen.setup")} screen="SC-11" icon={BookOpen} description={t("setup.intro")} />
      <Card className="py-2">
        <CardContent className="px-0">
          <ol className="divide-y">
            {STEPS.map(({ text, command }, index) => (
              <li key={text} className="flex gap-4 px-6 py-5">
                <span
                  aria-hidden="true"
                  className="flex size-7 shrink-0 items-center justify-center rounded-full border bg-muted text-sm font-semibold tabular-nums"
                >
                  {index + 1}
                </span>
                <div className="flex min-w-0 flex-col gap-3 pt-0.5">
                  <p className="text-sm leading-relaxed">{t(text)}</p>
                  {command ? <Command className="self-start">{command}</Command> : null}
                </div>
              </li>
            ))}
          </ol>
        </CardContent>
      </Card>
      <Alert role="note" className="border-info/30 bg-info/5 [&>svg]:text-info">
        <Info />
        <AlertDescription>{t("setup.afterLogin")}</AlertDescription>
      </Alert>
      {signedIn ? null : (
        <div>
          <Button asChild>
            <Link to={{ name: "login" }}>
              <LogIn />
              {t("setup.signIn")}
            </Link>
          </Button>
        </div>
      )}
    </div>
  );
}
