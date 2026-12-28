// The before/after view of one plan: differences grouped by target, each with
// its field path, change kind and the two values. Added, changed and removed
// are told apart by a symbol and a word as well as by color. Values and their
// source are untrusted text (SEC-REQ-012): they only ever become text nodes.
import { ChevronDown, FileDiff, Minus, Pencil, Plus, Search, type LucideIcon } from "lucide-react";
import { memo, useId, useMemo, useState } from "react";
import type { UntrustedBlock } from "@/api/types";
import { EmptyState } from "@/components/EmptyState";
import { TONE_CLASSES } from "@/components/PhaseBadge";
import { Section } from "@/components/Section";
import { UntrustedText } from "@/components/UntrustedText";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useI18n } from "@/i18n/I18nProvider";
import type { MessageKey } from "@/i18n/messages";
import type { Tone } from "@/lib/phase";
import { cn } from "@/lib/utils";
import {
  collapseText,
  countDifferences,
  filterDifferences,
  groupDifferences,
  withText,
  type ChangeKind,
  type DiffFilter,
  type PlanDifference,
} from "./changePlan";

/** Each kind of change has its own symbol and word, so it does not rest on color. */
const CHANGE: Readonly<Record<ChangeKind, { icon: LucideIcon; label: MessageKey; tone: Tone }>> = {
  add: { icon: Plus, label: "changePlan.change.add", tone: "ok" },
  replace: { icon: Pencil, label: "changePlan.change.replace", tone: "progress" },
  remove: { icon: Minus, label: "changePlan.change.remove", tone: "bad" },
};

export function ChangeBadge({ change }: { change: ChangeKind }) {
  const { t } = useI18n();
  const { icon: Icon, label, tone } = CHANGE[change];
  return (
    <Badge variant="outline" data-change={change} className={cn("font-medium", TONE_CLASSES[tone])}>
      <Icon />
      {t(label)}
    </Badge>
  );
}

const BATCH_SIZE = 40;

export const DiffView = memo(function DiffView({ diff }: { diff: readonly PlanDifference[] }) {
  const { t, formatNumber } = useI18n();
  const [filter, setFilter] = useState<DiffFilter>("all");
  const [query, setQuery] = useState("");
  const [limit, setLimit] = useState(BATCH_SIZE);
  const counts = useMemo(() => countDifferences(diff), [diff]);
  const truncated = useMemo(() => diff.filter((item) => item.before?.truncated || item.after?.truncated).length, [diff]);
  const filtered = useMemo(() => filterDifferences(diff, filter, query), [diff, filter, query]);
  const groups = useMemo(() => groupDifferences(filtered.slice(0, limit)), [filtered, limit]);
  const filters: { key: DiffFilter; label: MessageKey; count: number }[] = [
    { key: "all", label: "changePlan.allKinds", count: counts.total },
    { key: "add", label: CHANGE.add.label, count: counts.add },
    { key: "replace", label: CHANGE.replace.label, count: counts.replace },
    { key: "remove", label: CHANGE.remove.label, count: counts.remove },
    { key: "truncated", label: "changePlan.truncated", count: truncated },
  ];
  return (
    <Section
      icon={FileDiff}
      title={t("changePlan.diffTitle")}
      description={t("changePlan.diffDescription")}
      aside={
        counts.total > 0 ? (
          <Badge variant="secondary" className="tabular-nums">
            {t("changePlan.diffCounts", {
              add: formatNumber(counts.add),
              replace: formatNumber(counts.replace),
              remove: formatNumber(counts.remove),
            })}
          </Badge>
        ) : null
      }
    >
      {diff.length === 0 ? (
        <EmptyState compact icon={FileDiff}>
          {t("changePlan.diffEmpty")}
        </EmptyState>
      ) : (
        <div className="flex flex-col gap-6">
          {diff.length > 1 ? (
            <div className="flex flex-col gap-3">
              <div className="flex flex-wrap items-center gap-2">
                <label className="relative min-w-0 grow basis-56">
                  <Search aria-hidden="true" className="absolute top-2.5 left-3 size-4 text-muted-foreground" />
                  <Input
                    type="search"
                    className="pl-9"
                    aria-label={t("changePlan.searchPath")}
                    placeholder={t("changePlan.searchPath")}
                    value={query}
                    onChange={(event) => { setQuery(event.currentTarget.value); setLimit(BATCH_SIZE); }}
                  />
                </label>
                <div role="group" aria-label={t("changePlan.filterKind")} className="flex flex-wrap gap-1">
                  {filters.filter(({ count }) => count > 0).map(({ key, label, count }) => (
                    <Button
                      key={key}
                      type="button"
                      size="sm"
                      variant={filter === key ? "default" : "outline"}
                      aria-pressed={filter === key}
                      onClick={() => { setFilter(key); setLimit(BATCH_SIZE); }}
                    >
                      {t(label)} <span className="tabular-nums opacity-80">{formatNumber(count)}</span>
                    </Button>
                  ))}
                </div>
              </div>
              <div className="flex min-h-6 flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
                <span role="status" className="tabular-nums">
                  {t("changePlan.shown", {
                    matched: formatNumber(filtered.length),
                    total: formatNumber(diff.length),
                    shown: formatNumber(Math.min(limit, filtered.length)),
                  })}
                </span>
                {query || filter !== "all" ? (
                  <Button type="button" variant="ghost" size="xs" onClick={() => {
                    setQuery(""); setFilter("all"); setLimit(BATCH_SIZE);
                  }}>
                    {t("changePlan.clear")}
                  </Button>
                ) : null}
              </div>
            </div>
          ) : null}
          {groups.length === 0 ? (
            <EmptyState compact icon={Search}>{t("changePlan.noMatches")}</EmptyState>
          ) : null}
          {groups.map((group) => (
            <DiffGroupView key={group.target} target={group.target} items={group.items} />
          ))}
          {filtered.length > limit ? (
            <Button type="button" variant="outline" onClick={() => setLimit((count) => count + BATCH_SIZE)}>
              <ChevronDown />{t("changePlan.more", { count: formatNumber(Math.min(BATCH_SIZE, filtered.length - limit)) })}
            </Button>
          ) : null}
        </div>
      )}
    </Section>
  );
});

