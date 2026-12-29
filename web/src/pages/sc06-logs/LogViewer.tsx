import {
  ArrowDownToLine, ChevronDown, ChevronUp, CircleAlert, CircleSlash, EyeOff, Pause, Play, Scissors,
  Search, TriangleAlert, X,
} from "lucide-react";
import { memo, useDeferredValue, useId, useMemo, useState, type RefObject } from "react";
import { TONE_CLASSES } from "@/components/PhaseBadge";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useI18n } from "@/i18n/I18nProvider";
import type { MessageKey } from "@/i18n/messages";
import { cn } from "@/lib/utils";
import { exploreLogs, signals, SIGNALS, type Diagnostic } from "./diagnostics";
import {
  foldedText, isLong, itemKey, localSearch, type GapRecord, type LogItem, type LogRecord, type LogSource,
} from "./logs";
import type { useLogBuffer } from "./useLogBuffer";
import { useLogScroll } from "./useLogScroll";

const INDICATORS = {
  errors: { label: "logs.errors", icon: CircleAlert },
  warnings: { label: "logs.warnings", icon: TriangleAlert },
  truncated: { label: "logs.flagTruncated", icon: Scissors },
  redacted: { label: "logs.flagRedacted", icon: EyeOff },
  gaps: { label: "logs.gapTitle", icon: CircleSlash },
} as const;

type Props = Pick<ReturnType<typeof useLogBuffer>, "view" | "paused" | "pending" | "togglePause" | "dropped"> & {
  active: boolean;
  operation?: boolean;
};

/** Both operation and application views handle log text identically. The
 * search stays in memory, never in a URL, API parameter or CLI command. */
