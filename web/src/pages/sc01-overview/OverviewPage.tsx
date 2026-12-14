// SC-01 overview and inventory (docs/design/05-ux.md §9): connected servers
// and clusters, how many workload servers are Ready, the last observation,
// what needs attention and the next step. This is the reference screen: copy
// its shape (useApi → <AsyncContent> → small presentational parts built from
// src/components/ui, a pure summarizer, a test next to it) for the other screens.
import {
  Boxes,
  Building2,
  CircleCheck,
  Clock,
  LayoutDashboard,
  ListChecks,
  Server,
  ServerCog,
  ServerOff,
  ShieldCheck,
  TriangleAlert,
  type LucideIcon,
} from "lucide-react";
import { useId, type ReactNode } from "react";
import type { AccessStatus } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { DataTable } from "@/components/DataTable";
import { EmptyState } from "@/components/EmptyState";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
import { NextStep } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { Loading } from "@/components/Loading";
import { PartialNote } from "@/components/PartialNote";
import { PhaseBadge, ToneBadge } from "@/components/PhaseBadge";
import { ProblemCard } from "@/components/ProblemCard";
import { RefreshButton } from "@/components/RefreshButton";
import { Section } from "@/components/Section";
import { RowLink, TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code, Dash, YesNo } from "@/components/Values";
import { Card, CardDescription, CardFooter, CardHeader, CardTitle } from "@/components/ui/card";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cli, serverAddBody } from "@/lib/cli";
import { cn } from "@/lib/utils";
import { Link } from "@/router/Link";
import { filterQuery } from "../sc05-operations/operations";
import { OperationTable } from "../sc05-operations/OperationTable";
import { loadActivity, loadInventory, summarize, type AttentionItem, type OperationActivity, type OrgInventory } from "./inventory";

export function OverviewPage(_props: PageProps<"overview">) {
  const { client, orgs, access } = useAppContext();
  const { t } = useI18n();
  const inventory = useApi((signal) => loadInventory(client, orgs, signal), [client, orgs]);

  return (
    <>
      <PageHeader
        title={t("screen.overview")}
        screen="SC-01"
        icon={LayoutDashboard}
        description={t("app.readOnlyNote")}
        actions={<RefreshButton onClick={inventory.reload} />}
      />
      <AccessSummary access={access} />
      <AsyncContent
        state={inventory}
        isEmpty={(data) => data.length === 0}
        empty={<EmptyState icon={Building2}>{t("overview.emptyOrgs")}</EmptyState>}
      >
        {(data) => data.map((item) => <OrgSection key={item.org.metadata.uid} inventory={item} />)}
      </AsyncContent>
    </>
  );
}

function AccessSummary({ access }: { access: AccessStatus }) {
  const { t } = useI18n();
  return (
    <Section icon={ShieldCheck} title={t("access.title")} description={t("access.description")}>
      <Facts
        items={[
          [t("access.profile"), <Code>{access.accessProfile}</Code>],
          [t("access.origin"), <Ident value={access.managementOrigin} />],
          [t("access.tls"), <Code>{access.managementTlsTermination}</Code>],
          [t("access.adminMfa"), <YesNo value={access.adminMfaConfigured} />],
          [t("access.rateLimit"), <YesNo value={access.loginRateLimitEnabled} />],
          [t("access.isolation"), <Code>{access.isolationProfile}</Code>],
        ]}
      />
    </Section>
  );
}

function AttentionBadge({ count }: { count: number }) {
  const { t, formatNumber } = useI18n();
  if (count === 0) return null;
  return <ToneBadge tone="warn">{t("overview.attentionCount", { count: formatNumber(count) })}</ToneBadge>;
}

