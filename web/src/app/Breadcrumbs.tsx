import { Building2 } from "lucide-react";
import { Fragment, type ReactElement } from "react";
import type { Organization } from "@/api/types";
import { Ident } from "@/components/Ident";
import {
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbLink,
  BreadcrumbList,
  BreadcrumbPage,
  BreadcrumbSeparator,
} from "@/components/ui/breadcrumb";
import { useI18n } from "@/i18n/I18nProvider";
import { Link } from "@/router/Link";
import type { ParsedRoute } from "@/router/routes";

/**
 * Organization → project → environment → app trail (final/05 §9), ending in
 * the current screen. Only the organization name is known to the shell; the
 * other levels show their IDs until the screens that load them pass names up.
 * On narrow screens only the current screen stays.
 */
export function Breadcrumbs({ route, orgs, title }: { route: ParsedRoute; orgs: readonly Organization[]; title: string }) {
  const { t } = useI18n();
  const p = route.params as Partial<Record<string, string>>;
  const links: ReactElement[] = [];
  if (p.org) {
    const org = p.org;
    const orgName = orgs.find((o) => o.metadata.uid === org)?.metadata.name;
    links.push(
      <Link key="org" to={{ name: "projects", params: { org } }}>
        <Building2 className="size-3.5" />
        {orgName ?? <Ident value={org} />}
      </Link>,
    );
    if (p.project && p.env) {
      const env = { org, project: p.project, env: p.env };
      links.push(
        <Link key="env" to={{ name: "environment", params: env }}>
          <Ident value={p.project} /> / <Ident value={p.env} />
        </Link>,
      );
      if (p.app) {
        links.push(
          <Link key="app" to={{ name: "app", params: { ...env, app: p.app } }}>
            <Ident value={p.app} />
          </Link>,
        );
      }
    }
  }
  return (
    <Breadcrumb aria-label={t("app.breadcrumb")} className="min-w-0">
      <BreadcrumbList className="flex-nowrap">
        {links.map((link) => (
          <Fragment key={link.key}>
            <BreadcrumbItem className="hidden md:inline-flex">
              <BreadcrumbLink asChild className="inline-flex items-center gap-1.5">
                {link}
              </BreadcrumbLink>
            </BreadcrumbItem>
            <BreadcrumbSeparator className="hidden md:block" />
          </Fragment>
        ))}
        <BreadcrumbItem className="min-w-0">
          <BreadcrumbPage className="truncate font-medium">{title}</BreadcrumbPage>
        </BreadcrumbItem>
      </BreadcrumbList>
    </Breadcrumb>
  );
}
