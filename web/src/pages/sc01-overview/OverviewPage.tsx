// SC-01 overview and inventory (docs/design/05-ux.md §9): connected servers
// and clusters, how many workload servers are Ready, the last observation,
// what needs attention and the next step. This is the reference screen: copy
// its shape (useApi → <AsyncContent> → small presentational parts built from
// src/components/ui, a pure summarizer, a test next to it) for the other screens.
import {
  Boxes,
  Building2,
  ChevronRight,
  CircleCheck,
  CircleMinus,
  Clock,
  LayoutDashboard,
  RefreshCw,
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
import { EmptyState } from "@/components/EmptyState";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
import { NextStep } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { PhaseBadge } from "@/components/PhaseBadge";
import { Time } from "@/components/Time";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardAction, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from "@/components/ui/card";
import {
  Table,
  TableBody,
  TableCaption,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cn } from "@/lib/utils";
import { Link } from "@/router/Link";
import { loadInventory, summarize, type AttentionItem, type OrgInventory } from "./inventory";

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
        actions={
          <Button type="button" variant="outline" size="sm" onClick={inventory.reload}>
            <RefreshCw />
            {t("app.refresh")}
          </Button>
        }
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

/** A yes/no fact with an icon, so the answer does not rely on color. */
function YesNo({ value }: { value: boolean }) {
  const { t } = useI18n();
  const Icon = value ? CircleCheck : CircleMinus;
  return (
    <span className={cn("inline-flex items-center gap-1.5", value ? "text-success" : "text-warning")}>
      <Icon className="size-4" />
      {value ? t("app.yes") : t("app.no")}
    </span>
  );
}

function AccessSummary({ access }: { access: AccessStatus }) {
  const { t } = useI18n();
  const id = useId();
  return (
    <section aria-labelledby={id}>
      <Card className="gap-5">
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <ShieldCheck className="size-4 text-muted-foreground" />
            <h2 id={id}>{t("access.title")}</h2>
          </CardTitle>
          <CardDescription>{t("access.description")}</CardDescription>
        </CardHeader>
        <CardContent>
          <Facts
            items={[
              [t("access.profile"), <code className="font-mono">{access.accessProfile}</code>],
              [t("access.origin"), <Ident value={access.managementOrigin} />],
              [t("access.tls"), <code className="font-mono">{access.managementTlsTermination}</code>],
              [t("access.adminMfa"), <YesNo value={access.adminMfaConfigured} />],
              [t("access.rateLimit"), <YesNo value={access.loginRateLimitEnabled} />],
              [t("access.isolation"), <code className="font-mono">{access.isolationProfile}</code>],
            ]}
          />
        </CardContent>
      </Card>
    </section>
  );
}

function AttentionBadge({ count }: { count: number }) {
  const { t, formatNumber } = useI18n();
  if (count === 0) return null;
  return (
    <Badge variant="outline" className="border-warning/40 bg-warning/10 text-warning">
      <TriangleAlert />
      {t("overview.attentionCount", { count: formatNumber(count) })}
    </Badge>
  );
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
        <EmptyState icon={ServerOff} command="codename server add">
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
              <Link to={{ name: "servers", params: { org: orgId } }} className="underline-offset-4 hover:underline">
                {t("overview.readyOfTotal", {
                  ready: formatNumber(summary.servers.ready),
                  total: formatNumber(summary.servers.total),
                })}
              </Link>
            </StatCard>
            <StatCard
              icon={Boxes}
              label={t("overview.clusters")}
              hint={t("overview.clustersHint")}
              badge={<AttentionBadge count={summary.clusters.attention} />}
            >
              {t("overview.readyOfTotal", {
                ready: formatNumber(summary.clusters.ready),
                total: formatNumber(summary.clusters.total),
              })}
            </StatCard>
            <StatCard icon={ServerCog} label={t("overview.workloadReady")} hint={t("overview.workloadHint")}>
              {formatNumber(summary.servers.workloadReady)}
            </StatCard>
            <StatCard icon={Clock} label={t("overview.lastSeen")} hint={t("overview.lastSeenHint")} small>
              <Time value={summary.lastSeenAt} />
            </StatCard>
          </ul>
          {summary.complete ? null : (
            <p className="text-sm text-muted-foreground">
              {t("app.partialCount", { count: formatNumber(summary.counted) })}
            </p>
          )}
          {summary.servers.workloadReady > 0 ? (
            <NextStep command="codename app deploy">{t("overview.nextDeploy")}</NextStep>
          ) : (
            <NextStep icon={ServerCog}>{t("overview.noWorkload")}</NextStep>
          )}
          <AttentionTable orgId={orgId} items={summary.attention} />
        </>
      )}
    </section>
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
  const { t, formatNumber } = useI18n();
  if (items.length === 0) {
    return (
      <p className="flex items-center gap-2 text-sm text-muted-foreground">
        <CircleCheck className="size-4 text-success" />
        {t("overview.noAttention")}
      </p>
    );
  }
  return (
    <Card className="gap-0 overflow-hidden py-0">
      <CardHeader className="border-b px-5 py-4 [.border-b]:pb-4">
        <CardTitle className="flex items-center gap-2">
          <TriangleAlert className="size-4 text-warning" />
          {t("overview.attentionTitle")}
        </CardTitle>
        <CardDescription>{t("overview.attentionHint")}</CardDescription>
        <CardAction>
          <Badge variant="secondary" className="tabular-nums">
            {formatNumber(items.length)}
          </Badge>
        </CardAction>
      </CardHeader>
      <Table>
        <TableCaption className="sr-only">{t("overview.attentionTitle")}</TableCaption>
        <TableHeader className="bg-muted/40">
          <TableRow className="hover:bg-transparent">
            <TableHead scope="col" className="pl-5 text-muted-foreground">
              {t("overview.colName")}
            </TableHead>
            <TableHead scope="col" className="text-muted-foreground">
              {t("overview.colKind")}
            </TableHead>
            <TableHead scope="col" className="text-muted-foreground">
              {t("overview.colPhase")}
            </TableHead>
            <TableHead scope="col" className="text-muted-foreground">
              {t("overview.colCondition")}
            </TableHead>
            <TableHead scope="col" className="text-muted-foreground">
              {t("overview.colLastSeen")}
            </TableHead>
            <TableHead scope="col" className="pr-5 text-right text-muted-foreground">
              {t("overview.colNext")}
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {items.map((item) => (
            <TableRow key={`${item.kind}:${item.uid}`}>
              <TableCell className="py-3 pl-5 font-medium">{item.name}</TableCell>
              <TableCell className="text-muted-foreground">
                {item.kind === "server" ? t("overview.kindServer") : t("overview.kindCluster")}
              </TableCell>
              <TableCell>
                <PhaseBadge phase={item.phase} />
              </TableCell>
              <TableCell className="whitespace-normal">
                {item.condition ? (
                  <span className="flex min-w-40 flex-col gap-0.5" title={item.condition.message}>
                    <code className="font-mono text-xs text-muted-foreground">{item.condition.type}</code>
                    <span>{item.condition.message ?? item.condition.reason}</span>
                  </span>
                ) : (
                  <span className="text-muted-foreground">—</span>
                )}
              </TableCell>
              <TableCell className="text-muted-foreground tabular-nums">
                <Time value={item.lastSeenAt} />
              </TableCell>
              <TableCell className="pr-5 text-right">
                <Button asChild variant="ghost" size="sm">
                  {item.kind === "server" ? (
                    <Link to={{ name: "server", params: { org: orgId, server: item.uid } }}>
                      {t("overview.openServer")}
                      <ChevronRight />
                    </Link>
                  ) : (
                    <Link to={{ name: "cluster", params: { org: orgId, cluster: item.uid } }}>
                      {t("overview.openCluster")}
                      <ChevronRight />
                    </Link>
                  )}
                </Button>
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </Card>
  );
}