function OrgSection({ inventory }: { inventory: OrgInventory }) {
  const { t, formatNumber } = useI18n();
  const id = useId();
  const summary = summarize(inventory);
  const orgId = inventory.org.metadata.uid;
  const empty = summary.servers.total === 0 && summary.clusters.total === 0;

  return (
    <section className="flex flex-col gap-4" aria-labelledby={id}>
      <div className="flex items-center gap-2 pt-2">
        <Building2 className="size-4 text-muted-foreground" />
        <h2 id={id} className="text-lg font-semibold tracking-tight">
          {t("overview.inventoryOf", { name: inventory.org.metadata.name })}
        </h2>
      </div>
      {empty ? (
        <EmptyState
          icon={ServerOff}
          command={cli.serverAdd({ org: orgId })}
          example={{ file: "server.json", body: serverAddBody() }}
        >
          {t("overview.emptyInventory")}
        </EmptyState>
      ) : (
        <>
          <ul className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
            <StatCard
              icon={Server}
              label={t("overview.servers")}
              hint={t("overview.serversHint")}
              badge={<AttentionBadge count={summary.servers.attention} />}
            >
              <TextLink to={{ name: "servers", params: { org: orgId } }}>
                {t("overview.readyOfTotal", {
                  ready: formatNumber(summary.servers.ready),
                  total: formatNumber(summary.servers.total),
                })}
              </TextLink>
            </StatCard>
            <StatCard
              icon={Boxes}
              label={t("overview.clusters")}
              hint={t("overview.clustersHint")}
              badge={<AttentionBadge count={summary.clusters.attention} />}
            >
              <TextLink to={{ name: "servers", params: { org: orgId } }}>
                {t("overview.readyOfTotal", {
                  ready: formatNumber(summary.clusters.ready),
                  total: formatNumber(summary.clusters.total),
                })}
              </TextLink>
            </StatCard>
            <StatCard icon={ServerCog} label={t("overview.workloadReady")} hint={t("overview.workloadHint")}>
              {formatNumber(summary.servers.workloadReady)}
            </StatCard>
            <StatCard icon={Clock} label={t("overview.lastSeen")} hint={t("overview.lastSeenHint")} small>
              <Time value={summary.lastSeenAt} mode="both" className="flex-col gap-y-1" />
            </StatCard>
          </ul>
          {summary.complete ? null : (
            <PartialNote>{t("app.partialCount", { count: formatNumber(summary.counted) })}</PartialNote>
          )}
          {summary.servers.workloadReady > 0 ? (
            <NextStep command={cli.specApply({ org: orgId })}>{t("overview.nextDeploy")}</NextStep>
          ) : (
            <NextStep icon={ServerCog}>{t("overview.noWorkload")}</NextStep>
          )}
          <AttentionTable orgId={orgId} items={summary.attention} />
          <RecentOperations orgId={orgId} />
        </>
      )}
    </section>
  );
}

/** Recent operations of one organization; its own request, so a failure leaves the inventory alone. */
function RecentOperations({ orgId }: { orgId: string }) {
  const { client } = useAppContext();
  const { t } = useI18n();
  const activity = useApi((signal) => loadActivity(client, orgId, signal), [client, orgId]);
  if (activity.status === "loading") return <Loading />;
  if (activity.status === "error") {
    return (
      <Section icon={ListChecks} title={t("overview.recentTitle")} level={3}>
        <ProblemCard error={activity.error} onRetry={activity.reload} />
      </Section>
    );
  }
  if (activity.data.recent.length === 0) {
    return (
      <p className="flex items-center gap-2 text-sm text-muted-foreground">
        <ListChecks className="size-4" />
        {t("overview.noRecent")}
      </p>
    );
  }
  return (
    <OperationTable
      compact
      items={activity.data.recent}
      title={t("overview.recentTitle")}
      description={t("overview.recentHint")}
      aside={<RecentAside orgId={orgId} activity={activity.data} />}
    />
  );
}

