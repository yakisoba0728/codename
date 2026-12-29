import { Activity, ArrowDownWideNarrow, Cpu, HardDrive, MemoryStick } from "lucide-react";
import { useMemo, useState } from "react";
import { PhaseBadge, ToneBadge } from "@/components/PhaseBadge";
import { Section, SectionBody } from "@/components/Section";
import { TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { NotObserved } from "@/components/Values";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useExpiryClock } from "@/hooks/useExpiryClock";
import { useI18n } from "@/i18n/I18nProvider";
import { cn } from "@/lib/utils";
import { formatBytes, formatMillicores } from "../sc04-servers/servers";
import { overviewCopy } from "./copy";
import {
  compareMetrics, difference, HISTORY_LIMIT, METRICS,
  type Freshness, type Metric, type MetricQuery, type Observation, type Ranking,
} from "./metrics";
import { metricsCopy } from "./metricsCopy";

const RESOURCES = {
  cpuMillicores: { label: "server.cpu", icon: Cpu, format: formatMillicores },
  memoryBytes: { label: "server.memory", icon: MemoryStick, format: formatBytes },
  diskBytes: { label: "server.disk", icon: HardDrive, format: formatBytes },
} as const;
const BATCH = 5;

interface Props {
  rows: readonly Observation[];
  available: boolean;
  watching: boolean;
  onWatch: (enabled: boolean) => void;
}

export function ServerMetrics({ rows, available, watching, onWatch }: Props) {
  const { locale, t, formatNumber } = useI18n();
  const copy = metricsCopy[locale];
  const [query, setQuery] = useState<MetricQuery>({ metric: "cpuMillicores", ranking: "usage", filter: "all", search: "" });
  const [limit, setLimit] = useState(BATCH);
  const update = (patch: Partial<MetricQuery>) => {
    setQuery({ ...query, ...patch });
    setLimit(BATCH);
  };
  const deadlines = useMemo(() => rows.flatMap((row) => row.expiresAt ? [row.expiresAt] : []), [rows]);
  const now = useExpiryClock(deadlines, false);
  const { results, leaders, comparable, fresh, issues, total } = compareMetrics(rows, now, query);
  const increasing = query.ranking === "increase";

  return (
    <Section
      title={copy.title}
      description={copy.description}
      icon={Activity}
      level={3}
      aside={available ? (
        <label className="flex cursor-pointer items-center gap-2 text-sm font-medium">
          <input
            type="checkbox"
            role="switch"
            className="size-4 accent-primary"
            checked={watching}
            onChange={(event) => onWatch(event.currentTarget.checked)}
          />
          {copy.watch}
        </label>
      ) : null}
      flush
    >
      <SectionBody className="gap-3 border-b py-4">
        <div className="flex flex-wrap items-center gap-2">
          <Input
            type="search"
            className="min-w-0 flex-[1_1_14rem]"
            autoComplete="off"
            aria-label={copy.search}
            placeholder={copy.search}
            value={query.search}
            onChange={(event) => update({ search: event.currentTarget.value })}
          />
          {(["all", "fresh", "issues"] as const).map((filter) => (
            <Button
              key={filter}
              type="button"
              size="sm"
              aria-pressed={query.filter === filter}
              variant={query.filter === filter ? "default" : "outline"}
              onClick={() => update({ filter })}
            >
              {copy[filter]} {formatNumber({ all: total, fresh, issues }[filter])}
            </Button>
          ))}
          <select
            className="h-9 max-w-full rounded-md border border-input bg-background px-2 text-sm"
            aria-label={copy.rankBy}
            value={query.ranking}
            onChange={(event) => update({ ranking: event.currentTarget.value as Ranking })}
          >
            <option value="usage">{copy.usage}</option>
            <option value="increase">{copy.increase}</option>
          </select>
        </div>
        <div className="grid gap-2 sm:grid-cols-3">
          {METRICS.map((key) => {
            const leader = leaders.get(key);
            const { label, icon: Icon, format } = RESOURCES[key];
            const selected = key === query.metric;
            return (
              <button
                key={key}
                type="button"
                className={cn("flex min-w-0 flex-col gap-1 rounded-md border p-3 text-left text-sm hover:bg-muted/50",
                  selected && "border-primary/50 bg-muted/50")}
                aria-pressed={selected}
                onClick={() => update({ metric: key })}
              >
                <span className="flex w-full items-center gap-1.5 text-xs text-muted-foreground">
                  <Icon className="size-4 shrink-0" />
                  {t(label)} · {increasing ? copy.rising : copy.highest}
                  {selected ? <ArrowDownWideNarrow className="ml-auto size-4 shrink-0" /> : null}
                </span>
                {leader ? (
                  <>
                    <span className="text-lg font-semibold tabular-nums">{increasing ? "+" : ""}{format(leader.value)}</span>
                    <UntrustedText text={leader.row.server.metadata.name} source="server" truncate />
                  </>
                ) : (
                  <span className="py-1 text-muted-foreground">
                    {!increasing ? copy.noRecent : comparable.has(key) ? copy.noIncrease : copy.noPair}
                  </span>
                )}
              </button>
            );
          })}
        </div>
        <div className="flex flex-col gap-1 text-xs text-muted-foreground">
          <p>{increasing ? copy.increaseHint : copy.rankHint}</p>
          {watching ? <p className="text-info">{copy.watching}</p> : !available ? <p>{copy.manual}</p> : null}
          {issues > 0 ? <p>{copy.incomplete}</p> : null}
        </div>
      </SectionBody>
      {results.length ? (
        <ul className="divide-y">
          {results.slice(0, limit).map(({ row, state }) => (
            <ServerRow key={row.server.metadata.uid} row={row} state={state} />
          ))}
        </ul>
      ) : (
        <p className="p-5 text-sm text-muted-foreground" role="status">{copy.noMatches}</p>
      )}
      <SectionBody className="items-start gap-2 border-t py-3">
        {limit < results.length ? (
          <Button type="button" size="sm" variant="outline" onClick={() => setLimit(limit + BATCH)}>
            {overviewCopy[locale].showMore(formatNumber(Math.min(results.length - limit, BATCH)))}
          </Button>
        ) : null}
        <p className="text-xs text-muted-foreground">{copy.history(HISTORY_LIMIT)}</p>
      </SectionBody>
    </Section>
  );
}

