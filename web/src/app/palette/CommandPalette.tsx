// SC-09 command palette (docs/design/05-ux.md §9, §10): Ctrl+K / ⌘K or the
// top-bar button opens a search box over the sidebar's screens and the
// organization's servers, clusters, projects, environments, apps and recent
// operations. Keyboard first: ↑ ↓ Home End move, Enter opens, Esc closes.
// It only navigates, and keeps its "recently visited"
// list in memory.
import {
  Activity, Box, Boxes, Building2, CircleX, FolderKanban, History, Layers, LayoutDashboard,
  RefreshCw, Search, Server, TriangleAlert, X, type LucideIcon,
} from "lucide-react";
import { memo, useCallback, useEffect, useId, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { ApiError, isAbortError } from "@/api/errors";
import { PartialNote } from "@/components/PartialNote";
import { PhaseBadge } from "@/components/PhaseBadge";
import { UntrustedText } from "@/components/UntrustedText";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Spinner } from "@/components/ui/spinner";
import { useI18n } from "@/i18n/I18nProvider";
import { navigate } from "@/router/navigation";
import { parseRoute } from "@/router/routes";
import { cn } from "@/lib/utils";
import { useAppContext } from "../AppContext";
import {
  buildGroups,
  GROUP_LABELS,
  isPartial,
  loadObjects,
  moveIndex,
  objectItems,
  organizationItems,
  pushRecent,
  screenEntries,
  screenItem,
  type Group,
  type ItemKind,
  type ListKey,
  type ObjectLists,
  type PaletteItem,
} from "./items";

const ICONS: Readonly<Record<ItemKind | "recent", LucideIcon>> = {
  recent: History,
  screen: LayoutDashboard,
  organization: Building2,
  server: Server,
  cluster: Boxes,
  project: FolderKanban,
  environment: Layers,
  app: Box,
  operation: Activity,
};

const LIST_LABELS: Readonly<Record<ListKey, ItemKind>> = {
  servers: "server",
  clusters: "cluster",
  projects: "project",
  environments: "environment",
  apps: "app",
  operations: "operation",
};

/** The location hash as the items spell it ("#/" for the overview). */
function normalizeHash(hash: string): string {
  return hash === "" || hash === "#" ? "#/" : hash;
}

function isMac(): boolean {
  return typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.userAgent);
}

type Objects =
  | { key: string; status: "loading"; lists?: ObjectLists }
  | { key: string; status: "ready"; items: PaletteItem[]; partial: boolean; failed: ListKey[]; error: unknown }
  | { key: string; status: "error"; error: unknown };

interface Opening {
  here: string;
  origin: HTMLElement | null;
  recent: readonly string[];
}

/**
 * The top-bar trigger and the dialog. `location` is the current hash; every
 * location the user visits is remembered (in memory) for the "recent" group.
 */
