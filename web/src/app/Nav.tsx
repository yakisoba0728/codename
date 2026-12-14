import type { Organization } from "../api/types";
import { Icon, type IconName } from "../components/Icon";
import { useI18n } from "../i18n/I18nProvider";
import type { MessageKey } from "../i18n/messages";
import { Link } from "../router/Link";
import type { RouteRef } from "../router/routes";
import type { NavKey } from "./screens";

interface Item {
  key: NavKey;
  label: MessageKey;
  icon: IconName;
  to: RouteRef | undefined;
}

/**
 * Sidebar navigation (final/05 §9: overview, projects, infrastructure,
 * operations; settings arrives with SC-07 in v0.3), grouped under headings.
 */
export function Nav({ current, org }: { current: NavKey | null; org: Organization | undefined }) {
  const { t } = useI18n();
  const orgId = org?.metadata.uid;
  const groups: [MessageKey, Item[]][] = [
    [
      "nav.groupHome",
      [
        { key: "overview", label: "nav.overview", icon: "home", to: { name: "overview" } },
        {
          key: "projects",
          label: "nav.projects",
          icon: "folder",
          to: orgId ? { name: "projects", params: { org: orgId } } : undefined,
        },
      ],
    ],
    [
      "nav.infrastructure",
      [
        {
          key: "infrastructure",
          label: "screen.servers",
          icon: "server",
          to: orgId ? { name: "servers", params: { org: orgId } } : undefined,
        },
      ],
    ],
    [
      "nav.operations",
      [
        {
          key: "operations",
          label: "screen.operations",
          icon: "activity",
          to: { name: "operations", query: orgId ? { org: orgId } : {} },
        },
      ],
    ],
    ["nav.groupHelp", [{ key: "setup", label: "nav.setup", icon: "book", to: { name: "setup" } }]],
  ];
  return (
    <nav className="nav" aria-label={t("app.mainNav")}>
      {groups.map(([heading, items]) => (
        <div key={heading} className="nav__group">
          <p className="nav__heading">{t(heading)}</p>
          <ul>
            {items.map(({ key, label, icon, to }) =>
              to ? (
                <li key={key}>
                  <Link to={to} aria-current={key === current ? "page" : undefined}>
                    <Icon name={icon} />
                    {t(label)}
                  </Link>
                </li>
              ) : null,
            )}
          </ul>
        </div>
      ))}
    </nav>
  );
}