function ServerRow({ row, state }: { row: Observation; state: Freshness }) {
  const { t, locale, formatNumber } = useI18n();
  const copy = metricsCopy[locale];
  const { server, latest, samples } = row;
  const { metadata, status } = server;
  return (
    <li className="flex flex-col gap-2 px-5 py-3 text-sm">
      <div className="grid items-start gap-3 lg:grid-cols-[minmax(12rem,1fr)_2fr]">
        <div className="flex min-w-0 flex-col items-start gap-1.5">
          <TextLink to={{ name: "server", params: { org: metadata.org, server: metadata.uid } }} className="font-medium">
            <UntrustedText text={metadata.name} source="server" />
          </TextLink>
          <div className="flex flex-wrap gap-1">
            <PhaseBadge phase={status.phase} />
            <ToneBadge tone={state === "fresh" ? "ok" : "warn"}>{copy[state]}</ToneBadge>
            {row.incomplete ? <ToneBadge tone="warn">{copy.partial}</ToneBadge> : null}
          </div>
          {latest ? (
            <span className="text-xs text-muted-foreground">
              {t("server.observedAt")} <Time value={latest.observedAt} mode="relative" />
            </span>
          ) : null}
        </div>
        {latest ? (
          <dl className={cn("grid grid-cols-3 gap-2 text-xs", state !== "fresh" && "text-muted-foreground")}>
            {METRICS.map((key) => {
              const { label, format } = RESOURCES[key];
              const value = latest[key];
              const delta = difference(row, key);
              return (
                <div key={key} className="min-w-0">
                  <dt className="text-muted-foreground">{t(label)}</dt>
                  <dd className="flex flex-wrap items-baseline gap-x-2 tabular-nums">
                    {value === undefined ? <NotObserved /> : <span className="text-sm font-semibold">{format(value)}</span>}
                    {delta !== undefined ? (
                      <span className="text-muted-foreground" title={copy.delta}>
                        <span className="sr-only">{copy.delta} </span>
                        {delta > 0 ? "+" : delta < 0 ? "−" : "±"}{format(Math.abs(delta))}
                      </span>
                    ) : null}
                  </dd>
                  <Trend samples={samples} metric={key} />
                </div>
              );
            })}
          </dl>
        ) : null}
      </div>
      {samples.length > 1 ? (
        <details className="text-xs">
          <summary className="w-fit cursor-pointer text-muted-foreground">{copy.samples(formatNumber(samples.length))}</summary>
          <ol className="mt-2 divide-y rounded-md border px-3 tabular-nums">
            {samples.map((sample) => (
              <li key={sample.at} className="grid gap-1 py-2 sm:grid-cols-[minmax(12rem,1.5fr)_repeat(3,1fr)]">
                <Time value={sample.observedAt} />
                {METRICS.map((key) => {
                  const value = sample[key];
                  return (
                    <span key={key}>
                      <span className="text-muted-foreground">{t(RESOURCES[key].label)} </span>
                      {value === undefined ? <NotObserved /> : RESOURCES[key].format(value)}
                    </span>
                  );
                })}
              </li>
            ))}
          </ol>
        </details>
      ) : null}
    </li>
  );
}

/** Plot actual points only. The adjacent disclosure is the text alternative. */
function Trend({ samples, metric }: { samples: Observation["samples"]; metric: Metric }) {
  const first = samples[0];
  const last = samples.at(-1);
  if (!first || !last || first.at >= last.at) return null;
  const points = samples.flatMap((sample) => {
    const value = sample[metric];
    return value === undefined ? [] : [{ at: sample.at, value }];
  });
  if (points.length < 2) return null;
  const peak = Math.max(1, ...points.map(({ value }) => value));
  return (
    <svg viewBox="0 0 120 24" className="mt-1 w-full max-w-32 text-info" aria-hidden="true">
      <path d="M3 21H117" className="stroke-border" />
      {points.map(({ at, value }) => (
        <circle
          key={at}
          cx={3 + 114 * (at - first.at) / (last.at - first.at)}
          cy={21 - 18 * value / peak}
          r={at === last.at ? 2.5 : 1.8}
          fill="currentColor"
        />
      ))}
    </svg>
  );
}
