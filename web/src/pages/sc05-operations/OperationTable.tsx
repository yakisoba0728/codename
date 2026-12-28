// The operation rows shared by SC-05 (the full list) and SC-01 (recent
// operations of one organization), so both render the same columns and links.
import { ListChecks } from "lucide-react";
import { memo, type ReactNode } from "react";
import type { Operation } from "@/api/types";
import { DataTable } from "@/components/DataTable";
import { Ident } from "@/components/Ident";
import { PhaseBadge } from "@/components/PhaseBadge";
import { Section } from "@/components/Section";
import { RowLink, TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code } from "@/components/Values";
import { TableCell, TableRow } from "@/components/ui/table";
import { useI18n } from "@/i18n/I18nProvider";
import { elapsedMs, formatDuration, isTerminal } from "./operations";

interface TableProps {
  items: readonly Operation[];
  title: string;
  description?: string;
  /** Other content at the end of the section header (a badge, a link). */
  aside?: ReactNode;
  /** Leaves out the elapsed column, for a summary beside other content. */
  compact?: boolean;
  /** Scope and phase to restore from the operation's back link. */
  listQuery?: Record<string, string>;
}

export const OperationTable = memo(function OperationTable({ items, title, description, aside, compact = false, listQuery }: TableProps) {
  const { t } = useI18n();
  const now = Date.now();
  return (
    <Section icon={ListChecks} title={title} description={description} count={items.length} aside={aside} level={compact ? 3 : 2} flush>
      <DataTable
        caption={title}
        minWidth={compact ? "min-w-[48rem]" : "min-w-[56rem]"}
        columns={[
          { label: t("operations.colName") },
          { label: t("operations.colPhase") },
          { label: t("operations.colKind") },
          { label: t("operations.colTarget") },
          { label: t("operations.colStarted") },
          ...(compact ? [] : [{ label: t("operations.colElapsed"), align: "right" as const }]),
          { label: t("operations.open"), hidden: true },
        ]}
      >
        {items.map((op) => (
          <OperationRow key={op.metadata.uid} op={op} now={now} compact={compact} listQuery={listQuery} />
        ))}
      </DataTable>
    </Section>
  );
});

function OperationRow({ op, now, compact, listQuery }: { op: Operation; now: number; compact: boolean; listQuery?: Record<string, string> }) {
  const { t } = useI18n();
  const { org, project, environment } = op.metadata;
  const subject = op.spec.subjectRef;
  const running = !isTerminal(op.status.phase);
  const units = { d: t("operation.unitDay"), h: t("operation.unitHour"), m: t("operation.unitMinute"), s: t("operation.unitSecond") };
  const to = { name: "operation", params: { operation: op.metadata.uid }, query: listQuery } as const;
  return (
    <TableRow>
      <TableCell>
        <TextLink to={to} className="font-medium">
          <UntrustedText text={op.metadata.name} source="operation" />
        </TextLink>
      </TableCell>
      <TableCell>
        <span className="flex flex-col items-start gap-1">
          <PhaseBadge phase={op.status.phase} />
          {running ? <span className="text-xs text-muted-foreground">{t("operations.running")}</span> : null}
        </span>
      </TableCell>
      <TableCell>
        <Code>{op.spec.type}</Code>
      </TableCell>
      <TableCell>
        <span className="flex min-w-0 flex-col gap-0.5">
          <Code muted className="text-xs">
            {subject.kind}
          </Code>
          {subject.kind === "Application" && org && project && environment ? (
            <TextLink to={{ name: "app", params: { org, project, env: environment, app: subject.uid } }}>
              <Ident value={subject.uid} />
            </TextLink>
          ) : (
            <Ident value={subject.uid} />
          )}
        </span>
      </TableCell>
      <TableCell className="text-muted-foreground">
        <Time value={op.metadata.createdAt} mode="relative" />
      </TableCell>
      {compact ? null : (
        <TableCell className="text-right text-muted-foreground tabular-nums">{formatDuration(elapsedMs(op, now), units)}</TableCell>
      )}
      <TableCell className="text-right">
        <RowLink to={to}>{t("operations.open")}</RowLink>
      </TableCell>
    </TableRow>
  );
}
