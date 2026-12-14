// Presentational parts shared by the three SC-04 pages: a titled card, the
// capability, condition and exclusion tables, and small value renderers.
import { CircleCheck, CircleMinus, ListChecks, ShieldCheck, TriangleAlert, type LucideIcon } from "lucide-react";
import { useId, type ReactNode } from "react";
import { Badge } from "@/components/ui/badge";
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import {
  Table,
  TableBody,
  TableCaption,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { NextStep } from "@/components/NextStep";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { useI18n } from "@/i18n/I18nProvider";
import { cn } from "@/lib/utils";
import type { Condition } from "@/api/types";
import {
  sortedCapabilities,
  untrusted,
  type Capabilities,
  type ExclusionReason,
} from "./servers";

interface SectionProps {
  icon: LucideIcon;
  title: string;
  description?: string;
  /** A number shown as a badge at the end of the header. */
  count?: number;
  /** The body is a table that runs edge to edge. */
  flush?: boolean;
  children: ReactNode;
}

/** A titled card: an h2 for the section and the body below it. */
export function Section({ icon: Icon, title, description, count, flush = false, children }: SectionProps) {
  const { formatNumber } = useI18n();
  const id = useId();
  return (
    <section aria-labelledby={id}>
      <Card className={cn(flush ? "gap-0 overflow-hidden py-0" : "gap-5")}>
        <CardHeader className={cn(flush && "border-b px-5 py-4 [.border-b]:pb-4")}>
          <CardTitle className="flex items-center gap-2">
            <Icon className="size-4 text-muted-foreground" />
            <h2 id={id}>{title}</h2>
          </CardTitle>
          {description ? <CardDescription>{description}</CardDescription> : null}
          {count === undefined ? null : (
            <CardAction>
              <Badge variant="secondary" className="tabular-nums">
                {formatNumber(count)}
              </Badge>
            </CardAction>
          )}
        </CardHeader>
        {flush ? children : <CardContent>{children}</CardContent>}
      </Card>
    </section>
  );
}

/** A line of muted text inside a card body, for "nothing here" notes. */
export function Note({ children, flush = false }: { children: ReactNode; flush?: boolean }) {
  return <p className={cn("text-sm text-muted-foreground", flush && "px-5 py-4")}>{children}</p>;
}

/** A yes/no value with an icon, so the answer does not rely on color. */
export function YesNo({ value, yes, no }: { value: boolean; yes: string; no: string }) {
  const Icon = value ? CircleCheck : CircleMinus;
  return (
    <span className={cn("inline-flex items-center gap-1.5", value ? "text-success" : "text-warning")}>
      <Icon className="size-4" />
      {value ? yes : no}
    </span>
  );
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

const HEAD = "text-muted-foreground";

/** A condition message or capability reason: text the resource reported, never markup. */
function Reported({ text, source }: { text: string | undefined; source: string }) {
  if (!text) return <span className="text-muted-foreground">—</span>;
  // UntrustedText is monospace; Pretendard (font-sans) carries the Hangul these messages contain.
  return (
    <span className="[&_span]:font-sans">
      <UntrustedText block={untrusted(text, source)} />
    </span>
  );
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
    <Section icon={ShieldCheck} title={title} description={description} count={entries.length} flush>
      {entries.length === 0 ? (
        <Note flush>{noneText}</Note>
      ) : (
        <Table>
          <TableCaption className="sr-only">{title}</TableCaption>
          <TableHeader className="bg-muted/40">
            <TableRow className="hover:bg-transparent">
              <TableHead scope="col" className={cn("pl-5", HEAD)}>
                {t("server.capName")}
              </TableHead>
              <TableHead scope="col" className={HEAD}>
                {t("server.capSupported")}
              </TableHead>
              <TableHead scope="col" className={HEAD}>
                {t("server.capGrade")}
              </TableHead>
              <TableHead scope="col" className={cn("pr-5", HEAD)}>
                {t("server.capReason")}
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {entries.map(([key, capability]) => (
              <TableRow key={key}>
                <TableCell className="py-3 pl-5 font-mono text-[0.8125rem]">{key}</TableCell>
                <TableCell>
                  <YesNo value={capability.supported} yes={t("server.supported")} no={t("server.unsupported")} />
                </TableCell>
                <TableCell>
                  {capability.grade ? (
                    <Badge variant="outline" className="font-mono">
                      {capability.grade}
                    </Badge>
                  ) : (
                    <span className="text-muted-foreground">—</span>
                  )}
                </TableCell>
                <TableCell className="pr-5 whitespace-normal">
                  <Reported text={capability.reason} source="capability" />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </Section>
  );
}

export function ConditionsTable({
  conditions,
  title,
  description,
  noneText,
}: {
  conditions: readonly Condition[];
  title: string;
  description?: string;
  noneText: string;
}) {
  const { t } = useI18n();
  return (
    <Section icon={ListChecks} title={title} description={description} count={conditions.length} flush>
      {conditions.length === 0 ? (
        <Note flush>{noneText}</Note>
      ) : (
        <Table>
          <TableCaption className="sr-only">{title}</TableCaption>
          <TableHeader className="bg-muted/40">
            <TableRow className="hover:bg-transparent">
              <TableHead scope="col" className={cn("pl-5", HEAD)}>
                {t("server.colType")}
              </TableHead>
              <TableHead scope="col" className={HEAD}>
                {t("server.colStatus")}
              </TableHead>
              <TableHead scope="col" className={HEAD}>
                {t("server.colReason")}
              </TableHead>
              <TableHead scope="col" className={HEAD}>
                {t("server.colMessage")}
              </TableHead>
              <TableHead scope="col" className={cn("pr-5", HEAD)}>
                {t("server.colTransition")}
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {conditions.map((condition) => (
              <TableRow key={condition.type}>
                <TableCell className="py-3 pl-5 font-mono text-[0.8125rem]">{condition.type}</TableCell>
                <TableCell className="font-mono text-[0.8125rem]">{condition.status}</TableCell>
                <TableCell className="font-mono text-[0.8125rem] text-muted-foreground">{condition.reason}</TableCell>
                <TableCell className="min-w-48 whitespace-normal">
                  <Reported text={condition.message} source="condition" />
                </TableCell>
                <TableCell className="pr-5 text-muted-foreground tabular-nums">
                  <Time value={condition.lastTransitionTime} />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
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
    <Section icon={TriangleAlert} title={title} description={description} count={reasons.length}>
      {reasons.length === 0 ? (
        <Note>{noneText}</Note>
      ) : (
        <ul className="flex flex-col gap-3">
          {reasons.map((reason, index) => (
            <li key={index} className="flex flex-col gap-0.5 border-l-2 border-warning/60 pl-3 text-sm">
              {reason.kind === "capability" ? (
                <>
                  <span>{t("server.exclusionCapability", { key: reason.key })}</span>
                  {reason.reason ? <Reported text={reason.reason} source="capability" /> : null}
                </>
              ) : reason.kind === "condition" ? (
                <>
                  <span>
                    {t("server.exclusionCondition", { type: reason.condition.type, status: reason.condition.status })}
                  </span>
                  <Reported text={reason.condition.message ?? reason.condition.reason} source="condition" />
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

/**
 * CLI next steps as NextStep notes. A long command (server show with two
 * UUIDs) must not push the note wider than a phone screen, so the grid
 * column is allowed to shrink and the command truncates.
 */
export function NextSteps({
  label,
  steps,
}: {
  label: string;
  steps: ReadonlyArray<{ command: string; text: string }>;
}) {
  if (steps.length === 0) return null;
  return (
    <section aria-label={label} className="flex min-w-0 flex-col gap-3 [&_[data-slot=alert]]:grid-cols-[1rem_minmax(0,1fr)]!">
      {steps.map((step) => (
        <NextStep key={step.command} command={step.command}>
          {step.text}
        </NextStep>
      ))}
    </section>
  );
}
