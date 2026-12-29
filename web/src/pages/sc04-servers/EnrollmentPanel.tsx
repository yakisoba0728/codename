import { useState } from "react";
import { ChevronDown, Fingerprint } from "lucide-react";
import type { Cluster, Schemas, Server } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import { AsyncContent } from "@/components/AsyncContent";
import { DataTable } from "@/components/DataTable";
import { Ident } from "@/components/Ident";
import { NextStep } from "@/components/NextStep";
import { PartialNote } from "@/components/PartialNote";
import { PhaseBadge, ToneBadge } from "@/components/PhaseBadge";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionBody, SectionNote } from "@/components/Section";
import { TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code } from "@/components/Values";
import { Button } from "@/components/ui/button";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cli } from "@/lib/cli";
import { inventoryText } from "./inventoryText";
import { enrollmentOrder, loadEnrollments } from "./servers";
import { EnrollmentDecision } from "./EnrollmentDecision";

interface Props {
  org: string;
  servers: readonly Server[];
  clusters: readonly Cluster[];
}

export function EnrollmentPanel(props: Props) {
  const { locale } = useI18n();
  const copy = inventoryText[locale];
  const [open, setOpen] = useState(false);
  return (
    <Section icon={Fingerprint} title={copy.enrollment} description={copy.enrollmentHint} flush
      aside={
        <Button type="button" size="icon-sm" variant="outline" aria-label={copy.enrollment} aria-expanded={open} onClick={() => setOpen(!open)}>
          <ChevronDown className={open ? "rotate-180" : undefined} />
        </Button>
      }>
      {open ? <EnrollmentList {...props} /> : null}
    </Section>
  );
}

function EnrollmentList({ org, servers, clusters }: Props) {
  const { client } = useAppContext();
  const { t, locale, formatNumber } = useI18n();
  const copy = inventoryText[locale];
  const requests = useApi((signal) => loadEnrollments(client, org, signal), [client, org]);
  const targets = new Map([...servers, ...clusters].filter((item) => item.metadata.org === org)
    .map((item) => [item.metadata.uid, item]));
  return (
    <>
      <SectionBody>
        <NextStep command={cli.enrollmentList({ org })}>{copy.enrollmentCli}</NextStep>
        <div><RefreshButton onClick={requests.reload} /></div>
      </SectionBody>
      <AsyncContent state={requests}>
        {({ items, complete }) => (
          <>
            {!complete ? <SectionBody><PartialNote>{t("app.partialCount", { count: formatNumber(items.length) })}</PartialNote></SectionBody> : null}
            {items.length === 0 ? <SectionBody><SectionNote>{copy.enrollmentEmpty}</SectionNote></SectionBody> : (
              <DataTable caption={copy.enrollment} minWidth="min-w-[46rem]" columns={[
                { label: copy.target }, { label: t("servers.colPhase") }, { label: copy.expires }, { label: copy.fingerprint },
              ]}>
                {enrollmentOrder(items, Date.now()).map(({ request, overdue }) => {
                  const { uid, kind } = request.targetRef;
                  const target = targets.get(uid);
                  const name = target?.kind === kind ? target.metadata.name : undefined;
                  const to = kind === "Server" ? { name: "server", params: { org, server: uid } } as const
                    : { name: "cluster", params: { org, cluster: uid } } as const;
                  return (
                    <TableRow key={request.uid}>
                      <TableCell>
                        <TextLink to={to}>{name ? <UntrustedText text={name} source={kind} /> : <Ident value={uid} />}</TextLink>
                        <div className="text-xs text-muted-foreground">{copy.request} <Ident value={request.uid} /></div>
                      </TableCell>
                      <TableCell>
                        <PhaseBadge phase={request.phase} />
                        {overdue ? <ToneBadge tone="warn">{copy.expired}</ToneBadge> : null}
                      </TableCell>
                      <TableCell><Time value={request.expiresAt} mode="both" /></TableCell>
                      <TableCell className="min-w-60 whitespace-normal">
                        <Code className="break-all">{request.fingerprint}</Code>
                        {request.identityQuarantine ? <Quarantine incident={request.identityQuarantine} /> : null}
                        {target?.kind === kind && target.status.phase === "Pending" && request.phase === "Pending" && !overdue ? (
                          <EnrollmentDecision key={request.uid + "/" + request.generation} request={request} org={org} reload={requests.reload} />
                        ) : null}
                      </TableCell>
                    </TableRow>
                  );
                })}
              </DataTable>
            )}
          </>
        )}
      </AsyncContent>
    </>
  );
}

function Quarantine({ incident }: { incident: Schemas["AgentIdentityQuarantine"] }) {
  const { locale } = useI18n();
  const copy = inventoryText[locale];
  return (
    <div className="mt-2 flex flex-col gap-1 text-xs">
      <span className="text-warning">{copy.quarantine}</span>
      <span>{copy.incident} <Code className="break-all">{incident.incidentId}</Code></span>
      <Time value={incident.detectedAt} mode="both" />
      {([["previous", incident.previousConnection], ["incoming", incident.incomingConnection]] as const).map(([key, connection]) => (
        <div key={key}>
          {copy[key]} <Ident value={typeof connection.remoteAddress === "string" ? connection.remoteAddress : undefined} />
          <div><Code className="break-all">{connection.certificateFingerprint}</Code></div>
        </div>
      ))}
    </div>
  );
}
