import { useRef, type ReactNode, type RefObject } from "react";
import { useI18n } from "../i18n/I18nProvider";
import { Link } from "../router/Link";

interface Props {
  /** Extra header content: organization switcher, exposure indicator, sign-out. */
  header?: ReactNode;
  /** Banners under the header (instance alerts). */
  banner?: ReactNode;
  /** Left navigation; omitted while signed out. */
  nav?: ReactNode;
  onToggleLocale: () => void;
  mainRef?: RefObject<HTMLElement | null>;
  children: ReactNode;
}

/**
 * Page frame shared by the signed-out pages and the signed-in shell. The skip
 * link is a button: a "#main" href would be read as a route by the hash router.
 */
export function Frame({ header, banner, nav, onToggleLocale, mainRef, children }: Props) {
  const { t, locale } = useI18n();
  const ownRef = useRef<HTMLElement>(null);
  const main = mainRef ?? ownRef;
  return (
    <div className={nav ? "shell" : "shell shell--public"}>
      <button type="button" className="skip-link" onClick={() => main.current?.focus()}>
        {t("app.skipToContent")}
      </button>
      <header className="shell__header">
        <Link className="shell__brand" to={{ name: "overview" }}>
          {t("app.name")}
        </Link>
        <div className="shell__tools">
          {header}
          <button type="button" className="link" lang={locale === "ko" ? "en" : "ko"} onClick={onToggleLocale}>
            {t("app.switchLanguage")}
          </button>
        </div>
      </header>
      {banner}
      <div className="shell__body">
        {nav}
        <main id="main" className="shell__main" tabIndex={-1} ref={main}>
          {children}
        </main>
      </div>
    </div>
  );
}