export function CommandPalette({ location }: { location: string }) {
  const { t } = useI18n();
  const here = normalizeHash(location);
  const [opening, setOpening] = useState<Opening | null>(null);
  const open = opening?.here === here;
  const recent = useRef<string[]>([]);
  const trigger = useRef<HTMLButtonElement>(null);
  const { currentOrg } = useAppContext();
  const objects = usePaletteObjects(currentOrg?.metadata.uid, open);

  useEffect(() => {
    recent.current = pushRecent(recent.current, here);
    setOpening(null);
  }, [here]);

  const close = useCallback(() => setOpening(null), []);
  const show = useCallback((source: Element | null) => {
    setOpening({
      here,
      origin: source instanceof HTMLElement && source !== document.body ? source : trigger.current,
      recent: recent.current.filter((id) => id !== here),
    });
  }, [here]);

  useEffect(() => {
    function onKeyDown(event: globalThis.KeyboardEvent) {
      if (event.defaultPrevented || event.isComposing || event.keyCode === 229 || event.altKey || event.shiftKey) return;
      if (!(event.ctrlKey || event.metaKey) || (event.key.toLowerCase() !== "k" && event.code !== "KeyK")) return;
      // Do not stack a second focus trap over the mobile menu or a page dialog.
      if (!open && document.querySelector('[role="dialog"][data-state="open"], [role="alertdialog"][data-state="open"]')) return;
      event.preventDefault();
      if (event.repeat) return;
      if (open) close();
      else show(document.activeElement);
    }
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [open, close, show]);

  const label = t("palette.trigger");
  return (
    <>
      <Button
        ref={trigger}
        type="button"
        variant="outline"
        size="sm"
        aria-haspopup="dialog"
        aria-expanded={open}
        title={label}
        aria-keyshortcuts="Control+K Meta+K"
        onClick={(event) => show(event.currentTarget)}
        className="h-10 min-w-10 gap-2 text-muted-foreground has-[>svg]:px-0 max-[23rem]:h-9 max-[23rem]:min-w-9 md:h-8 md:min-w-8 @3xl/shell:has-[>svg]:px-2.5"
      >
        <Search />
        <span className="sr-only @3xl/shell:not-sr-only @3xl/shell:whitespace-nowrap">{label}</span>
        <kbd
          aria-hidden="true"
          className="pointer-events-none hidden rounded border bg-muted px-1.5 font-mono text-[0.6875rem] font-medium text-muted-foreground @4xl/shell:inline-block"
        >
          {isMac() ? "⌘K" : "Ctrl K"}
        </kbd>
      </Button>
      <Dialog open={open} onOpenChange={close}>
        {open && opening ? <PaletteDialog opening={opening} objects={objects} onClose={close} /> : null}
      </Dialog>
    </>
  );
}

interface DialogProps {
  opening: Opening;
  objects: ReturnType<typeof usePaletteObjects>;
  onClose: () => void;
}

function PaletteDialog({ opening, objects, onClose }: DialogProps) {
  const { t, locale } = useI18n();
  const { currentOrg, orgs, orgsComplete } = useAppContext();
  const orgId = currentOrg?.metadata.uid;
  const [query, setQuery] = useState("");
  const [activeId, setActiveId] = useState<string | undefined>();
  const { recent, here, origin } = opening;
  const base = useId();
  const listId = `${base}-list`;
  const inputRef = useRef<HTMLInputElement>(null);
  const hovering = useRef(false);

  const shortcuts = useMemo(
    () => [
      ...screenEntries(orgId, parseRoute(here)).map((entry) => screenItem(entry, t(entry.label))),
      ...organizationItems(orgs, orgId),
    ],
    [orgId, orgs, here, t],
  );
  const loaded = objects.state?.status === "ready" ? objects.state : undefined;
  const all = useMemo(() => [...shortcuts, ...objects.items], [shortcuts, objects.items]);
  const groups = useMemo(
    () => buildGroups(all, query, recent, (kind) => t(GROUP_LABELS[kind])),
    [all, query, recent, t],
  );
  const flat = useMemo(() => groups.flatMap((g) => g.items), [groups]);
  const found = flat.findIndex((entry) => entry.key === activeId);
  const index = flat.length === 0 ? -1 : Math.max(0, found);
  const optionId = index < 0 ? undefined : `${base}-opt-${index}`;

  useEffect(() => {
    if (optionId && !hovering.current) document.getElementById(optionId)?.scrollIntoView?.({ block: "nearest" });
    hovering.current = false;
  }, [optionId, groups]);

  const hover = useCallback((key: string) => {
    hovering.current = true;
    setActiveId(key);
  }, []);

  const onQuery = (value: string) => {
    setQuery(value);
    setActiveId(undefined);
  };

  const choose = useCallback((entry: PaletteItem | undefined) => {
    if (!entry) return;
    onClose();
    navigate(entry.to);
  }, [onClose]);

  const refresh = () => {
    setActiveId(undefined);
    objects.retry();
    inputRef.current?.focus();
  };

  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    // The Enter (or arrow) that confirms a Korean syllable must not act
    // (final/05 §10); keyCode 229 covers browsers that end composition first.
    if (event.nativeEvent.isComposing || event.keyCode === 229) return;
    if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
    const select = (next: number) => {
      event.preventDefault();
      setActiveId(flat[next]?.key);
    };
    switch (event.key) {
      case "ArrowDown":
        select(moveIndex(index, 1, flat.length));
        break;
      case "ArrowUp":
        select(moveIndex(index, -1, flat.length));
        break;
      case "Home":
        select(flat.length === 0 ? -1 : 0);
        break;
      case "End":
        select(flat.length - 1);
        break;
      case "Enter":
        event.preventDefault();
        choose(flat[index]);
        break;
    }
  };

  const loading = orgId !== undefined && (objects.state === undefined || objects.state.status === "loading");
  const failedKinds = loaded?.failed ?? [];
  const failure = objects.state?.status === "error" ? objects.state.error : loaded?.error;
  const hasFailure = failedKinds.length > 0 || objects.state?.status === "error";
  const kinds = failedKinds.map((key) => t(GROUP_LABELS[LIST_LABELS[key]]).toLocaleLowerCase()).join(", ");
  const optionCount = flat.length;
  const clearLabel = locale === "ko" ? "검색어 지우기" : "Clear search";
  let offset = 0;

  return (
    <DialogContent
      showCloseButton={false}
      onOpenAutoFocus={(event) => {
        event.preventDefault();
        inputRef.current?.focus();
      }}
      onCloseAutoFocus={(event) => {
        event.preventDefault();
        // The shell focuses a new page. Escape or choosing the current page
        // should instead restore the control that opened the palette.
        if (normalizeHash(window.location.hash) === here && origin?.isConnected) origin.focus({ preventScroll: true });
      }}
      onEscapeKeyDown={(event) => {
        if (event.isComposing || event.keyCode === 229) event.preventDefault();
      }}
      onKeyDown={(event) => {
        // Keep the global sidebar shortcut out of this modal.
        if ((event.ctrlKey || event.metaKey) && event.key === "b") event.stopPropagation();
      }}
      className="top-[max(0.5rem,env(safe-area-inset-top))] flex max-h-[calc(100dvh-2rem)] max-w-[calc(100%-1rem)] translate-y-0 flex-col gap-0 overflow-hidden rounded-xl p-0 data-[state=open]:duration-150 data-[state=closed]:duration-100 sm:top-[8dvh] sm:max-h-[min(34rem,84dvh)] sm:max-w-xl"
    >
      <DialogHeader className="sr-only">
        <DialogTitle>{t("palette.title")}</DialogTitle>
        <DialogDescription>{t("palette.description")}</DialogDescription>
      </DialogHeader>
      <div className="flex shrink-0 items-center gap-1 border-b pr-1.5 pl-3 sm:gap-2">
        <Search className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        <input
          ref={inputRef}
          type="text"
          role="combobox"
          aria-label={t("palette.inputLabel")}
          aria-expanded="true"
          aria-haspopup="listbox"
          aria-controls={listId}
          aria-autocomplete="list"
          aria-activedescendant={optionId}
          autoComplete="off"
          autoCapitalize="off"
          spellCheck={false}
          enterKeyHint="go"
          placeholder={t("palette.placeholder")}
          value={query}
          onChange={(event) => onQuery(event.target.value)}
          onKeyDown={onKeyDown}
          className="h-12 min-w-0 flex-1 bg-transparent text-base outline-none placeholder:text-muted-foreground md:text-sm"
        />
        {query ? (
          <Button
            type="button"
            size="icon-sm"
            variant="ghost"
            className="max-sm:size-9"
            aria-label={clearLabel}
            title={clearLabel}
            onClick={() => {
              onQuery("");
              inputRef.current?.focus();
            }}
          >
            <CircleX />
          </Button>
        ) : null}
        {orgId && !hasFailure ? (
          <Button
            type="button"
            size="icon-sm"
            variant="ghost"
            className="max-sm:size-9"
            disabled={loading}
            aria-label={t("app.refresh")}
            title={t("app.refresh")}
            onClick={refresh}
          >
            <RefreshCw />
          </Button>
        ) : null}
        <Button
          type="button"
          size="icon-sm"
          variant="ghost"
          className="max-sm:size-9"
          aria-label={t("palette.hintClose")}
          title={t("palette.hintClose")}
          onClick={onClose}
        >
          <X />
        </Button>
      </div>
      {loading ? (
        <p role="status" className="flex shrink-0 items-center gap-2 border-b px-4 py-2 text-xs text-muted-foreground">
          <Spinner />
          {t("palette.loading")}
        </p>
      ) : null}
      {hasFailure ? (
        <div className="flex shrink-0 flex-wrap items-center gap-x-3 gap-y-1 border-b px-4 py-2 text-xs text-warning">
          <TriangleAlert className="size-4 shrink-0" aria-hidden="true" />
          <span role="alert" className="min-w-0 flex-1">
            {t("palette.loadFailed", { kinds: kinds || "—" })}
            {failure instanceof ApiError && failure.code ? <span className="ml-1 font-mono">{failure.code}</span> : null}
          </span>
          <Button type="button" variant="ghost" size="xs" className="max-sm:h-9" onClick={refresh}>
            {t("palette.retry")}
          </Button>
        </div>
      ) : null}
      {!orgsComplete || loaded?.partial ? (
        <div className="shrink-0 border-b px-4 py-2 text-xs">
          <PartialNote>
            {!orgsComplete ? t("app.orgsPartial") : null} {loaded?.partial ? t("palette.partial") : null}
          </PartialNote>
        </div>
      ) : null}
      <p role="status" className="sr-only">
        {optionCount === 0 ? "" : t("palette.results", { count: optionCount })}
      </p>
      <div
        id={listId}
        role="listbox"
        aria-busy={loading}
        aria-label={t("palette.listLabel")}
        className="min-h-0 flex-1 overflow-y-auto overscroll-contain p-2"
      >
        {groups.length === 0 && !loading ? (
          <p role="status" className="px-3 py-8 text-center text-sm text-muted-foreground">
            {query.trim() === "" ? t("palette.emptyNoQuery") : t("palette.empty", { query: query.trim() })}
          </p>
        ) : (
          groups.map((group) => {
            const start = offset;
            offset += group.items.length;
            return (
              <GroupView
                key={group.kind}
                group={group}
                base={base}
                start={start}
                index={index >= start && index < offset ? index : -1}
                onActive={hover}
                onChoose={choose}
              />
            );
          })
        )}
      </div>
      <div className="hidden shrink-0 items-center gap-4 border-t px-4 py-2 text-xs text-muted-foreground sm:flex">
        <Hint keys="↑ ↓" label={t("palette.hintMove")} />
        <Hint keys="Enter" label={t("palette.hintOpen")} />
        <Hint keys="Esc" label={t("palette.hintClose")} />
      </div>
    </DialogContent>
  );
}

