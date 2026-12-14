// Hash routes (ruling web-ui-v02 R-2): the control plane serves only
// index.html and hashed assets, so every screen is addressable as #/… with no
// server-side fallback. Add a screen by adding its pattern here and its page
// to src/app/screens.tsx; the parameter types follow from the pattern.
export const ROUTES = {
  overview: "/",
  login: "/login",
  setup: "/setup",
  projects: "/orgs/:org/projects",
  environment: "/orgs/:org/projects/:project/envs/:env",
  app: "/orgs/:org/projects/:project/envs/:env/apps/:app",
  release: "/orgs/:org/projects/:project/envs/:env/apps/:app/releases/:release",
  logs: "/orgs/:org/projects/:project/envs/:env/apps/:app/logs",
  servers: "/orgs/:org/servers",
  server: "/orgs/:org/servers/:server",
  cluster: "/orgs/:org/clusters/:cluster",
  operations: "/operations",
  operation: "/operations/:operation",
  changePlan: "/change-plans/:plan",
  // v0.3 read-only screens (SC-07, SC-12, SC-13, SC-14) and org settings.
  approvals: "/orgs/:org/approvals",
  approval: "/orgs/:org/approvals/:approval",
  domains: "/orgs/:org/projects/:project/envs/:env/domains",
  tunnels: "/orgs/:org/tunnels",
  tunnel: "/orgs/:org/tunnels/:tunnel",
  backups: "/backups",
  security: "/orgs/:org/security",
  audit: "/orgs/:org/audit",
  secrets: "/orgs/:org/secrets",
  notifications: "/orgs/:org/notifications",
} as const;

export type RouteName = keyof typeof ROUTES;

type ParamNames<P extends string> = P extends `${string}:${infer Name}/${infer Rest}`
  ? Name | ParamNames<`/${Rest}`>
  : P extends `${string}:${infer Name}`
    ? Name
    : never;

export type RouteParams<N extends RouteName> = { readonly [K in ParamNames<(typeof ROUTES)[N]>]: string };

export type Query = Readonly<Record<string, string>>;

/** A matched location. */
export type Route = { [N in RouteName]: { name: N; params: RouteParams<N>; query: Query } }[RouteName];

export type ParsedRoute = Route | { name: "notFound"; path: string; params: Record<string, never>; query: Query };

/** What a link or navigate() points at; `params` is required exactly when the pattern has parameters. */
export type RouteRef = {
  [N in RouteName]: { name: N; query?: Query } & ([ParamNames<(typeof ROUTES)[N]>] extends [never]
    ? { params?: undefined }
    : { params: RouteParams<N> });
}[RouteName];

const COMPILED = (Object.entries(ROUTES) as [RouteName, string][]).map(([name, pattern]) => ({
  name,
  segments: pattern.split("/").filter(Boolean),
}));

/** Parses location.hash ("#/orgs/a/servers?x=1"). Unknown or malformed paths are notFound. */
export function parseRoute(hash: string): ParsedRoute {
  const raw = hash.replace(/^#/, "") || "/";
  const queryAt = raw.indexOf("?");
  const pathPart = queryAt < 0 ? raw : raw.slice(0, queryAt);
  const query: Record<string, string> = {};
  if (queryAt >= 0) {
    for (const [key, value] of new URLSearchParams(raw.slice(queryAt + 1))) {
      if (!(key in query)) query[key] = value;
    }
  }
  const notFound: ParsedRoute = { name: "notFound", path: raw, params: {}, query };
  if (!pathPart.startsWith("/")) return notFound;

  let parts: string[];
  try {
    parts = pathPart.split("/").filter(Boolean).map(decodeURIComponent);
  } catch {
    return notFound;
  }
  for (const { name, segments } of COMPILED) {
    if (segments.length !== parts.length) continue;
    const params: Record<string, string> = {};
    const matched = segments.every((segment, i) => {
      const part = parts[i] as string;
      if (segment.startsWith(":")) {
        if (part === "") return false;
        params[segment.slice(1)] = part;
        return true;
      }
      return segment === part;
    });
    if (matched) return { name, params, query } as Route;
  }
  return notFound;
}

/** Builds "#/…" for a route. Parameters are percent-encoded per segment. */
export function href(ref: RouteRef): string {
  const params = (ref.params ?? {}) as Record<string, string>;
  const path = ROUTES[ref.name]
    .split("/")
    .map((segment) => (segment.startsWith(":") ? encodeURIComponent(params[segment.slice(1)] ?? "") : segment))
    .join("/");
  const search = new URLSearchParams(Object.entries(ref.query ?? {}).filter(([, v]) => v !== "")).toString();
  return `#${path || "/"}${search ? `?${search}` : ""}`;
}