function RecentAside({ orgId, activity }: { orgId: string; activity: OperationActivity }) {
  const { t, formatNumber } = useI18n();
  const count = activity.failingMore ? `${formatNumber(activity.failing)}+` : formatNumber(activity.failing);
  return (
    <>
      {activity.failing > 0 ? (
        <Link to={{ name: "operations", query: filterQuery({ org: orgId, app: undefined, group: "attention" }) }}>
          <ToneBadge tone="bad">{t("overview.failingCount", { count })}</ToneBadge>
        </Link>
      ) : null}
      <TextLink to={{ name: "operations", query: { org: orgId } }} className="text-sm">
        {t("overview.allOperations")}
      </TextLink>
    </>
  );
}

interface StatProps {
  icon: LucideIcon;
  label: string;
  /** One line under the number: what it counts. */
  hint: string;
  badge?: ReactNode;
  /** Smaller value text for long values such as a timestamp. */
  small?: boolean;
  children: ReactNode;
}

/** One summary number (shadcn dashboard section-cards). */
function StatCard({ icon: Icon, label, hint, badge, small = false, children }: StatProps) {
  return (
    <li className="min-w-0">
      <Card className="@container/card h-full gap-3 bg-linear-to-t from-primary/5 to-card py-5 shadow-xs dark:bg-card">
        <CardHeader className="px-5">
          <CardDescription className="flex items-center gap-2">
            <Icon className="size-4" />
            {label}
          </CardDescription>
          <CardTitle
            className={cn(
              "font-semibold tabular-nums",
              small ? "text-base leading-snug" : "text-2xl @[250px]/card:text-3xl",
            )}
          >
            {children}
          </CardTitle>
        </CardHeader>
        <CardFooter className="mt-auto flex-col items-start gap-2 px-5 text-xs text-muted-foreground">
          {badge}
          {hint}
        </CardFooter>
      </Card>
    </li>
  );
}

function AttentionTable({ orgId, items }: { orgId: string; items: readonly AttentionItem[] }) {
  const { t } = useI18n();
  if (items.length === 0) {
    return (
      <p className="flex items-center gap-2 text-sm text-muted-foreground">
        <CircleCheck className="size-4 text-success" />
        {t("overview.noAttention")}
      </p>
    );
  }
  return (
    <Section
      icon={TriangleAlert}
      title={t("overview.attentionTitle")}
      description={t("overview.attentionHint")}
      count={items.length}
      level={3}
      flush
    >
      <DataTable
        caption={t("overview.attentionTitle")}
        minWidth="min-w-[52rem]"
        columns={[
          { label: t("overview.colName") },
          { label: t("overview.colPhase") },
          { label: t("overview.colKind") },
          { label: t("overview.colCondition") },
          { label: t("overview.colLastSeen") },
          { label: t("overview.colNext"), hidden: true },
        ]}
      >
        {items.map((item) => {
          const to =
            item.kind === "server"
              ? ({ name: "server", params: { org: orgId, server: item.uid } } as const)
              : ({ name: "cluster", params: { org: orgId, cluster: item.uid } } as const);
          return (
            <TableRow key={`${item.kind}:${item.uid}`}>
              <TableCell className="font-medium">
                <TextLink to={to}>
                  <UntrustedText text={item.name} source={item.kind} />
                </TextLink>
              </TableCell>
              <TableCell>
                <PhaseBadge phase={item.phase} />
              </TableCell>
              <TableCell className="text-muted-foreground">
                {item.kind === "server" ? t("overview.kindServer") : t("overview.kindCluster")}
              </TableCell>
              <TableCell className="whitespace-normal">
                {item.condition ? (
                  <span className="flex min-w-48 flex-col gap-0.5">
                    <Code muted className="text-xs">
                      {item.condition.type}
                    </Code>
                    <UntrustedText text={item.condition.message ?? item.condition.reason} source="condition" />
                  </span>
                ) : (
                  <Dash />
                )}
              </TableCell>
              <TableCell className="text-muted-foreground">
                <Time value={item.lastSeenAt} mode="relative" />
              </TableCell>
              <TableCell className="text-right">
                <RowLink to={to}>{item.kind === "server" ? t("overview.openServer") : t("overview.openCluster")}</RowLink>
              </TableCell>
            </TableRow>
          );
        })}
      </DataTable>
    </Section>
  );
}
