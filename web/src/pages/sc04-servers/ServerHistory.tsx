import { useMemo, useState } from "react";
import { ChartNoAxesColumn, Clock3 } from "lucide-react";
import { Section, SectionNote } from "@/components/Section";
import { Time } from "@/components/Time";
import { Button } from "@/components/ui/button";
import { useI18n, type Translate } from "@/i18n/I18nProvider";
import { formatBytes, formatMillicores } from "./servers";
import { historyBuckets, measurement, series, type Bucket, type History, type MetricKey, type MetricWindow } from "./metricWindow";

const windows = [15, 30, 60] as const;
const graphs = [
  { field: "cpuMillicores", name: "server.cpu", color: "fill-primary" },
  { field: "memoryBytes", name: "server.memory", color: "fill-info" },
  { field: "diskBytes", name: "server.disk", color: "fill-success" },
] as const;

function notes({ point }: Bucket, t: Translate) {
  const values: string[] = [];
  if (!point?.sample) values.push(t("server.history.gap"));
  else if (point.hadGap) values.push(t("server.history.partial"));
  if (point?.clockAnomaly) values.push(t("server.history.clock"));
  if (point?.sessionChanged) values.push(t("server.history.transition"));
  if (point?.previousSession) values.push(t("server.history.previous"));
  return values.join(" · ") || t("server.history.measured");
}

export function ServerHistory({ history }: { history: History }) {
  const { t } = useI18n();
  const [range, setRange] = useState<MetricWindow>(60);
  const buckets = useMemo(() => historyBuckets(history, range), [history, range]);
  const count = buckets?.filter((row) => row.point?.sample).length ?? 0;
  const last = history.lastObservedAt ?? buckets?.findLast(({ point }) => point?.sample)?.point?.sample?.observedAt;
  const clock = buckets?.filter((row) => row.point?.clockAnomaly).length ?? 0;
  const changed = buckets?.filter((row) => row.point?.sessionChanged).length ?? 0;
  const partial = buckets?.filter((row) => row.point?.sample && row.point.hadGap).length ?? 0;
  return (
    <Section title={t("server.history.title")} icon={ChartNoAxesColumn} description={t("server.history.subtitle")}
      aside={
        <div role="group" aria-label={t("server.history.range")} className="flex gap-1 rounded-lg bg-muted p-1">
          {windows.map((value) => (
            <Button key={value} type="button" size="sm" variant={value === range ? "secondary" : "ghost"}
              aria-pressed={value === range} onClick={() => setRange(value)}>
              {value === 60 ? t("server.history.hour") : t("server.history.minutes", { count: value })}
            </Button>
          ))}
        </div>
      }>
      {!buckets ? <SectionNote>{t("server.history.invalid")}</SectionNote> : (
        <div className="grid min-w-0 gap-4">
          <div className="flex flex-wrap items-start justify-between gap-x-6 gap-y-2 text-sm">
            <p className="flex flex-wrap items-center gap-2">
              <Clock3 className="size-4 text-muted-foreground" />
              {t("server.history.last")}
              {last && Number.isFinite(Date.parse(last)) ? <Time value={last} mode="both" /> : t("server.history.none")}
            </p>
            <p aria-live="polite" className="flex flex-wrap gap-x-3 gap-y-1 tabular-nums">
              <span>{t("server.history.observed")} <strong>{count}/{range}</strong></span>
              <span>{t("server.history.gap")} {range - count}</span>
              {partial > 0 ? <span>{t("server.history.partial")} {partial}</span> : null}
              {clock > 0 ? <span className="font-medium text-warning">{t("server.history.clock")} {clock}</span> : null}
              {changed > 0 ? <span>{t("server.history.transition")} {changed}</span> : null}
            </p>
          </div>
          {clock > 0 ? <SectionNote className="text-warning">{t("server.history.clockDetail")}</SectionNote> : null}
          {count === 0 ? (
            <SectionNote>{!last ? t("server.history.empty") : t("server.history.noRecent")}</SectionNote>
          ) : (
            <>
              <div className="grid min-w-0 gap-3 lg:grid-cols-3">
                {graphs.map((graph) => <Gauge key={graph.field} rows={buckets} graph={graph} />)}
              </div>
              <p className="text-xs text-muted-foreground">{t("server.history.explanation")}</p>
            </>
          )}
          {buckets.some(({ point }) => point) ? <Readings rows={buckets} /> : null}
        </div>
      )}
    </Section>
  );
}

function display(field: MetricKey, value: number) {
  return field === "cpuMillicores" ? formatMillicores(value) : formatBytes(value);
}

