// Parts the SC-04 server and cluster pages share: role badges, the capability
// table, the exclusion list and the CLI next steps.
import { useState } from "react";
import { ShieldCheck, TriangleAlert } from "lucide-react";
import { DataTable } from "@/components/DataTable";
import { NextStep, NextSteps as NextStepList } from "@/components/NextStep";
import { Section, SectionBody, SectionNote } from "@/components/Section";
import { UntrustedText } from "@/components/UntrustedText";
import { Code, Dash, YesNo } from "@/components/Values";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { TableCell, TableRow } from "@/components/ui/table";
import { useI18n } from "@/i18n/I18nProvider";
import { sortedCapabilities, type Capabilities, type ExclusionReason } from "./servers";
import { inventoryText } from "./inventoryText";

/** Avoid mounting hundreds of badges and date formatters per keypress. Search still covers every loaded row. */
export function useInventoryRows<T>(rows: readonly T[], filters: unknown) {
  const { locale, formatNumber } = useI18n();
  const [expanded, setExpanded] = useState<{ filters: unknown; count: number }>();
  const count = expanded && expanded.filters === filters ? expanded.count : 50;
  return {
    visible: rows.slice(0, count),
    more: rows.length <= count ? null : (
      <div className="flex justify-center border-t px-5 py-3">
        <Button variant="outline" size="sm" type="button" onClick={() => setExpanded({ filters, count: count + 50 })}>
          {inventoryText[locale].more} · {formatNumber(count)} / {formatNumber(rows.length)}
        </Button>
      </div>
    ),
  };
}

/** Role names are machine values (workload, edge, ...). */
export function RoleBadges({ roles }: { roles: readonly string[] }) {
  return (
    <span className="flex flex-wrap gap-1">
      {roles.map((role) => (
        <Badge key={role} variant="secondary" className="font-mono">
          {role}
        </Badge>
      ))}
    </span>
  );
}

/** A capability reason: text the resource reported, never markup. */
function Reported({ text, source }: { text: string | undefined; source: string }) {
  return text ? <UntrustedText text={text} source={source} /> : <Dash />;
}

export function CapabilitiesTable({
  capabilities,
  title,
  description,
  noneText,
}: {
  capabilities: Capabilities | undefined;
  title: string;
  description: string;
  noneText: string;
}) {
  const { t } = useI18n();
  const entries = sortedCapabilities(capabilities);
  return (
    <Section icon={ShieldCheck} title={title} description={description} count={entries.length > 0 ? entries.length : undefined} flush>
      {entries.length === 0 ? (
        <SectionBody>
          <SectionNote>{noneText}</SectionNote>
        </SectionBody>
      ) : (
        <DataTable
          caption={title}
          minWidth="min-w-[36rem]"
          columns={[
            { label: t("server.capName") },
            { label: t("server.capSupported") },
            { label: t("server.capGrade") },
            { label: t("server.capReason") },
          ]}
        >
          {entries.map(([key, capability]) => (
            <TableRow key={key}>
              <TableCell>
                <Code>{key}</Code>
              </TableCell>
              <TableCell>
                <YesNo value={capability.supported} yes={t("server.supported")} no={t("server.unsupported")} />
              </TableCell>
              <TableCell>
                {capability.grade ? (
                  <Badge variant="outline" className="font-mono">
                    {capability.grade}
                  </Badge>
                ) : (
                  <Dash />
                )}
              </TableCell>
              <TableCell className="min-w-56 whitespace-normal">
                <Reported text={capability.reason} source="capability" />
              </TableCell>
            </TableRow>
          ))}
        </DataTable>
      )}
    </Section>
  );
}

/** The API's reasons for keeping a server or cluster out of placement (05 §5.2). */
export function ExclusionsList({
  reasons,
  title,
  description,
  noneText,
}: {
  reasons: readonly ExclusionReason[];
  title: string;
  description: string;
  noneText: string;
}) {
  const { t } = useI18n();
  return (
    <Section icon={TriangleAlert} title={title} description={description} count={reasons.length > 0 ? reasons.length : undefined}>
      {reasons.length === 0 ? (
        <SectionNote>{noneText}</SectionNote>
      ) : (
        <ul className="flex flex-col gap-3">
          {reasons.map((reason, index) => (
            <li key={index} className="flex flex-col gap-0.5 border-l-2 border-warning/60 pl-3 text-sm">
              {reason.kind === "capability" ? (
                <>
                  <span>{t("server.exclusionCapability", { key: reason.key })}</span>
                  {reason.reason ? (
                    <span className="text-muted-foreground">
                      <Reported text={reason.reason} source="capability" />
                    </span>
                  ) : null}
                </>
              ) : reason.kind === "condition" ? (
                <>
                  <span>
                    {t("server.exclusionCondition", { type: reason.condition.type, status: reason.condition.status })}
                  </span>
                  <span className="text-muted-foreground">
                    <Reported text={reason.condition.message ?? reason.condition.reason} source="condition" />
                  </span>
                </>
              ) : (
                <span>{t("server.exclusionDataPath")}</span>
              )}
            </li>
          ))}
        </ul>
      )}
    </Section>
  );
}

/** CLI next steps for a server or cluster that needs attention; nothing when there are none. */
export function NextSteps({
  label,
  steps,
}: {
  label: string;
  steps: ReadonlyArray<{ command: string; text: string }>;
}) {
  if (steps.length === 0) return null;
  return (
    <NextStepList label={label}>
      {steps.map((step) => (
        <NextStep key={step.command} command={step.command}>
          {step.text}
        </NextStep>
      ))}
    </NextStepList>
  );
}
