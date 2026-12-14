// Mock handlers for the v0.3 read-only screens: approvals. Register routes with the
// route() function api.ts passes in (same contract as the routes in api.ts)
// and keep this module's demo data here, not in fixtures.ts, so screens can be
// built in parallel. Read shared IDs from ../fixtures (ID, KINDS) if needed.
import type { RouteFn } from "../api";

export function register(route: RouteFn): void {
  void route;
}
