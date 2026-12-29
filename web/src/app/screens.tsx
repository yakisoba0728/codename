// Route → page table. Every route in src/router/routes.ts has one entry; the
// screen ID ties it to docs/design/05-ux.md §9.
import { lazy, type ComponentType } from "react";
import { Button } from "../components/ui/button";
import { useI18n } from "../i18n/I18nProvider";
import type { MessageKey } from "../i18n/messages";
import { Loading } from "../components/Loading";
import { OverviewPage } from "../pages/sc01-overview/OverviewPage";
import { SetupGuidePage } from "../pages/sc11-setup/SetupGuidePage";
import type { RouteName } from "../router/routes";
import type { PageProps } from "./page";

// Each route entry is a fixed import. A failed chunk can be retried by
// refreshing the app after an upgrade without losing the navigation shell.
function PageLoadError() {
  const ko = useI18n().locale === "ko";
  return (
    <div role="alert" className="grid justify-items-start gap-3 rounded-xl border p-5">
      <p>{ko ? "화면을 불러오지 못했습니다. 연결을 확인하고 페이지를 새로 고치세요." :
        "The screen could not be loaded. Check your connection and refresh the page."}</p>
      <Button variant="outline" type="button" onClick={() => window.location.reload()}>
        {ko ? "페이지 새로 고침" : "Refresh page"}
      </Button>
    </div>
  );
}

function screen<P extends object>(load: () => Promise<ComponentType<P>>) {
  return lazy(async () => {
    try {
      return { default: await load() };
    } catch {
      return { default: PageLoadError };
    }
  });
}

const workloads = () => import("./views/workloads");
const EnvironmentPage = screen(async () => (await workloads()).EnvironmentPage);
const ProjectsPage = screen(async () => (await workloads()).ProjectsPage);
const AppPage = screen(async () => (await workloads()).AppPage);
const ReleasePage = screen(async () => (await workloads()).ReleasePage);
const ClusterPage = screen(async () => (await workloads()).ClusterPage);
const ServerPage = screen(async () => (await workloads()).ServerPage);
const ServersPage = screen(async () => (await workloads()).ServersPage);

const activity = () => import("./views/activity");
const OperationPage = screen(async () => (await activity()).OperationPage);
const OperationsPage = screen(async () => (await activity()).OperationsPage);
const LogsPage = screen(async () => (await activity()).LogsPage);
const ChangePlanPage = screen(async () => (await activity()).ChangePlanPage);
const ApprovalsPage = screen(async () => (await activity()).ApprovalsPage);
const ApprovalPage = screen(async () => (await activity()).ApprovalPage);

const settings = () => import("./views/settings");
const DomainsPage = screen(async () => (await settings()).DomainsPage);
const TunnelsPage = screen(async () => (await settings()).TunnelsPage);
const TunnelPage = screen(async () => (await settings()).TunnelPage);
const BackupsPage = screen(async () => (await settings()).BackupsPage);
const SecurityPage = screen(async () => (await settings()).SecurityPage);
const MembersPage = screen(async () => (await import("./views/members")).MembersPage);
export const SharedProjects = screen(async () => (await import("./views/members")).SharedProjects);
const AuditPage = screen(async () => (await settings()).AuditPage);
const SecretsPage = screen(async () => (await settings()).SecretsPage);
const NotificationsPage = screen(async () => (await settings()).NotificationsPage);

export type NavKey = "overview" | "projects" | "infrastructure" | "tunnels" | "operations" | "approvals" | "security" | "members" | "audit" | "secrets" | "notifications" | "backups" | "setup";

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
  members: { screen: "SC-07", title: "screen.members", nav: "members", page: MembersPage },
  audit: { screen: "SC-07", title: "screen.audit", nav: "audit", page: AuditPage },
  secrets: { screen: null, title: "screen.secrets", nav: "secrets", page: SecretsPage },
  notifications: { screen: null, title: "screen.notifications", nav: "notifications", page: NotificationsPage },
};
