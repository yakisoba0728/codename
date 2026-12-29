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
  FolderKanban,
  LayoutDashboard,
  Server,
  ServerCog,
  ServerOff,
  ShieldCheck,
  TriangleAlert,
  type LucideIcon,
} from "lucide-react";
import { useEffect, useId, useMemo, useState, type ReactNode } from "react";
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
import { PartialNote } from "@/components/PartialNote";
import { PhaseBadge, ToneBadge } from "@/components/PhaseBadge";
import { ProblemCard } from "@/components/ProblemCard";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionBody } from "@/components/Section";
import { HeaderLink, RowLink, TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code, Dash, YesNo } from "@/components/Values";
import { Button } from "@/components/ui/button";
import { Card, CardDescription, CardFooter, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cli, serverAddBody } from "@/lib/cli";
import { cn } from "@/lib/utils";
import { overviewCopy } from "./copy";
import {
  createActivityReader, filterAttention, inventorySections, loadInventory, summarize,
  type ActivityReader, type AttentionItem, type InventorySummary, type OrgInventory,
} from "./inventory";
import { createMetricHistory, type Observation } from "./metrics";
import { RecentOperations } from "./RecentOperations";
import { ServerMetrics } from "./ServerMetrics";
import { canWatch, watchServers } from "./watchServers";

export function OverviewPage(_props: PageProps<"overview">) {
  const { client, orgs, orgsComplete, access, session, currentOrg } = useAppContext();
  const { t } = useI18n();
  const readActivity = useMemo(() => createActivityReader(client), [client]);
  // Explicit refreshes may extend a series, navigation and scope changes never do.
  const record = useMemo(createMetricHistory, [client, session, orgs, currentOrg?.metadata.uid, access.managementOrigin]);
  const inventory = useApi(async (signal) => {
    const sections = inventorySections(await loadInventory(client, orgs, signal));
    signal.throwIfAborted();
    return sections.map(({ inventory, summary }) => ({
      inventory, summary, observations: record(inventory.org.metadata.uid, inventory.servers.items),
    }));
  }, [record]);

  return (
    <>
      <PageHeader
        title={t("screen.overview")}
        screen="SC-01"
        icon={LayoutDashboard}
        description={t("app.readOnlyNote")}
        actions={<RefreshButton onClick={inventory.reload} />}
      />
      {orgsComplete ? null : <PartialNote>{t("app.orgsPartial")}</PartialNote>}
      <AsyncContent
        state={inventory}
        isEmpty={(data) => orgsComplete && data.length === 0}
        empty={<EmptyState icon={Building2}>{t("overview.emptyOrgs")}</EmptyState>}
      >
        {(data) => <InventorySections initial={data} record={record} retry={inventory.reload} readActivity={readActivity} />}
      </AsyncContent>
      <AccessSummary access={access} />
    </>
  );
}

interface InventorySection {
  inventory: OrgInventory;
  summary: InventorySummary;
  observations: Observation[];
}

