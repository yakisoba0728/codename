import { Building2 } from "lucide-react";
import { Fragment, type ReactNode } from "react";
import type { Organization } from "@/api/types";
import { Ident } from "@/components/Ident";
import { UntrustedText } from "@/components/UntrustedText";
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
import type { ParsedRoute, RouteRef } from "@/router/routes";
import { useAppName, useClusterName, useEnvName, useProjectName, useServerName } from "./names";

// ---------------------------------------------------------------------------
// The trail

interface Crumb {
  key: string;
  to: RouteRef;
  label: ReactNode;
}

function Named({ name, id, source }: { name: string | undefined; id: string; source: string }) {
  return name === undefined ? <Ident value={id} className="max-w-[16ch]" /> : <UntrustedText text={name} source={source} truncate className="max-w-[24ch]" />;
}

/**
 * Organization → project → environment → app trail (final/05 §9), or
 * organization → servers and clusters → server or cluster. Each level shows
 * the object's name (read once and kept for the session), or its ID until
 * the name is known. The object the screen shows ends the trail; a screen
 * inside it (a release, the logs) ends with its title. On narrow screens
 * only the last item stays.
 */
export function Breadcrumbs({ route, orgs, title }: { route: ParsedRoute; orgs: readonly Organization[]; title: string }) {
  const { t } = useI18n();
  const p = route.params as Partial<Record<string, string>>;
  const { org, project, env, app, server, cluster } = p;

  const projectName = useProjectName(org, project);
  const envName = useEnvName(org, project, env);
  const appName = useAppName(org, project, env, app);
  const serverName = useServerName(org, server);
  const clusterName = useClusterName(org, cluster);

  const crumbs: Crumb[] = [];
  if (org) {
    const orgName = orgs.find((o) => o.metadata.uid === org)?.metadata.name;
    crumbs.push({
      key: "org",
      to: { name: "projects", params: { org } },
      label: (
        <>
          <Building2 className="size-3.5 shrink-0" />
          {orgName === undefined ? <Ident value={org} className="max-w-[16ch]" /> : <UntrustedText text={orgName} source="organization" truncate className="max-w-[24ch]" />}
        </>
      ),
    });
    if (project && env) {
      crumbs.push({
        key: "project",
        to: { name: "projects", params: { org } },
        label: <Named name={projectName} id={project} source="project" />,
      });
      const envParams = { org, project, env };
      crumbs.push({
        key: "env",
        to: { name: "environment", params: envParams },
        label: <Named name={envName} id={env} source="environment" />,
      });
      if (app) {
        crumbs.push({
          key: "app",
          to: { name: "app", params: { ...envParams, app } },
          label: <Named name={appName} id={app} source="application" />,
        });
      }
    }
    if (server || cluster) {
      crumbs.push({ key: "servers", to: { name: "servers", params: { org } }, label: t("screen.servers") });
      if (server) {
        crumbs.push({
          key: "server",
          to: { name: "server", params: { org, server } },
          label: <Named name={serverName} id={server} source="server" />,
        });
      }
      if (cluster) {
        crumbs.push({
          key: "cluster",
          to: { name: "cluster", params: { org, cluster } },
          label: <Named name={clusterName} id={cluster} source="cluster" />,
        });
      }
    }
  }

  // The screen of the last object (an environment, an app, a server) is that object: it ends the trail.
  const endsWithObject =
    (route.name === "environment" || route.name === "app" || route.name === "server" || route.name === "cluster") &&
    crumbs.length > 0;
  const links = endsWithObject ? crumbs.slice(0, -1) : crumbs;
  const current = endsWithObject ? crumbs[crumbs.length - 1]?.label : title;

  return (
    <Breadcrumb aria-label={t("app.breadcrumb")} className="min-w-0">
      <BreadcrumbList className="flex-nowrap">
        {links.map((crumb) => (
          <Fragment key={crumb.key}>
            <BreadcrumbItem className="hidden min-w-0 md:inline-flex">
              <BreadcrumbLink asChild className="inline-flex min-w-0 items-center gap-1.5">
                <Link to={crumb.to}>{crumb.label}</Link>
              </BreadcrumbLink>
            </BreadcrumbItem>
            <BreadcrumbSeparator className="hidden md:block" />
          </Fragment>
        ))}
        <BreadcrumbItem className="min-w-0">
          <BreadcrumbPage className="inline-flex min-w-0 items-center truncate font-medium">{current}</BreadcrumbPage>
        </BreadcrumbItem>
      </BreadcrumbList>
    </Breadcrumb>
  );
}
