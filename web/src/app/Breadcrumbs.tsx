import { Building2 } from "lucide-react";
import { Fragment, useEffect, useState, type ReactNode } from "react";
import type { ApiClient } from "@/api/client";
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
import { useAppContext } from "./AppContext";

// ---------------------------------------------------------------------------
// Names of the objects in the trail

/**
 * Names already read, per API client (one client per session, so signing in
 * again starts empty). A name is read once per ID; a failed read is not
 * kept, so the next screen that needs it tries again.
 */
const NAMES = new WeakMap<ApiClient, Map<string, Promise<string | undefined>>>();
const RESOLVED = new WeakMap<ApiClient, Map<string, string>>();

function readName(client: ApiClient, key: string, load: () => Promise<{ metadata: { name: string } }>): Promise<string | undefined> {
  let pending = NAMES.get(client);
  if (!pending) NAMES.set(client, (pending = new Map()));
  let resolved = RESOLVED.get(client);
  if (!resolved) RESOLVED.set(client, (resolved = new Map()));
  const known = pending.get(key);
  if (known) return known;
  const done = resolved;
  const all = pending;
  const promise = load().then(
    (object) => {
      done.set(key, object.metadata.name);
      return object.metadata.name;
    },
    () => {
      all.delete(key);
      return undefined;
    },
  );
  all.set(key, promise);
  return promise;
}

/** The object's name once known; undefined while loading or when it cannot be read (the trail then shows the ID). */
function useName(key: string | undefined, load: (client: ApiClient) => Promise<{ metadata: { name: string } }>): string | undefined {
  const { client } = useAppContext();
  const cached = key === undefined ? undefined : RESOLVED.get(client)?.get(key);
  const [loaded, setLoaded] = useState<{ key: string; name: string | undefined } | undefined>(undefined);
  useEffect(() => {
    if (key === undefined || cached !== undefined) return;
    let live = true;
    readName(client, key, () => load(client)).then((name) => {
      if (live) setLoaded({ key, name });
    });
    return () => {
      live = false;
    };
    // `load` is built from the same IDs as `key`, so `key` stands for it here.
  }, [client, key, cached]);
  return cached ?? (loaded !== undefined && loaded.key === key ? loaded.name : undefined);
}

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

  const projectName = useName(org && project ? `project:${project}` : undefined, (client) =>
    client.get("/api/v1/organizations/{orgId}/projects/{projectId}", { path: { orgId: org ?? "", projectId: project ?? "" } }),
  );
  const envName = useName(org && project && env ? `env:${env}` : undefined, (client) =>
    client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}", {
      path: { orgId: org ?? "", projectId: project ?? "", environmentId: env ?? "" },
    }),
  );
  const appName = useName(org && project && env && app ? `app:${app}` : undefined, (client) =>
    client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}", {
      path: { orgId: org ?? "", projectId: project ?? "", environmentId: env ?? "", appId: app ?? "" },
    }),
  );
  const serverName = useName(org && server ? `server:${server}` : undefined, (client) =>
    client.get("/api/v1/organizations/{orgId}/servers/{serverId}", { path: { orgId: org ?? "", serverId: server ?? "" } }),
  );
  const clusterName = useName(org && cluster ? `cluster:${cluster}` : undefined, (client) =>
    client.get("/api/v1/organizations/{orgId}/clusters/{clusterId}", { path: { orgId: org ?? "", clusterId: cluster ?? "" } }),
  );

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