function InventorySections({ initial, record, retry, readActivity }: {
  initial: InventorySection[];
  record: ReturnType<typeof createMetricHistory>;
  retry: () => void;
  readActivity: ActivityReader;
}) {
  const { client } = useAppContext();
  const [sections, setSections] = useState(initial);
  const [watched, setWatched] = useState<string>();
  useEffect(() => {
    if (!watched) return;
    return watchServers(client, watched, (servers) => {
      const observations = record(watched, servers.items);
      // Update the existing section in place in the ordering. A background
      // read should not move another organization out from under the reader.
      setSections((current) => current.map((section) => {
        if (section.inventory.org.metadata.uid !== watched) return section;
        const inventory = { ...section.inventory, servers };
        return { inventory, summary: summarize(inventory), observations };
      }));
      if (!canWatch(servers)) setWatched(undefined);
    });
  }, [client, record, watched]);

  return sections.map((section) => {
    const id = section.inventory.org.metadata.uid;
    return (
      <OrgSection
        key={id}
        {...section}
        retry={retry}
        readActivity={readActivity}
        watching={watched === id}
        onWatch={(enabled) => setWatched(enabled ? id : undefined)}
      />
    );
  });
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

function OrgSection({ inventory, summary, observations, retry, readActivity, watching, onWatch }: InventorySection & {
  retry: () => void;
  readActivity: ActivityReader;
  watching: boolean;
  onWatch: (enabled: boolean) => void;
}) {
  const { t, locale, formatNumber } = useI18n();
  const copy = overviewCopy[locale];
  const id = useId();
  const { servers, clusters } = inventory;
  const orgId = inventory.org.metadata.uid;
  const empty = summary.servers.total === 0 && summary.clusters.total === 0;

  return (
    <section className="flex flex-col gap-4" aria-labelledby={id}>
      <div className="flex flex-wrap items-center gap-2 pt-2">
        <Building2 className="size-4 text-muted-foreground" />
        <h2 id={id} className="min-w-0 text-lg font-semibold tracking-tight [overflow-wrap:anywhere]">
          {t("overview.inventoryOf", { name: inventory.org.metadata.name })}
        </h2>
        <div className="ml-auto flex flex-wrap gap-2">
          <HeaderLink to={{ name: "projects", params: { org: orgId } }} icon={FolderKanban}>{t("screen.projects")}</HeaderLink>
          <HeaderLink to={{ name: "servers", params: { org: orgId } }} icon={Server}>{t("screen.servers")}</HeaderLink>
        </div>
      </div>
      {summary.complete ? null : <PartialNote>{copy.partial}</PartialNote>}
      {([["servers", servers], ["clusters", clusters]] as const).map(([kind, list]) => {
        const label = t(`overview.${kind}`);
        if (list.failure) {
          return (
            <div key={kind} className="flex flex-col gap-2">
              <span className="text-sm font-medium">{label}</span>
              <ProblemCard error={list.failure.error} headingLevel={3} onRetry={retry} />
            </div>
          );
        }
        return list.complete ? null : (
          <PartialNote key={kind}>{label} · {t("app.partialCount", { count: formatNumber(list.items.length) })}</PartialNote>
        );
      })}
      {empty && summary.complete ? (
        <EmptyState
          icon={ServerOff}
          command={cli.serverAdd({ org: orgId })}
          example={{ file: "server.json", body: serverAddBody() }}
        >
          {t("overview.emptyInventory")}
        </EmptyState>
      ) : empty ? null : (
        <>
          <ul className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
            <StatCard
              icon={Server}
              label={t("overview.servers")}
              hint={servers.complete ? t("overview.serversHint") : copy.counted}
              badge={<AttentionBadge count={summary.servers.attention} />}
            >
              <TextLink to={{ name: "servers", params: { org: orgId } }}>
                {!servers.complete && !summary.servers.total ? <Dash /> : t("overview.readyOfTotal", {
                  ready: formatNumber(summary.servers.ready),
                  total: formatNumber(summary.servers.total),
                })}
              </TextLink>
            </StatCard>
            <StatCard
              icon={Boxes}
              label={t("overview.clusters")}
              hint={clusters.complete ? t("overview.clustersHint") : copy.counted}
              badge={<AttentionBadge count={summary.clusters.attention} />}
            >
              <TextLink to={{ name: "servers", params: { org: orgId } }}>
                {!clusters.complete && !summary.clusters.total ? <Dash /> : t("overview.readyOfTotal", {
                  ready: formatNumber(summary.clusters.ready),
                  total: formatNumber(summary.clusters.total),
                })}
              </TextLink>
            </StatCard>
            <StatCard icon={ServerCog} label={t("overview.workloadReady")} hint={servers.complete ? t("overview.workloadHint") : copy.counted}>
              <TextLink to={{ name: "servers", params: { org: orgId } }}>
                {!servers.complete && !summary.servers.total ? <Dash /> : formatNumber(summary.servers.workloadReady)}
              </TextLink>
            </StatCard>
            <StatCard icon={Clock} label={t("overview.lastSeen")} hint={servers.complete ? t("overview.lastSeenHint") : copy.counted} small>
              <Time value={summary.lastSeenAt} mode="both" className="flex-col gap-y-1" />
            </StatCard>
          </ul>
          <AttentionTable orgId={orgId} items={summary.attention} complete={summary.complete} />
          {observations.length ? (
            <ServerMetrics
              rows={observations}
              available={canWatch(servers)}
              watching={watching}
              onWatch={onWatch}
            />
          ) : null}
          <RecentOperations orgId={orgId} read={readActivity} />
          {summary.servers.workloadReady > 0 ? (
            <NextStep command={cli.specApply({ org: orgId })}>{t("overview.nextDeploy")}</NextStep>
          ) : (
            <NextStep icon={ServerCog}>
              {servers.complete ? t("overview.noWorkload") : copy.noWorkload}{" "}
              <TextLink to={{ name: "servers", params: { org: orgId } }}>{t("screen.servers")}</TextLink>
            </NextStep>
          )}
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

const ATTENTION_BATCH = 10;

function AttentionTable({ orgId, items, complete }: { orgId: string; items: readonly AttentionItem[]; complete: boolean }) {
  const { t, locale, formatNumber } = useI18n();
  const copy = overviewCopy[locale];
  const [shown, setShown] = useState(ATTENTION_BATCH);
  const [query, setQuery] = useState("");
  const matches = useMemo(() => filterAttention(items, query), [items, query]);
  if (items.length === 0) {
    if (!complete) return <PartialNote>{copy.noAttention}</PartialNote>;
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
      {items.length > ATTENTION_BATCH ? (
        <SectionBody className="flex-row flex-wrap items-center gap-3 border-b py-3">
          <Input
            className="max-w-md"
            type="search"
            autoComplete="off"
            aria-label={copy.search}
            placeholder={copy.search}
            value={query}
            onChange={(event) => { setQuery(event.currentTarget.value); setShown(ATTENTION_BATCH); }}
          />
          <span className="text-sm text-muted-foreground" role="status">
            {matches.length ? copy.showing(formatNumber(Math.min(shown, matches.length)), formatNumber(matches.length)) : copy.noMatches}
          </span>
        </SectionBody>
      ) : null}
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
        {matches.slice(0, shown).map((item) => {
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
      {shown < matches.length ? (
        <SectionBody className="items-center border-t py-3">
          <Button type="button" size="sm" variant="outline" onClick={() => setShown(shown + ATTENTION_BATCH)}>
            {copy.showMore(formatNumber(Math.min(ATTENTION_BATCH, matches.length - shown)))}
          </Button>
        </SectionBody>
      ) : null}
    </Section>
  );
}
