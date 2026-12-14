import { useRef, type ReactNode, type RefObject } from "react";
import { BrandMark, Icon } from "../components/Icon";
import { useI18n } from "../i18n/I18nProvider";
import { Link } from "../router/Link";
import { useTheme } from "./theme";

interface Props {
  /** Left sidebar (brand, organization, navigation, account); omitted while signed out. */
  sidebar?: ReactNode;
  /** Start of the top bar: the breadcrumb trail. */
  crumbs?: ReactNode;
  /** End of the top bar, before the theme and language switches: the exposure indicator. */
  tools?: ReactNode;
  /** Banners under the top bar (instance alerts). */
  banner?: ReactNode;
  onToggleLocale: () => void;
  mainRef?: RefObject<HTMLElement | null>;
  children: ReactNode;
}

/**
 * Page frame shared by the signed-out pages and the signed-in shell. The skip
 * link is a button: a "#main" href would be read as a route by the hash router.
 */
export function Frame({ sidebar, crumbs, tools, banner, onToggleLocale, mainRef, children }: Props) {
  const { t, locale } = useI18n();
  const { theme, toggle } = useTheme();
  const ownRef = useRef<HTMLElement>(null);
  const main = mainRef ?? ownRef;

  const switches = (
    <>
      <button
        type="button"
        className="ghost icon-button"
        onClick={toggle}
        title={theme === "dark" ? t("app.themeLight") : t("app.themeDark")}
      >
        <Icon name={theme === "dark" ? "sun" : "moon"} />
        <span className="visually-hidden">{theme === "dark" ? t("app.themeLight") : t("app.themeDark")}</span>
      </button>
      <button type="button" className="ghost" lang={locale === "ko" ? "en" : "ko"} onClick={onToggleLocale}>
        <Icon name="globe" />
        {t("app.switchLanguage")}
      </button>
    </>
  );
  const skip = (
    <button type="button" className="skip-link" onClick={() => main.current?.focus()}>
      {t("app.skipToContent")}
    </button>
  );

  if (!sidebar) {
    return (
      <div className="public">
        {skip}
        <header className="topbar">
          <Link className="sidebar__brand" to={{ name: "overview" }}>
            <BrandMark size={24} />
            {t("app.name")}
          </Link>
          <div className="topbar__tools">{switches}</div>
        </header>
        <main id="main" className="public__main" tabIndex={-1} ref={main}>
          {children}
        </main>
      </div>
    );
  }

  return (
    <div className="app">
      {skip}
      <aside className="sidebar">
        <div className="sidebar__inner">{sidebar}</div>
      </aside>
      <div className="app__main">
        <header className="topbar">
          {crumbs}
          <div className="topbar__tools">
            {tools}
            {switches}
          </div>
        </header>
        {banner}
        <div className="content">
          <main id="main" className="panel" tabIndex={-1} ref={main}>
            <div className="panel__inner">{children}</div>
          </main>
        </div>
      </div>
    </div>
  );
}
