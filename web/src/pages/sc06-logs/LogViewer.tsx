import { ArrowDownToLine, CircleSlash, EyeOff, Pause, Play, Scissors, Search, X } from "lucide-react";
import { memo, useDeferredValue, useId, useLayoutEffect, useMemo, useRef, useState } from "react";
import { TONE_CLASSES, ToneBadge } from "@/components/PhaseBadge";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useI18n } from "@/i18n/I18nProvider";
import type { MessageKey } from "@/i18n/messages";
import { cn } from "@/lib/utils";
import {
  filterLogs, foldedText, isLong, isRedacted, itemKey,
  type GapRecord, type LogFilter, type LogItem, type LogRecord, type LogWindow,
} from "./logs";
import type { useLogBuffer } from "./useLogBuffer";

const ko = {
  search: "불러온 로그 검색",
  hint: "내용, 서비스 또는 작업 ID",
  filter: "로그 필터",
  all: "모든 로그",
  clear: "검색과 필터 지우기",
  pause: "표시 일시중지",
  resume: "표시 재개",
  latest: "맨 아래로",
  paused: "표시를 멈춘 뒤 받은 기록",
  removed: "화면에서 비운 이전 기록",
  empty: "조건에 맞는 로그가 없습니다.",
  gaps: "검색 중에도 관측 공백은 표시합니다.",
};
const en: Record<keyof typeof ko, string> = {
  search: "Search loaded logs",
  hint: "Text, service or operation ID",
  filter: "Filter logs",
  all: "All logs",
  clear: "Clear search and filter",
  pause: "Pause display",
  resume: "Resume display",
  latest: "Jump to bottom",
  paused: "Records received while paused",
  removed: "Older records removed from view",
  empty: "No loaded logs match these filters.",
  gaps: "Observation gaps remain visible during searches.",
};

type Props = Pick<ReturnType<typeof useLogBuffer>, "view" | "paused" | "pending" | "togglePause" | "dropped"> & {
  active: boolean;
  operation?: boolean;
};

/** Both operation and application views handle log text identically. The
 * search stays in memory, never in a URL, API parameter or CLI command. */
