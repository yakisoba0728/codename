// Route → page table. Every route in src/router/routes.ts has one entry; the
// screen ID ties it to docs/design/05-ux.md §9.
import type { ComponentType } from "react";
import type { MessageKey } from "../i18n/messages";
import { Loading } from "../components/Loading";
import { OverviewPage } from "../pages/sc01-overview/OverviewPage";
import { EnvironmentPage } from "../pages/sc02-projects/EnvironmentPage";
import { ProjectsPage } from "../pages/sc02-projects/ProjectsPage";
import { AppPage } from "../pages/sc03-app/AppPage";
import { ReleasePage } from "../pages/sc03-app/ReleasePage";
import { ClusterPage } from "../pages/sc04-servers/ClusterPage";
import { ServerPage } from "../pages/sc04-servers/ServerPage";
import { ServersPage } from "../pages/sc04-servers/ServersPage";
import { OperationPage } from "../pages/sc05-operations/OperationPage";
import { OperationsPage } from "../pages/sc05-operations/OperationsPage";
import { LogsPage } from "../pages/sc06-logs/LogsPage";
import { ChangePlanPage } from "../pages/sc08-change-plan/ChangePlanPage";
import { SetupGuidePage } from "../pages/sc11-setup/SetupGuidePage";
import { ApprovalsPage } from "../pages/sc14-approvals/ApprovalsPage";
import { ApprovalPage } from "../pages/sc14-approvals/ApprovalPage";
import { DomainsPage } from "../pages/sc12-domains/DomainsPage";
import { TunnelsPage } from "../pages/sc12-domains/TunnelsPage";
import { TunnelPage } from "../pages/sc12-domains/TunnelPage";
import { BackupsPage } from "../pages/sc13-backups/BackupsPage";
import { SecurityPage } from "../pages/sc07-security/SecurityPage";
import { AuditPage } from "../pages/sc07-security/AuditPage";
import { SecretsPage } from "../pages/settings-secrets/SecretsPage";
import { NotificationsPage } from "../pages/settings-notifications/NotificationsPage";
import type { RouteName } from "../router/routes";
import type { PageProps } from "./page";

export type NavKey = "overview" | "projects" | "infrastructure" | "tunnels" | "operations" | "approvals" | "security" | "audit" | "secrets" | "notifications" | "backups" | "setup";

export interface ScreenDef<N extends RouteName> {
  /** Screen ID in docs/design/05-ux.md §9, or null for pages outside that list. */
  screen: string | null;
  title: MessageKey;
  /** Which navigation entry is current on this screen. */
  nav: NavKey | null;
  page: ComponentType<PageProps<N>>;
}

/**
 * App renders LoginPage itself while signed out (it needs the session, not
 * the signed-in context) and sends #/login to the overview after sign-in;
 * this placeholder covers the moment in between.
 */
const LoginRedirect: ComponentType<PageProps<"login">> = () => <Loading />;

export const SCREENS: { readonly [N in RouteName]: ScreenDef<N> } = {
  overview: { screen: "SC-01", title: "screen.overview", nav: "overview", page: OverviewPage },
  login: { screen: null, title: "screen.login", nav: null, page: LoginRedirect },
  setup: { screen: "SC-11", title: "screen.setup", nav: "setup", page: SetupGuidePage },
  projects: { screen: "SC-02", title: "screen.projects", nav: "projects", page: ProjectsPage },
  environment: { screen: "SC-02", title: "screen.environment", nav: "projects", page: EnvironmentPage },
  app: { screen: "SC-03", title: "screen.app", nav: "projects", page: AppPage },
  release: { screen: "SC-03", title: "screen.release", nav: "projects", page: ReleasePage },
  logs: { screen: "SC-06", title: "screen.logs", nav: "projects", page: LogsPage },
  servers: { screen: "SC-04", title: "screen.servers", nav: "infrastructure", page: ServersPage },
  server: { screen: "SC-04", title: "screen.server", nav: "infrastructure", page: ServerPage },
  cluster: { screen: "SC-04", title: "screen.cluster", nav: "infrastructure", page: ClusterPage },
  operations: { screen: "SC-05", title: "screen.operations", nav: "operations", page: OperationsPage },
  operation: { screen: "SC-05", title: "screen.operation", nav: "operations", page: OperationPage },
  changePlan: { screen: "SC-08", title: "screen.changePlan", nav: "operations", page: ChangePlanPage },
  approvals: { screen: "SC-14", title: "screen.approvals", nav: "approvals", page: ApprovalsPage },
  approval: { screen: "SC-14", title: "screen.approval", nav: "approvals", page: ApprovalPage },
  domains: { screen: "SC-12", title: "screen.domains", nav: "projects", page: DomainsPage },
  tunnels: { screen: "SC-12", title: "screen.tunnels", nav: "tunnels", page: TunnelsPage },
  tunnel: { screen: "SC-12", title: "screen.tunnel", nav: "tunnels", page: TunnelPage },
  backups: { screen: "SC-13", title: "screen.backups", nav: "backups", page: BackupsPage },
  security: { screen: "SC-07", title: "screen.security", nav: "security", page: SecurityPage },
  audit: { screen: "SC-07", title: "screen.audit", nav: "audit", page: AuditPage },
  secrets: { screen: null, title: "screen.secrets", nav: "secrets", page: SecretsPage },
  notifications: { screen: null, title: "screen.notifications", nav: "notifications", page: NotificationsPage },
};
