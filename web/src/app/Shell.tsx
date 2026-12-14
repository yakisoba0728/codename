import { useEffect, useRef, type ReactNode } from "react";
import { useI18n } from "../i18n/I18nProvider";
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

/** The signed-in layout: header with the exposure indicator, alerts, navigation, breadcrumbs, page. */
export function Shell({ route, location, title, nav, onToggleLocale, children }: Props) {
  const { t } = useI18n();
  const { access, orgs, currentOrg, signOut } = useAppContext();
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

  const orgSwitcher =
    orgs.length > 1 && currentOrg ? (
      <label className="shell__org">
        <span className="visually-hidden">{t("app.organization")}</span>
        <select
          value={currentOrg.metadata.uid}
          onChange={(event) => navigate({ name: "projects", params: { org: event.target.value } })}
        >
          {orgs.map((org) => (
            <option key={org.metadata.uid} value={org.metadata.uid}>
              {org.metadata.name}
            </option>
          ))}
        </select>
      </label>
    ) : null;

  return (
    <Frame
      mainRef={mainRef}
      onToggleLocale={onToggleLocale}
      header={
        <>
          {orgSwitcher}
          <ExposureIndicator access={access} />
          <button type="button" className="link" onClick={signOut}>
            {t("app.signOut")}
          </button>
        </>
      }
      banner={<InstanceAlerts access={access} />}
      nav={<Nav current={nav} org={currentOrg} />}
    >
      <Breadcrumbs route={route} orgs={orgs} />
      {children}
    </Frame>
  );
}
