// SC-09 command palette (docs/design/05-ux.md §9, §10): Ctrl+K / ⌘K or the
// top-bar button opens a search box over the sidebar's screens and the
// organization's servers, clusters, projects, environments, apps and recent
// operations. Keyboard first: ↑ ↓ Home End move, Enter opens, Esc closes.
// It only navigates (the web is read-only), and keeps its "recently visited"
// list in memory.
import { Activity, Box, Boxes, FolderKanban, History, Layers, LayoutDashboard, Search, Server, TriangleAlert, type LucideIcon } from "lucide-react";
import { useCallback, useEffect, useId, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { ApiError, isAbortError } from "@/api/errors";
import { PartialNote } from "@/components/PartialNote";
import { PhaseBadge } from "@/components/PhaseBadge";
import { UntrustedText } from "@/components/UntrustedText";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Spinner } from "@/components/ui/spinner";
import { useI18n } from "@/i18n/I18nProvider";
import { navigate } from "@/router/navigation";
import { cn } from "@/lib/utils";
import { useAppContext } from "../AppContext";
import {
  buildGroups,
  GROUP_LABELS,
  isPartial,
  loadObjects,
  moveIndex,
  objectItems,
  pushRecent,
  screenEntries,
  screenItem,
  type Group,
  type ItemKind,
  type ListKey,
  type ObjectsResult,
  type PaletteItem,
} from "./items";

