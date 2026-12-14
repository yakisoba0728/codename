import { useContext } from "react";
import { AppContext } from "../../app/AppContext";
import type { PageProps } from "../../app/page";
import { Command } from "../../components/Command";
import { PageHeader } from "../../components/PageHeader";
import { useI18n } from "../../i18n/I18nProvider";
import { Link } from "../../router/Link";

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
    <>
      <PageHeader title={t("screen.setup")} screen="SC-11" icon="book" description={t("setup.intro")} />
      <ol className="steps">
        <li>
          <p>{t("setup.stepInit")}</p>
          <Command>codename-server init</Command>
        </li>
        <li>
          <p>{t("setup.stepMfa")}</p>
        </li>
        <li>
          <p>{t("setup.stepRecovery")}</p>
        </li>
        <li>
          <p>{t("setup.stepPrivate")}</p>
        </li>
      </ol>
      <p className="note">{t("setup.afterLogin")}</p>
      {signedIn ? null : (
        <p>
          <Link to={{ name: "login" }}>{t("setup.signIn")}</Link>
        </p>
      )}
    </>
  );
}
