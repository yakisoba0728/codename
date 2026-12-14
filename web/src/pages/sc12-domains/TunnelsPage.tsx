// SC-12 tunnel list (docs/design/05-ux.md §9, §6.3): provider, connector state
// and last check of the organization's tunnels, with a link to each one.
import { Cable, PlugZap } from "lucide-react";
import type { PageProps } from "@/app/page";
import { useAppContext } from "@/app/AppContext";
import { AsyncContent } from "@/components/AsyncContent";
import { DataTable } from "@/components/DataTable";
import { EmptyState } from "@/components/EmptyState";
import { Ident } from "@/components/Ident";
import { NextStep } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { PartialNote } from "@/components/PartialNote";
import { PhaseBadge, ToneBadge } from "@/components/PhaseBadge";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionNote } from "@/components/Section";
import { RowLink, TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Dash } from "@/components/Values";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cn } from "@/lib/utils";
import { domainCli } from "./commands";
import { providerName } from "./parts";
import { isRotating, loadTunnels, sortTunnels } from "./tunnels";

export function TunnelsPage({ params }: PageProps<"tunnels">) {
  const { client } = useAppContext();
  const { t, formatNumber } = useI18n();
  const org = params.org;
  const view = useApi((signal) => loadTunnels(client, org, signal), [client, org]);

  return (
    <>
      <PageHeader
        title={t("screen.tunnels")}
        screen="SC-12"
        icon={Cable}
        description={t("tunnels.description")}
        actions={<RefreshButton onClick={view.reload} />}
      />
      <AsyncContent
        state={view}
        isEmpty={(data) => data.tunnels.items.length === 0}
        empty={
          <EmptyState icon={PlugZap} command={domainCli.tunnelConnect(org)}>
            {t("tunnels.empty")}
          </EmptyState>
        }
      >
        {(data) => {
          const rows = sortTunnels(data.tunnels.items);
          return (
            <>
              <NextStep command={domainCli.tunnelConnect(org)}>{t("tunnels.nextConnect")}</NextStep>
              {data.tunnels.complete ? null : (
                <PartialNote>{t("app.partialCount", { count: formatNumber(rows.length) })}</PartialNote>
              )}
              <Section icon={Cable} title={t("tunnels.listTitle")} description={t("tunnels.listHint")} count={rows.length} flush>
                <DataTable
                  caption={t("tunnels.listTitle")}
                  minWidth="min-w-[52rem]"
                  columns={[
                    { label: t("tunnels.colName") },
                    { label: t("tunnels.colProvider") },
                    { label: t("tunnels.colPhase") },
                    { label: t("tunnels.colConnectors"), align: "right" },
                    { label: t("tunnels.colGroup") },
                    { label: t("tunnels.colChecked") },
                    { label: t("tunnels.open"), hidden: true },
                  ]}
                >
                  {rows.map((tunnel) => {
                    const account = data.accounts.get(tunnel.spec.providerAccountRef);
                    const to = { name: "tunnel", params: { org, tunnel: tunnel.metadata.uid } } as const;
                    return (
                      <TableRow key={tunnel.metadata.uid} className={cn(tunnel.status.phase === "Deleted" && "opacity-70")}>
                        <TableCell>
                          <TextLink to={to} className="font-medium">
                            <UntrustedText text={tunnel.metadata.name} source="tunnel" />
                          </TextLink>
                        </TableCell>
                        <TableCell>
                          {account ? (
                            providerName(account.spec.type)
                          ) : (
                            <span className="text-muted-foreground">{t("tunnels.providerUnknown")}</span>
                          )}
                        </TableCell>
                        <TableCell>
                          <span className="flex flex-wrap items-center gap-1.5">
                            <PhaseBadge phase={tunnel.status.phase} />
                            {isRotating(tunnel) ? <ToneBadge tone="progress">{t("tunnels.rotating")}</ToneBadge> : null}
                          </span>
                        </TableCell>
                        <TableCell className="text-right tabular-nums">
                          {tunnel.status.connectorCount === undefined ? <Dash /> : formatNumber(tunnel.status.connectorCount)}
                        </TableCell>
                        <TableCell>
                          <Ident value={tunnel.spec.groupRef} />
                        </TableCell>
                        <TableCell className="text-muted-foreground">
                          <Time value={tunnel.status.lastCheckedAt} mode="relative" />
                        </TableCell>
                        <TableCell className="text-right">
                          <RowLink to={to}>{t("tunnels.open")}</RowLink>
                        </TableCell>
                      </TableRow>
                    );
                  })}
                </DataTable>
              </Section>
              {rows.some((r) => r.status.phase === "Deleted") ? (
                <SectionNote className="text-xs">{t("tunnels.history")}</SectionNote>
              ) : null}
            </>
          );
        }}
      </AsyncContent>
    </>
  );
}