export const LogViewer = memo(function LogViewer({ view, paused, pending, togglePause, dropped, active, operation }: Props) {
  const { t, formatNumber } = useI18n();
  const [search, setSearch] = useState("");
  const [source, setSource] = useState<LogSource>("all");
  const [diagnostic, setDiagnostic] = useState<Diagnostic>("all");
  const [matchCase, setMatchCase] = useState(false);
  const [context, setContext] = useState(false);
  const [selected, setSelected] = useState<string>();
  const needle = useDeferredValue(search);
  const searchId = useId();
  const sourceId = useId();
  const hintId = useId();
  const regionId = useId();
  const items = view.items;
  const matcher = useMemo(() => localSearch(needle, matchCase), [needle, matchCase]);
  const { visible, counts, positions, neighbors, lastLineAt } = useMemo(
    () => exploreLogs(items, { source, diagnostic, search: matcher, context }),
    [items, source, diagnostic, matcher, context],
  );
  const scroll = useLogScroll(view, visible, paused);
  const filtered = !!matcher || source !== "all" || diagnostic !== "all";
  const gapsOnly = diagnostic === "gaps";
  const current = selected === undefined ? -1 : positions.findIndex((index) => itemKey(visible[index]!) === selected);
  const busy = search !== needle;
  const navigate = (step: -1 | 1) => {
    if (busy || !positions.length) return;
    const next = current < 0 ? (step === 1 ? 0 : positions.length - 1) : (current + step + positions.length) % positions.length;
    const index = positions[next]!;
    setSelected(itemKey(visible[index]!));
    scroll.reveal(index);
  };
  const clear = () => {
    setSelected(undefined);
    setSearch("");
    setSource("all");
    setDiagnostic("all");
    setMatchCase(false);
    setContext(false);
  };
  return (
    <>
      <div className="flex flex-wrap items-end gap-3 border-b px-4 py-3">
        <div className="flex min-w-0 flex-[1_1_14rem] flex-col gap-2">
          <Label htmlFor={searchId}>{t("logs.search")}</Label>
          <div className="relative">
            <Search className="pointer-events-none absolute top-2.5 left-3 size-4 text-muted-foreground" />
            <Input
              id={searchId}
              type="search"
              className="pl-9"
              placeholder={t("logs.searchHint")}
              value={search}
              disabled={gapsOnly}
              aria-describedby={hintId}
              aria-controls={regionId}
              autoComplete="off"
              autoCorrect="off"
              autoCapitalize="none"
              spellCheck={false}
              onChange={(event) => { setSelected(undefined); setSearch(event.currentTarget.value); }}
              onKeyDown={(event) => {
                if (event.nativeEvent.isComposing || event.keyCode === 229) return;
                if (event.key === "Enter" && filtered) {
                  event.preventDefault();
                  navigate(event.shiftKey ? -1 : 1);
                }
              }}
            />
          </div>
        </div>
        <div className="flex min-w-0 flex-col gap-2">
          <Label htmlFor={sourceId}>{t("logs.channel")}</Label>
          <select
            id={sourceId}
            className="h-9 rounded-md border border-input bg-background px-3 text-sm focus-visible:ring-[3px] focus-visible:ring-ring/50"
            value={source}
            disabled={gapsOnly}
            onChange={(event) => { setSelected(undefined); setSource(event.currentTarget.value as LogSource); }}
          >
            <option value="all">{t("logs.allChannels")}</option>
            <option value="build">build</option>
            <option value="runtime">runtime</option>
            <option value="stdout">runtime · [stdout]</option>
            <option value="stderr">runtime · [stderr]</option>
            <option value="unknown">{t("logs.unmarked")}</option>
          </select>
        </div>
        <label className="flex h-9 items-center gap-1.5 text-sm">
          <input type="checkbox" className="accent-primary" checked={matchCase} disabled={gapsOnly}
            onChange={(event) => { setSelected(undefined); setMatchCase(event.currentTarget.checked); }} />
          {t("logs.matchCase")}
        </label>
        {search || filtered || matchCase ? (
          <Button type="button" size="icon" variant="ghost" title={t("logs.clear")} onClick={clear}>
            <X />
            <span className="sr-only">{t("logs.clear")}</span>
          </Button>
        ) : null}
        {active || paused ? (
          <>
            <label className="flex h-9 items-center gap-1.5 text-sm">
              <input
                type="checkbox"
                className="accent-primary"
                checked={scroll.automatic}
                disabled={paused}
                onChange={(event) => {
                  if (event.currentTarget.checked) { setSelected(undefined); scroll.jump(); }
                  else scroll.hold();
                }}
              />
              {t("logs.automatic")}
            </label>
            <Button type="button" variant="outline" onClick={togglePause}>
              {paused ? <Play /> : <Pause />}
              {t(paused ? "logs.resume" : "logs.pause")}
            </Button>
          </>
        ) : null}
        {!scroll.automatic ? (
          <Button type="button" variant="outline" onClick={() => { setSelected(undefined); scroll.jump(); }}>
            <ArrowDownToLine />
            {t("logs.latest")}
          </Button>
        ) : null}
        <div className="flex basis-full flex-wrap items-center gap-2" role="group" aria-label={t("logs.signals")}>
          {SIGNALS.map((key) => {
            const { label, icon: Icon } = INDICATORS[key];
            const pressed = diagnostic === key;
            return (
              <Button
                type="button"
                key={key}
                size="sm"
                variant={pressed ? "default" : "outline"}
                className="text-xs tabular-nums"
                aria-controls={regionId}
                aria-pressed={pressed}
                onClick={() => { setSelected(undefined); setDiagnostic(pressed ? "all" : key); }}
              >
                <Icon />
                {key === "gaps" ? t("logs.gapCount", { count: formatNumber(counts.gaps) }) :
                  t(label) + " " + formatNumber(counts[key])}
              </Button>
            );
          })}
        </div>
        <div className="flex basis-full flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
          <span>{t("logs.signalHint")}</span>
          <span id={hintId} className={cn((!filtered || gapsOnly) && "sr-only")}>{t("logs.matchHint")}</span>
        </div>
        <div className="flex basis-full flex-wrap items-center gap-2 text-xs text-muted-foreground">
          {!gapsOnly ? (
            <Badge variant="secondary" className="tabular-nums">
              {filtered ? formatNumber(positions.length) + " / " : ""}
              {t("logs.count", { count: formatNumber(items.length - counts.gaps) })}
            </Badge>
          ) : null}
          {filtered && counts.gaps > 0 && !gapsOnly ? <span>{t("logs.gapsVisible")}</span> : null}
          {active && lastLineAt ? <span>{t("logs.lastLine")} <Time value={lastLineAt} mode="relative" /></span> : null}
          {paused ? <span className="font-medium text-info">{t("logs.paused", { count: formatNumber(pending) })}</span> : null}
          {scroll.unseen > 0 ? (
            <span className="font-medium text-info">{t("logs.unseen", { count: formatNumber(scroll.unseen) })}</span>
          ) : null}
          {dropped > 0 ? (
            <span className="text-warning">
              {paused || (!active && !operation && !view.received)
                ? t("logs.removed", { count: formatNumber(dropped) })
                : operation
                ? t("operation.logsDropped", { count: formatNumber(items.length), dropped: formatNumber(dropped) })
                : t("logs.dropped", { dropped: formatNumber(dropped) })}
            </span>
          ) : null}
        </div>
        {filtered ? (
          <div className="flex basis-full flex-wrap items-center gap-2 text-xs">
            <Button type="button" size="sm" variant="outline" aria-controls={regionId} disabled={!positions.length || busy} onClick={() => navigate(-1)}>
              <ChevronUp /> {t("logs.previousMatch")}
            </Button>
            <Button type="button" size="sm" variant="outline" aria-controls={regionId} disabled={!positions.length || busy} onClick={() => navigate(1)}>
              <ChevronDown /> {t("logs.nextMatch")}
            </Button>
            {selected !== undefined ? (
              <span className="tabular-nums">{current < 0 ? t("logs.matchGone") :
                t("logs.matchPosition", { current: formatNumber(current + 1), total: formatNumber(positions.length) })}</span>
            ) : null}
            {!gapsOnly && (matcher || diagnostic !== "all") ? (
              <>
                <label className="flex items-center gap-1.5">
                  <input type="checkbox" className="accent-primary" checked={context}
                    onChange={(event) => setContext(event.currentTarget.checked)} />
                  {t("logs.context")}
                </label>
                {context ? <span className="text-muted-foreground">{t("logs.contextHint")}</span> : null}
              </>
            ) : null}
          </div>
        ) : null}
      </div>
      <div
        id={regionId}
        ref={scroll.region}
        onScroll={scroll.onScroll}
        tabIndex={0}
        role="region"
        aria-label={t(operation ? "operation.logsTitle" : "logs.title")}
        aria-busy={busy}
        className={cn("overflow-auto bg-muted/20 font-mono [overflow-anchor:none] focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none focus-visible:ring-inset",
          operation ? "max-h-80" : "max-h-[70vh] min-h-48")}
      >
        {visible.length === 0 || (!positions.length && filtered && !gapsOnly) ? (
          <p className="p-5 font-sans text-sm text-muted-foreground">
            {filtered ? t("logs.noMatches") : operation ? t("operation.logsEmpty") : active ? t("logs.waiting") : t("logs.empty")}
          </p>
        ) : null}
        <LogRows list={scroll.list} items={visible} neighbors={neighbors} selected={selected} />
      </div>
    </>
  );
});