export const LogViewer = memo(function LogViewer({ view, paused, pending, togglePause, dropped, active, operation }: Props) {
  const { t, locale, formatNumber } = useI18n();
  const labels = locale === "ko" ? ko : en;
  const [search, setSearch] = useState("");
  const [filter, setFilter] = useState<LogFilter>("all");
  const needle = useDeferredValue(search);
  const searchId = useId();
  const filterId = useId();
  const items = view.items;
  const visible = useMemo(() => filterLogs(items, needle, filter), [items, needle, filter]);
  const gaps = useMemo(() => items.reduce((count, row) => count + Number(row.kind === "gap"), 0), [items]);
  const matches = visible.length - gaps;
  const filtered = !!needle.trim() || filter !== "all";
  const region = useRef<HTMLDivElement>(null);
  const [pinned, setPinned] = useState(true);
  const previous = useRef<LogWindow>(view);
  const position = useRef({ top: 0, height: 0 });
  useLayoutEffect(() => {
    const el = region.current;
    if (!el) return;
    // Keep the reader's position when inserting an older page above it.
    const first = previous.current.items[0];
    const prepended = first && first !== view.items[0] && view.items.includes(first);
    previous.current = view;
    if (prepended) {
      el.scrollTop = position.current.top + Math.max(0, el.scrollHeight - position.current.height);
      setPinned(false);
    } else if (pinned && !paused) {
      el.scrollTop = el.scrollHeight;
    }
    position.current = { top: el.scrollTop, height: el.scrollHeight };
  }, [visible, view, pinned, paused]);

  return (
    <>
      <div className="flex flex-wrap items-end gap-3 border-b px-4 py-3">
        <div className="flex min-w-0 flex-[1_1_14rem] flex-col gap-2">
          <Label htmlFor={searchId}>{labels.search}</Label>
          <div className="relative">
            <Search className="pointer-events-none absolute top-2.5 left-3 size-4 text-muted-foreground" />
            <Input
              id={searchId}
              type="search"
              className="pl-9"
              placeholder={labels.hint}
              value={search}
              disabled={filter === "gaps"}
              autoComplete="off"
              spellCheck={false}
              onChange={(event) => setSearch(event.target.value)}
            />
          </div>
        </div>
        <div className="flex min-w-0 flex-col gap-2">
          <Label htmlFor={filterId}>{labels.filter}</Label>
          <select
            id={filterId}
            className="h-9 rounded-md border border-input bg-background px-3 text-sm focus-visible:ring-[3px] focus-visible:ring-ring/50"
            value={filter}
            onChange={(event) => setFilter(event.target.value as LogFilter)}
          >
            <option value="all">{labels.all}</option>
            <option value="build">build</option>
            <option value="runtime">runtime</option>
            <option value="truncated">{t("logs.flagTruncated")}</option>
            <option value="redacted">{t("logs.flagRedacted")}</option>
            <option value="gaps">{t("logs.gapTitle")}</option>
          </select>
        </div>
        {search || filter !== "all" ? (
          <Button type="button" size="icon" variant="ghost" title={labels.clear} onClick={() => {
            setSearch("");
            setFilter("all");
          }}>
            <X />
            <span className="sr-only">{labels.clear}</span>
          </Button>
        ) : null}
        {active || paused ? (
          <Button type="button" variant="outline" onClick={togglePause}>
            {paused ? <Play /> : <Pause />}
            {paused ? labels.resume : labels.pause}
          </Button>
        ) : null}
        {!pinned ? (
          <Button type="button" variant="ghost" onClick={() => {
            const el = region.current;
            if (el) el.scrollTop = el.scrollHeight;
            setPinned(true);
          }}>
            <ArrowDownToLine />
            {labels.latest}
          </Button>
        ) : null}
        <div className="flex basis-full flex-wrap items-center gap-2 text-xs text-muted-foreground">
          {filter !== "gaps" ? (
            <Badge variant="secondary" className="tabular-nums">
              {filtered ? formatNumber(matches) + " / " : ""}
              {t("logs.count", { count: formatNumber(items.length - gaps) })}
            </Badge>
          ) : null}
          {gaps > 0 ? <ToneBadge tone="warn">{t("logs.gapCount", { count: formatNumber(gaps) })}</ToneBadge> : null}
          {filtered && gaps > 0 && filter !== "gaps" ? <span>{labels.gaps}</span> : null}
          {paused ? <span className="font-medium text-info">{labels.paused} {formatNumber(pending)}</span> : null}
          {dropped > 0 ? (
            <span className="text-warning">
              {paused || (!active && !operation && !view.received)
                ? labels.removed + " " + formatNumber(dropped)
                : operation
                ? t("operation.logsDropped", { count: formatNumber(items.length), dropped: formatNumber(dropped) })
                : t("logs.dropped", { dropped: formatNumber(dropped) })}
            </span>
          ) : null}
        </div>
      </div>
      <div
        ref={region}
        onScroll={(event) => {
          const el = event.currentTarget;
          position.current = { top: el.scrollTop, height: el.scrollHeight };
          setPinned(el.scrollHeight - el.scrollTop - el.clientHeight < 24);
        }}
        tabIndex={0}
        role="region"
        aria-label={t(operation ? "operation.logsTitle" : "logs.title")}
        aria-busy={search !== needle}
        className={cn("overflow-auto bg-muted/20 font-mono focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none focus-visible:ring-inset",
          operation ? "max-h-80" : "max-h-[70vh] min-h-48")}
      >
        {visible.length === 0 || (matches === 0 && filtered && filter !== "gaps") ? (
          <p className="p-5 font-sans text-sm text-muted-foreground">
            {filtered ? labels.empty : operation ? t("operation.logsEmpty") : active ? t("logs.waiting") : t("logs.empty")}
          </p>
        ) : null}
        <LogRows items={visible} />
      </div>
    </>
  );
});

const LogRows = memo(function LogRows({ items }: { items: readonly LogItem[] }) {
  if (!items.length) return null;
  return (
    <ol className="flex flex-col text-xs leading-relaxed">
      {items.map((item) => (
        <li key={itemKey(item)} className="border-b border-border/50 last:border-b-0">
          {item.kind === "gap" ? <GapRow record={item.record} /> : <LogRow record={item.record} />}
        </li>
      ))}
    </ol>
  );
});

const LogRow = memo(function LogRow({ record }: { record: LogRecord }) {
  const { t, formatTime } = useI18n();
  const absolute = formatTime(record.at);
  const [open, setOpen] = useState(false);
  const text = record.entry.text;
  const long = isLong(text);
  const redacted = isRedacted(text);
  const truncated = record.entry.truncated;
  return (
    <div className="grid grid-cols-[auto_minmax(0,1fr)_auto] gap-x-3 gap-y-1 px-4 py-1.5 sm:grid-cols-[auto_5.5rem_4rem_minmax(0,1fr)]">
      <time dateTime={record.at} title={absolute} aria-label={absolute} className="text-muted-foreground tabular-nums">
        {absolute.slice(11, 19)}
      </time>
      <UntrustedText source="service" text={record.service ?? ""} mono truncate className="text-muted-foreground" />
      <span className="text-muted-foreground">{record.stream}</span>
      <div className="col-span-3 flex min-w-0 flex-col gap-1 sm:col-span-1">
        <div className={cn("min-w-0", long && !open && "line-clamp-6 overflow-hidden")}>
          <UntrustedText block={long && !open ? { ...record.entry, text: foldedText(text), truncated: false } : record.entry} mono />
        </div>
        {long || truncated || redacted ? (
          <div className="flex flex-wrap items-center gap-2 font-sans">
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
