import { useEffect, useRef, type ReactNode } from "react";
import { BrandMark, Icon } from "../components/Icon";
import { Ident } from "../components/Ident";
import { useI18n } from "../i18n/I18nProvider";
import { Link } from "../router/Link";
import { navigate } from "../router/navigation";
import type { ParsedRoute } from "../router/routes";
import { useAppContext } from "./AppContext";
import { Breadcrumbs } from "./Breadcrumbs";
import { ExposureIndicator } from "./ExposureIndicator";
import { Frame } from "./Frame";
import { InstanceAlerts } from "./InstanceAlerts";
import { Nav } from "./Nav";
import type { NavKey } from "./screens";

interface Props {
  route: ParsedRoute;
  /** Key that changes on every navigation (the hash). */
  location: string;
  title: string;
  nav: NavKey | null;
  onToggleLocale: () => void;
  children: ReactNode;
}

/** The signed-in layout: sidebar, top bar with the trail and exposure indicator, alerts, page panel. */
export function Shell({ route, location, title, nav, onToggleLocale, children }: Props) {
  const { t } = useI18n();
  const { access, orgs, currentOrg, session, signOut } = useAppContext();
  const mainRef = useRef<HTMLElement>(null);
  const first = useRef(true);

  useEffect(() => {
    document.title = `${title} · ${t("app.name")}`;
  }, [title, t]);

  // Move focus to the new page's heading after navigation, so keyboard and
  // screen-reader users start at the content (not on the first load).
  useEffect(() => {
    if (first.current) {
      first.current = false;
      return;
    }
    const heading = mainRef.current?.querySelector<HTMLElement>("h1");
    (heading ?? mainRef.current)?.focus();
  }, [location]);

  let org: ReactNode = null;
  if (orgs.length > 1 && currentOrg) {
    org = (
      <label className="org-switcher">
        <span className="visually-hidden">{t("app.organization")}</span>
        <select
          value={currentOrg.metadata.uid}
          onChange={(event) => navigate({ name: "projects", params: { org: event.target.value } })}
        >
          {orgs.map((o) => (
            <option key={o.metadata.uid} value={o.metadata.uid}>
              {o.metadata.name}
            </option>
          ))}
        </select>
        <Icon name="chevronsUpDown" />
      </label>
    );
  } else if (currentOrg) {
    org = (
      <p className="org-static">
        <Icon name="folder" />
        {currentOrg.metadata.name}
      </p>
    );
  }

  return (
    <Frame
      mainRef={mainRef}
      onToggleLocale={onToggleLocale}
      sidebar={
        <>
          <Link className="sidebar__brand" to={{ name: "overview" }}>
            <BrandMark size={26} />
            {t("app.name")}
          </Link>
          {org}
          <Nav current={nav} org={currentOrg} />
          <div className="sidebar__footer">
            <span className="avatar">
              <Icon name="user" />
            </span>
            <p className="account">
              <strong>{t("app.account")}</strong>
              <Ident value={session.subjectRef} />
            </p>
            <button type="button" className="ghost icon-button" onClick={signOut} title={t("app.signOut")}>
              <Icon name="logOut" />
              <span className="visually-hidden">{t("app.signOut")}</span>
            </button>
          </div>
        </>
      }
      crumbs={<Breadcrumbs route={route} orgs={orgs} title={title} />}
      tools={<ExposureIndicator access={access} />}
      banner={<InstanceAlerts access={access} />}
    >
      {children}
    </Frame>
  );
}