const LogRows = memo(function LogRows({ list, items, neighbors, selected }: {
  list: RefObject<HTMLOListElement | null>;
  items: readonly LogItem[];
  neighbors: ReadonlySet<LogItem>;
  selected?: string;
}) {
  const { t } = useI18n();
  if (!items.length) return null;
  return (
    <ol ref={list} className="flex flex-col text-xs leading-relaxed">
      {items.map((item) => {
        const key = itemKey(item);
        return (
          <li
            key={key}
            aria-current={key === selected ? "true" : undefined}
            className={cn("border-b border-border/50 last:border-b-0", key === selected && "bg-info/10 ring-2 ring-info ring-inset")}
          >
            {neighbors.has(item) ? <span className="px-4 font-sans text-muted-foreground">{t("logs.contextLine")}</span> : null}
            {item.kind === "gap" ? <GapRow record={item.record} /> : <LogRow record={item.record} />}
          </li>
        );
      })}
    </ol>
  );
});

const LogRow = memo(function LogRow({ record }: { record: LogRecord }) {
  const { t, formatTime } = useI18n();
  const fraction = /T\d\d:\d\d:\d\d(\.\d{1,9})/.exec(record.at)?.[1] ?? "";
  const time = formatTime(record.at);
  const absolute = time.slice(0, 19) + fraction + time.slice(19);
  const [open, setOpen] = useState(false);
  const text = record.entry.text;
  const long = isLong(text);
  const { level, redacted, truncated } = signals(record);
  return (
    <div className="grid grid-cols-[auto_minmax(0,1fr)_auto] gap-x-3 gap-y-1 px-4 py-1.5 sm:grid-cols-[auto_5.5rem_4rem_minmax(0,1fr)]">
      <time dateTime={record.at} title={absolute} aria-label={absolute} className="text-muted-foreground tabular-nums">
        {time.slice(11, 19)}{fraction.slice(0, 4)}
      </time>
      <UntrustedText source="service" text={record.service ?? ""} mono truncate className="text-muted-foreground" />
      <span className="text-muted-foreground">{record.stream}</span>
      <div className="col-span-3 flex min-w-0 flex-col gap-1 sm:col-span-1">
        <div className={cn("min-w-0", long && !open && "line-clamp-6 overflow-hidden")}>
          <UntrustedText block={long && !open ? { ...record.entry, text: foldedText(text), truncated: false } : record.entry} mono />
        </div>
        {long || truncated || redacted || level ? (
          <div className="flex flex-wrap items-center gap-2 font-sans">
            {level ? (
              <Badge variant="outline" className={cn("gap-1", level === "errors" ? TONE_CLASSES.bad : TONE_CLASSES.warn)}>
                {level === "errors" ? <CircleAlert /> : <TriangleAlert />}
                {t(INDICATORS[level].label)}
              </Badge>
            ) : null}
            {truncated ? (
              <Badge variant="outline" className={cn("gap-1", TONE_CLASSES.warn)}>
                <Scissors />
                {t("logs.flagTruncated")}
              </Badge>
            ) : null}
            {redacted ? (
              <Badge variant="outline" className={cn("gap-1", TONE_CLASSES.progress)}>
                <EyeOff />
                {t("logs.flagRedacted")}
              </Badge>
            ) : null}
            {long ? (
              <Button type="button" variant="ghost" size="xs" aria-expanded={open} onClick={() => setOpen((v) => !v)}>
                {open ? t("logs.fold") : t("logs.unfold")}
              </Button>
            ) : null}
          </div>
        ) : null}
      </div>
    </div>
  );
});

const GAP_REASON: Readonly<Record<GapRecord["reason"], MessageKey>> = {
  retention: "logs.gapRetention",
  "spool-limit": "logs.gapSpoolLimit",
  "upstream-gap": "logs.gapUpstream",
};

const GapRow = memo(function GapRow({ record }: { record: GapRecord }) {
  const { t } = useI18n();
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 bg-warning/5 px-4 py-2 font-sans text-warning">
      <CircleSlash className="size-4" />
      <span className="font-medium">{t("logs.gapTitle")}</span>
      <code className="font-mono">{record.reason}</code>
      <span className="text-foreground/80">{t(GAP_REASON[record.reason])}</span>
      <span className="text-muted-foreground">
        <Time value={record.at} />
      </span>
    </div>
  );
});