function DiffGroupView({ target, items }: { target: string; items: readonly PlanDifference[] }) {
  const { t, formatNumber } = useI18n();
  const id = useId();
  return (
    <section aria-labelledby={id} className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2 border-b pb-2">
        <h3 id={id} className="min-w-0 text-sm font-semibold">
          <code className="font-mono [overflow-wrap:anywhere]">{target}</code>
        </h3>
        <Badge variant="outline" className="text-muted-foreground tabular-nums">
          {t("changePlan.diffItems", { count: formatNumber(items.length) })}
        </Badge>
      </div>
      <ul className="flex flex-col gap-4">
        {items.map((item, index) => (
          <li key={`${item.path}:${index}`}>
            <DiffItem item={item} />
          </li>
        ))}
      </ul>
    </section>
  );
}

const DiffItem = memo(function DiffItem({ item }: { item: PlanDifference }) {
  const { t } = useI18n();
  return (
    <div className="flex flex-col gap-2 rounded-lg border bg-muted/20 p-3">
      <div className="flex flex-wrap items-center gap-2">
        <ChangeBadge change={item.change} />
        <code className="min-w-0 font-mono text-[0.8125rem] [overflow-wrap:anywhere]">{item.path}</code>
      </div>
      <div className="grid gap-3 md:grid-cols-2">
        <ValuePanel
          side="before"
          label={t("changePlan.before")}
          block={item.before}
          absent={t("changePlan.noBefore")}
          emphasize={item.change === "remove" || item.change === "replace"}
        />
        <ValuePanel
          side="after"
          label={t("changePlan.after")}
          block={item.after}
          absent={t("changePlan.noAfter")}
          emphasize={item.change === "add" || item.change === "replace"}
        />
      </div>
    </div>
  );
});

function ValuePanel({
  side,
  label,
  block,
  absent,
  emphasize,
}: {
  side: "before" | "after";
  label: string;
  block: UntrustedBlock | undefined;
  absent: string;
  emphasize: boolean;
}) {
  const { t } = useI18n();
  const [expanded, setExpanded] = useState(false);
  const bodyId = useId();
  const sign = side === "before" ? "−" : "+";
  const tone = side === "before" ? "border-destructive/30 bg-destructive/5" : "border-success/30 bg-success/5";

  return (
    <div
      data-side={side}
      className={cn("flex min-w-0 flex-col gap-2 rounded-md border p-3", emphasize ? tone : "border-dashed bg-muted/20")}
    >
      <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
        <span aria-hidden="true" className="font-mono text-sm font-semibold text-foreground">
          {sign}
        </span>
        <span className="font-medium">{label}</span>
        {block !== undefined ? (
          <>
            <span>
              {t("changePlan.source")}: <span className="font-mono text-foreground">{block.source}</span>
            </span>
            {block.truncated ? (
              <Badge variant="outline" className={TONE_CLASSES.warn}>
                {t("changePlan.truncated")}
              </Badge>
            ) : null}
          </>
        ) : null}
      </div>
      {block === undefined ? (
        <p className="text-sm text-muted-foreground">{absent}</p>
      ) : block.text === "" ? (
        <p className="text-sm text-muted-foreground">{t("changePlan.empty")}</p>
      ) : (
        <CollapsibleValue block={block} expanded={expanded} bodyId={bodyId} onToggle={() => setExpanded((v) => !v)} />
      )}
    </div>
  );
}

function CollapsibleValue({
  block,
  expanded,
  bodyId,
  onToggle,
}: {
  block: UntrustedBlock;
  expanded: boolean;
  bodyId: string;
  onToggle: () => void;
}) {
  const { t, formatNumber } = useI18n();
  const collapsed = useMemo(() => collapseText(block.text), [block.text]);
  const shown = collapsed.collapsible && !expanded ? withText(block, collapsed.preview) : block;
  return (
    <>
      <div id={bodyId} className="text-[0.8125rem] leading-relaxed">
        <UntrustedText block={shown} mono />
        {collapsed.collapsible && !expanded ? <span aria-hidden="true">…</span> : null}
      </div>
      {collapsed.collapsible ? (
        <Button
          type="button"
          variant="ghost"
          size="xs"
          className="self-start"
          aria-expanded={expanded}
          aria-controls={bodyId}
          onClick={onToggle}
        >
          <ChevronDown className={expanded ? "rotate-180" : undefined} />
          {expanded ? t("changePlan.showLess") : t("changePlan.showAll", { lines: formatNumber(collapsed.lines) })}
        </Button>
      ) : null}
    </>
  );
}