function Hint({ keys, label }: { keys: string; label: string }) {
  return (
    <span className="flex items-center gap-1.5">
      <kbd className="rounded border bg-muted px-1.5 font-mono text-[0.6875rem] font-medium">{keys}</kbd>
      {label}
    </span>
  );
}

const GroupView = memo(function GroupView({
  group,
  base,
  start,
  index,
  onActive,
  onChoose,
}: {
  group: Group;
  base: string;
  start: number;
  index: number;
  onActive: (id: string) => void;
  onChoose: (entry: PaletteItem) => void;
}) {
  const { t, formatNumber } = useI18n();
  const headingId = `${base}-group-${group.kind}`;
  const Icon = ICONS[group.kind];
  return (
    <div role="group" aria-labelledby={headingId} className="mb-1 last:mb-0">
      <div id={headingId} role="presentation" className="px-2.5 py-1.5 text-xs font-medium text-muted-foreground">
        {t(group.heading)}
      </div>
      {group.items.map((entry, i) => {
        const position = start + i;
        const active = position === index;
        const EntryIcon = entry.icon ?? (group.kind === "recent" ? ICONS[entry.kind] : Icon);
        return (
          <div
            key={entry.key}
            id={`${base}-opt-${position}`}
            role="option"
            aria-selected={active}
            onClick={() => onChoose(entry)}
            onPointerMove={(event) => {
              if (!active && event.pointerType === "mouse") onActive(entry.key);
            }}
            className={cn(
              "flex cursor-pointer items-center gap-3 rounded-md px-2.5 py-2 text-sm max-sm:min-h-11",
              active && "bg-accent text-accent-foreground",
            )}
          >
            <EntryIcon className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
            <span className="flex min-w-0 flex-1 flex-col items-start gap-0.5 sm:flex-row sm:items-baseline sm:gap-2">
              {entry.kind === "screen" ? (
                <span className="max-w-full truncate">{entry.label}</span>
              ) : (
                <UntrustedText text={entry.label} source={entry.kind} truncate />
              )}
              {entry.detail ? (
                <UntrustedText
                  text={entry.detail}
                  source={`${entry.kind}.detail`}
                  truncate
                  className="shrink text-xs text-muted-foreground"
                />
              ) : null}
            </span>
            {entry.phase ? <PhaseBadge phase={entry.phase} /> : null}
          </div>
        );
      })}
      {group.hidden > 0 ? (
        <p className="px-2.5 py-1.5 text-xs text-muted-foreground">{t("palette.more", { count: formatNumber(group.hidden) })}</p>
      ) : null}
    </div>
  );
});

