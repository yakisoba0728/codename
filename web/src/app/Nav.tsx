import type { Organization } from "../api/types";
import { useI18n } from "../i18n/I18nProvider";
import { Link } from "../router/Link";
import type { RouteRef } from "../router/routes";
import type { NavKey } from "./screens";

/**
 * Left navigation (final/05 §9: overview, projects, infrastructure,
 * operations; settings arrives with SC-07 in v0.3).
 */
export function Nav({ current, org }: { current: NavKey | null; org: Organization | undefined }) {
  const { t } = useI18n();
  const orgId = org?.metadata.uid;
  const items: [NavKey, string, RouteRef | undefined][] = [
    ["overview", t("nav.overview"), { name: "overview" }],
    ["projects", t("nav.projects"), orgId ? { name: "projects", params: { org: orgId } } : undefined],
    ["infrastructure", t("nav.infrastructure"), orgId ? { name: "servers", params: { org: orgId } } : undefined],
    ["operations", t("nav.operations"), { name: "operations", query: orgId ? { org: orgId } : {} }],
    ["setup", t("nav.setup"), { name: "setup" }],
  ];
  return (
    <nav className="shell__nav" aria-label={t("app.mainNav")}>
      <ul>
        {items.map(([key, label, to]) =>
          to ? (
            <li key={key}>
              <Link to={to} aria-current={key === current ? "page" : undefined}>
                {label}
              </Link>
            </li>
          ) : null,
        )}
      </ul>
    </nav>
  );
}
