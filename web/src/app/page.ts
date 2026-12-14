import type { Query, RouteName, RouteParams } from "../router/routes";

/** Props every routed page receives. Parameters are decoded path segments. */
export interface PageProps<N extends RouteName> {
  params: RouteParams<N>;
  query: Query;
}