/**
 * Reads the organization's objects the first time the dialog opens and keeps
 * them while the dialog is closed; a different organization or a retry reads
 * again. The request is not cancelled when the dialog closes.
 */
function usePaletteObjects(orgId: string | undefined, open: boolean) {
  const { client } = useAppContext();
  const [state, setState] = useState<Objects | undefined>(undefined);
  const [attempt, setAttempt] = useState(0);
  const key = `${orgId ?? ""}#${attempt}`;
  const controller = useRef<AbortController | undefined>(undefined);

  // A closed palette can finish the current scan, but switching scope must
  // cancel the previous organization's work without waiting for another open.
  useEffect(() => () => {
    controller.current?.abort();
    controller.current = undefined;
  }, [client, key]);

  useEffect(() => {
    if (!open || orgId === undefined || controller.current) return;
    const own = new AbortController();
    controller.current = own;
    setState({ key, status: "loading" });
    loadObjects(client, orgId, own.signal, (lists) => {
      if (!own.signal.aborted) setState({ key, status: "loading", lists });
    }).then(
      ({ lists, failed, error }) => {
        if (own.signal.aborted) return;
        // Retain only the searchable fields and routes, not full resource
        // specs and status histories for the lifetime of the session.
        setState({ key, status: "ready", items: objectItems(lists), partial: isPartial(lists), failed, error });
      },
      (error: unknown) => {
        if (!own.signal.aborted && !isAbortError(error)) setState({ key, status: "error", error });
      },
    );
  }, [client, orgId, key, open]);

  const current = state?.key === key ? state : undefined;
  const items = useMemo(() => {
    if (current?.status === "ready") return current.items;
    return open && current?.status === "loading" && current.lists ? objectItems(current.lists) : [];
  }, [current, open]);
  return { state: current, items, retry: () => setAttempt((n) => n + 1) };
}
