import { ListChecks, type LucideIcon } from "lucide-react";
import type { Condition } from "@/api/types";
import { useI18n } from "@/i18n/I18nProvider";
import { DataTable } from "./DataTable";
import { Section, SectionBody, SectionNote } from "./Section";
import { Time } from "./Time";
import { TableCell, TableRow } from "./ui/table";
import { UntrustedText } from "./UntrustedText";
import { Code, Dash } from "./Values";

/**
 * Status conditions of any resource. Type, status and reason are machine
 * values; the message is text the resource reported and renders through
 * <UntrustedText> only.
 */
export function ConditionsTable({ conditions, caption, framed = false }: { conditions: readonly Condition[]; caption: string; framed?: boolean }) {
  const { t } = useI18n();
  return (
    <DataTable
      caption={caption}
      framed={framed}
      minWidth="min-w-[40rem]"
      columns={[
        { label: t("conditions.colType") },
        { label: t("conditions.colStatus") },
        { label: t("conditions.colReason") },
        { label: t("conditions.colMessage") },
        { label: t("conditions.colChanged") },
      ]}
    >
      {conditions.map((condition) => (
        <TableRow key={condition.type}>
          <TableCell>
            <Code>{condition.type}</Code>
          </TableCell>
          <TableCell>
            <Code>{condition.status}</Code>
          </TableCell>
          <TableCell>
            <Code muted>{condition.reason}</Code>
          </TableCell>
          <TableCell className="min-w-56 whitespace-normal">
            {condition.message ? <UntrustedText text={condition.message} source="condition" /> : <Dash />}
          </TableCell>
          <TableCell className="text-muted-foreground">
            <Time value={condition.lastTransitionTime} mode="relative" />
          </TableCell>
        </TableRow>
      ))}
    </DataTable>
  );
}

/** A section with the conditions table, or a note when there are none. */
export function ConditionsSection({
  conditions,
  title,
  description,
  none,
  icon = ListChecks,
}: {
  conditions: readonly Condition[];
  title: string;
  description?: string | undefined;
  /** Shown when the list is empty; leave it out to show nothing then. */
  none?: string | undefined;
  icon?: LucideIcon;
}) {
  if (conditions.length === 0 && none === undefined) return null;
  return (
    <Section icon={icon} title={title} description={description} count={conditions.length} flush>
      {conditions.length === 0 ? (
        <SectionBody>
          <SectionNote>{none}</SectionNote>
        </SectionBody>
      ) : (
        <ConditionsTable conditions={conditions} caption={title} />
      )}
    </Section>
  );
}