function Gauge({ rows, graph }: { rows: Bucket[]; graph: (typeof graphs)[number] }) {
  const { t, locale, formatTime } = useI18n();
  const { values, last, max, count } = series(rows, graph.field);
  const label = t(graph.name);
  const time = new Intl.DateTimeFormat(locale, { hour: "2-digit", minute: "2-digit", hourCycle: "h23" });
  const width = 360 / rows.length;
  return (
    <figure className="grid min-w-0 gap-2 rounded-lg border bg-background p-3 text-sm tabular-nums">
      <figcaption className="flex flex-wrap items-baseline justify-between gap-1">
        <strong>{label}</strong>
        <span className="text-xs text-muted-foreground">{t("server.history.observed")} {count}/{rows.length}</span>
      </figcaption>
      <div className="flex flex-wrap items-baseline justify-between gap-1 text-xs text-muted-foreground">
        <span>{t("server.history.recent")} <strong className="text-base text-foreground">{last === undefined ? t("server.history.none") : display(graph.field, last)}</strong></span>
        {max === undefined ? null : <span>{t("server.history.peak")} {display(graph.field, max)}</span>}
      </div>
      <svg viewBox="0 0 360 86" preserveAspectRatio="none" className="h-20 w-full" aria-hidden="true" focusable="false">
        <path d="M0 4H360 M0 42H360 M0 80H360" className="stroke-border" fill="none" />
        {rows.map((row, index) => {
          const value = values[index];
          const x = index * width;
          const height = value === undefined ? 0 : value === 0 ? 2 : Math.max(3, 76 * value / (max || 1));
          const title = formatTime(new Date(row.start).toISOString());
          return (
            <g key={row.start}>
              <title>{title} · {label} {value === undefined ? t("server.history.unknown") : display(graph.field, value)} · {notes(row, t)}</title>
              {value === undefined ? (
                <path d={`M${x + 1} 80l${width - 2} -6`} className="stroke-muted-foreground/60" strokeWidth="1.5" />
              ) : (
                <rect x={x + 1} y={80 - height} width={width - 2} height={height} rx="1" className={graph.color} />
              )}
              {row.point?.clockAnomaly || row.point?.hadGap ?
                <rect x={x + 1} y="83" width={width - 2} height="3" className="fill-warning" /> : null}
              {row.point?.sessionChanged ? <path d={`M${x} 2V81`} className="stroke-foreground" strokeDasharray="3 3" /> : null}
            </g>
          );
        })}
      </svg>
      <div aria-hidden="true" className="flex justify-between text-xs text-muted-foreground">
        {[0, Math.floor(rows.length / 2), rows.length - 1].map((i) => <span key={i}>{time.format(rows[i]!.start)}</span>)}
      </div>
    </figure>
  );
}

function Readings({ rows }: { rows: Bucket[] }) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const network = rows.some(({ point }) => measurement(point?.sample?.networkRxBytes) !== undefined &&
    measurement(point?.sample?.networkTxBytes) !== undefined);
  const bytes = (value?: number) => value === undefined || measurement(value) === undefined ? t("server.history.unknown") : formatBytes(value);
  return (
    <details onToggle={(event) => setOpen(event.currentTarget.open)} className="min-w-0">
      <summary className="cursor-pointer text-sm font-medium">{t("server.history.grid")}</summary>
      {open ? (
        <div className="mt-3 grid min-w-0 gap-2">
          {network ? <p className="text-xs text-muted-foreground">{t("server.history.network")}</p> : null}
          <div tabIndex={0} role="region" aria-label={t("server.history.grid")} className="max-h-80 overflow-auto rounded-lg border">
            <table className="w-full whitespace-nowrap text-left text-sm tabular-nums [&_td]:px-3 [&_td]:py-2 [&_th]:px-3 [&_th]:py-2">
              <caption className="sr-only">{t("server.history.grid")}</caption>
              <thead className="sticky top-0 bg-muted">
                <tr>
                  <th scope="col">{t("server.history.minute")}</th>
                  <th scope="col">{t("server.history.state")}</th>
                  {graphs.map(({ field, name }) => <th key={field} scope="col">{t(name)}</th>)}
                  {network ? <><th scope="col">{t("server.netRx")}</th><th scope="col">{t("server.netTx")}</th></> : null}
                  <th scope="col">{t("server.observedAt")}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {rows.toReversed().map((row) => {
                  const sample = row.point?.sample;
                  return (
                    <tr key={row.start}>
                      <th scope="row" className="font-normal"><Time value={new Date(row.start).toISOString()} /></th>
                      <td>{notes(row, t)}</td>
                      {graphs.map(({ field }) => {
                        const value = measurement(sample?.[field]);
                        return <td key={field} title={value === undefined ? undefined : String(value)}>
                          {value === undefined ? t("server.history.unknown") : display(field, value)}
                        </td>;
                      })}
                      {network ? <><td>{bytes(sample?.networkRxBytes)}</td><td>{bytes(sample?.networkTxBytes)}</td></> : null}
                      <td>{sample ? <Time value={sample.observedAt} /> : t("server.history.unknown")}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </div>
      ) : null}
    </details>
  );
}