const ICONS: Readonly<Record<ItemKind | "recent", LucideIcon>> = {
  recent: History,
  screen: LayoutDashboard,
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
  | { key: string; status: "loading" }
  | { key: string; status: "ready"; result: ObjectsResult }
  | { key: string; status: "error"; error: unknown };

/**
 * The top-bar trigger and the dialog. `location` is the current hash; every
 * location the user visits is remembered (in memory) for the "recent" group.
 */
export function CommandPalette({ location }: { location: string }) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [activeId, setActiveId] = useState<string | undefined>(undefined);
  const [recent, setRecent] = useState<string[]>([]);
  const navigated = useRef(false);
  const { currentOrg } = useAppContext();
  const objects = usePaletteObjects(currentOrg?.metadata.uid, open);

  const here = normalizeHash(location);
  useEffect(() => {
    setRecent((current) => pushRecent(current, here));
  }, [here]);

  const change = useCallback((next: boolean) => {
    setOpen(next);
    if (next) navigated.current = false;
    else {
      setQuery("");
      setActiveId(undefined);
    }
  }, []);

  const openRef = useRef(open);
  openRef.current = open;
  useEffect(() => {
    const onKeyDown = (event: globalThis.KeyboardEvent) => {
      if (event.isComposing || event.altKey || event.shiftKey) return;
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        change(!openRef.current);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [change]);

  const label = t("palette.trigger");
  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        aria-haspopup="dialog"
        aria-keyshortcuts="Control+K Meta+K"
        onClick={() => change(true)}
        className="gap-2 text-muted-foreground max-sm:size-8 max-sm:px-0"
      >
        <Search />
        <span className="max-sm:sr-only">{label}</span>
        <kbd
          aria-hidden="true"
          className="pointer-events-none hidden rounded border bg-muted px-1.5 font-mono text-[0.6875rem] font-medium text-muted-foreground md:inline-block"
        >
          {isMac() ? "⌘K" : "Ctrl K"}
        </kbd>
      </Button>
      <Dialog open={open} onOpenChange={change}>
        {open ? (
          <PaletteDialog
            query={query}
            onQuery={(value) => {
              setQuery(value);
              setActiveId(undefined);
            }}
            activeId={activeId}
            onActive={setActiveId}
            recent={recent.filter((id) => id !== here)}
            objects={objects}
            navigated={navigated}
            onClose={() => change(false)}
          />
        ) : null}
      </Dialog>
    </>
  );
}

interface DialogProps {
  query: string;
  onQuery: (value: string) => void;
  activeId: string | undefined;
  onActive: (id: string | undefined) => void;
  recent: readonly string[];
  objects: { state: Objects | undefined; retry: () => void };
  navigated: { current: boolean };
  onClose: () => void;
}

function PaletteDialog({ query, onQuery, activeId, onActive, recent, objects, navigated, onClose }: DialogProps) {
  const { t } = useI18n();
  const { currentOrg } = useAppContext();
  const orgId = currentOrg?.metadata.uid;
  const base = useId();
  const listId = `${base}-list`;
  const inputRef = useRef<HTMLInputElement>(null);

  const screens = useMemo<PaletteItem[]>(
    () =>
      screenEntries(orgId).map((entry) => screenItem(entry, t(entry.label))),
    [orgId, t],
  );
  const loaded = objects.state?.status === "ready" ? objects.state.result : undefined;
  const all = useMemo(() => [...screens, ...(loaded ? objectItems(loaded.lists) : [])], [screens, loaded]);
  const groups = useMemo(
    () => buildGroups(all, query, recent, (kind) => t(GROUP_LABELS[kind])),
    [all, query, recent, t],
  );
  const flat = useMemo(() => groups.flatMap((g) => g.items), [groups]);
  const found = flat.findIndex((entry) => entry.key === activeId);
  const index = flat.length === 0 ? -1 : Math.max(0, found);
  const optionId = (i: number) => `${base}-opt-${i}`;

  useEffect(() => {
    if (index >= 0) document.getElementById(optionId(index))?.scrollIntoView?.({ block: "nearest" });
    // optionId is derived from `base`, which never changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [index, groups]);

  const choose = (entry: PaletteItem | undefined) => {
    if (!entry) return;
    navigated.current = true;
    onClose();
    navigate(entry.to);
  };

  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    // The Enter (or arrow) that confirms a Korean syllable must not act
    // (final/05 §10); keyCode 229 covers browsers that end composition first.
    if (event.nativeEvent.isComposing || event.keyCode === 229) return;
    const select = (next: number) => {
      event.preventDefault();
      onActive(flat[next]?.key);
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
  let offset = 0;

  return (
    <DialogContent
      showCloseButton={false}
      onOpenAutoFocus={(event) => {
        event.preventDefault();
        inputRef.current?.focus();
      }}
      // After choosing, the shell moves focus to the new page's heading; do
      // not give it back to the trigger.
      onCloseAutoFocus={(event) => {
        if (navigated.current) event.preventDefault();
      }}
      className="top-[8vh] flex max-h-[min(34rem,84vh)] max-w-[calc(100%-1.5rem)] translate-y-0 flex-col gap-0 overflow-hidden rounded-xl p-0 data-[state=open]:duration-150 data-[state=closed]:duration-100 sm:max-w-xl"
    >
      <DialogHeader className="sr-only">
        <DialogTitle>{t("palette.title")}</DialogTitle>
        <DialogDescription>{t("palette.description")}</DialogDescription>
      </DialogHeader>
      <div className="flex shrink-0 items-center gap-2 border-b px-3">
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
          aria-activedescendant={index >= 0 ? optionId(index) : undefined}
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
        <kbd
          aria-hidden="true"
          className="hidden rounded border bg-muted px-1.5 font-mono text-[0.6875rem] font-medium text-muted-foreground sm:inline-block"
        >
          Esc
        </kbd>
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
          <Button type="button" variant="ghost" size="xs" onClick={objects.retry}>
            {t("palette.retry")}
          </Button>
        </div>
      ) : null}
      {loaded && isPartial(loaded.lists) ? (
        <div className="shrink-0 border-b px-4 py-2 text-xs">
          <PartialNote>{t("palette.partial")}</PartialNote>
        </div>
      ) : null}
      <p role="status" className="sr-only">
        {optionCount === 0 ? "" : t("palette.results", { count: optionCount })}
      </p>
      <div
        id={listId}
        role="listbox"
        aria-label={t("palette.listLabel")}
        className="min-h-0 flex-1 overflow-y-auto overscroll-contain p-2"
      >
        {groups.length === 0 ? (
          <p className="px-3 py-8 text-center text-sm text-muted-foreground">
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
                index={index}
                onActive={onActive}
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

function GroupView({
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
  onActive: (id: string | undefined) => void;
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
            onPointerMove={() => {
              if (!active) onActive(entry.key);
            }}
            className={cn(
              "flex cursor-pointer items-center gap-3 rounded-md px-2.5 py-2 text-sm",
              active && "bg-accent text-accent-foreground",
            )}
          >
            <EntryIcon className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
            <span className="flex min-w-0 flex-1 items-baseline gap-2">
              {entry.kind === "screen" ? (
                <span className="truncate">{entry.label}</span>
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
}

/**
 * Reads the organization's objects the first time the dialog opens and keeps
 * them while the dialog is closed; a different organization or a retry reads
 * again. The request is not cancelled when the dialog closes.
 */
function usePaletteObjects(orgId: string | undefined, open: boolean): { state: Objects | undefined; retry: () => void } {
  const { client } = useAppContext();
  const [state, setState] = useState<Objects | undefined>(undefined);
  const [attempt, setAttempt] = useState(0);
  const key = `${orgId ?? ""}#${attempt}`;
  const started = useRef<string | undefined>(undefined);
  const controller = useRef<AbortController | undefined>(undefined);

  useEffect(() => {
    if (!open || orgId === undefined || started.current === key) return;
    started.current = key;
    controller.current?.abort();
    const own = new AbortController();
    controller.current = own;
    setState({ key, status: "loading" });
    loadObjects(client, orgId, own.signal).then(
      (result) => {
        if (!own.signal.aborted) setState({ key, status: "ready", result });
      },
      (error: unknown) => {
        if (!own.signal.aborted && !isAbortError(error)) setState({ key, status: "error", error });
      },
    );
  }, [client, orgId, key, open]);

  useEffect(() => () => controller.current?.abort(), []);

  return { state: state?.key === key ? state : undefined, retry: () => setAttempt((n) => n + 1) };
}
