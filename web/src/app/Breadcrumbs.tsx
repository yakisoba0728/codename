import type { Organization } from "../api/types";
import { Ident } from "../components/Ident";
import { useI18n } from "../i18n/I18nProvider";
import { Link } from "../router/Link";
import type { ParsedRoute } from "../router/routes";

/**
 * Organization → project → environment → app trail (final/05 §9). Only the
 * organization name is known to the shell; the other levels show their IDs
 * until the screens that load them pass names up.
 */
export function Breadcrumbs({ route, orgs }: { route: ParsedRoute; orgs: readonly Organization[] }) {
  const { t } = useI18n();
  const p = route.params as Partial<Record<string, string>>;
  if (!p.org) return null;
  const org = p.org;
  const orgName = orgs.find((o) => o.metadata.uid === org)?.metadata.name;
  const crumbs = [
    <Link key="org" to={{ name: "projects", params: { org } }}>
      {orgName ?? <Ident value={org} />}
    </Link>,
  ];
  if (p.project && p.env) {
    const env = { org, project: p.project, env: p.env };
    crumbs.push(
      <Link key="env" to={{ name: "environment", params: env }}>
        <Ident value={p.project} /> / <Ident value={p.env} />
      </Link>,
    );
    if (p.app) {
      crumbs.push(
        <Link key="app" to={{ name: "app", params: { ...env, app: p.app } }}>
          <Ident value={p.app} />
        </Link>,
      );
    }
  }
  return (
    <nav className="crumbs" aria-label={t("app.breadcrumb")}>
      <ol>
        {crumbs.map((crumb) => (
          <li key={crumb.key}>{crumb}</li>
        ))}
      </ol>
    </nav>
  );
}
