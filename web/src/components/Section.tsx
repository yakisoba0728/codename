import type { LucideIcon } from "lucide-react";
import { useId, type ReactNode } from "react";
import { Badge } from "@/components/ui/badge";
import { Card, CardAction, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { useI18n } from "@/i18n/I18nProvider";
import { cn } from "@/lib/utils";

interface SectionProps {
  icon?: LucideIcon | undefined;
  /** The heading. A name from the API goes in as <UntrustedText>. */
  title: ReactNode;
  /** One line under the title: what the section shows. */
  description?: ReactNode;
  /** A number in a badge at the end of the header, usually the rows of the table. */
  count?: number | undefined;
  /** What the count counts, in words ("환경 2개"): the tooltip and what a screen reader hears. */
  countLabel?: string | undefined;
  /** Other content at the end of the header (a state badge, a link). */
  aside?: ReactNode;
  /**
   * The body runs edge to edge, for a table. Put padded content before the
   * table in <SectionBody>. Without `flush` the whole body is padded.
   */
  flush?: boolean;
  /** h2 by default; h3 for a section inside a titled group (SC-01's organization). */
  level?: 2 | 3;
  className?: string;
  children: ReactNode;
}

/**
 * A titled card: an h2 with an icon in a header bar, then the body. Every
 * screen builds its sections from this, so cards, headings and spacing match.
 */
export function Section({
  icon: Icon,
  title,
  description,
  count,
  countLabel,
  aside,
  flush = false,
  level = 2,
  className,
  children,
}: SectionProps) {
  const { formatNumber } = useI18n();
  const id = useId();
  const Heading = level === 2 ? "h2" : "h3";
  return (
    <section aria-labelledby={id} className="min-w-0">
      <Card className={cn("gap-0 overflow-hidden py-0", className)}>
        <CardHeader className="flex flex-wrap items-start justify-between gap-x-4 border-b px-5 py-4 [.border-b]:pb-4">
          <div className={cn("flex min-w-0 flex-col gap-1.5", aside ? "flex-[1_1_18rem]" : "flex-1")}>
            <CardTitle className="flex min-w-0 items-center gap-2 leading-snug">
              {Icon ? <Icon className="size-4 shrink-0 text-muted-foreground" /> : null}
              <Heading id={id} className="min-w-0">
                {title}
              </Heading>
            </CardTitle>
            {description ? <CardDescription>{description}</CardDescription> : null}
          </div>
          {count !== undefined || aside ? (
            <CardAction className="flex max-w-full min-w-0 flex-wrap items-center gap-2">
              {aside}
              {count !== undefined ? (
                <Badge variant="secondary" className="tabular-nums" title={countLabel}>
                  <span aria-hidden={countLabel ? true : undefined}>{formatNumber(count)}</span>
                  {countLabel ? <span className="sr-only">{countLabel}</span> : null}
                </Badge>
              ) : null}
            </CardAction>
          ) : null}
        </CardHeader>
        {flush ? children : <SectionBody>{children}</SectionBody>}
      </Card>
    </section>
  );
}

/** The padded part of a section body. */
export function SectionBody({ children, className }: { children: ReactNode; className?: string }) {
  return <div className={cn("flex min-w-0 flex-col gap-4 p-5", className)}>{children}</div>;
}

/** A line of muted text: "nothing here" inside a section, or a note under a table. */
export function SectionNote({ children, className }: { children: ReactNode; className?: string }) {
  return <p className={cn("text-sm text-muted-foreground", className)}>{children}</p>;
}
