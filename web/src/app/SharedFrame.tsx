import type { ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { ProblemCard } from "@/components/ProblemCard";
import { TextLink } from "@/components/TextLink";
import { useI18n } from "@/i18n/I18nProvider";
import { useAppContext } from "./AppContext";
import { ExposureIndicator } from "./ExposureIndicator";
import { Frame } from "./Frame";

// The account controls remain usable even if loading the membership
// module fails. The administration shell would start unrelated reads.
export function SharedFrame({ onToggleLocale, children }: { onToggleLocale: () => void; children: ReactNode }) {
  const { t } = useI18n();
  const { access, orgs, signOut, signingOut, signOutError } = useAppContext();
  return (
    <Frame onToggleLocale={onToggleLocale}>
      <div className="flex w-full min-w-0 max-w-4xl flex-col gap-5">
        <div className="flex flex-wrap items-center gap-3">
          <ExposureIndicator access={access} />
          {orgs.length > 0 ? <TextLink to={{ name: "overview" }}>{t("nav.overview")}</TextLink> : null}
          <Button className="ml-auto" type="button" variant="outline" disabled={signingOut} onClick={signOut}>
            {t("app.signOut")}
          </Button>
        </div>
        {signOutError !== undefined ? <ProblemCard error={signOutError} onRetry={signOut} /> : null}
        {children}
      </div>
    </Frame>
  );
}
