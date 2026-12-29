// SC-07 audit log (docs/design/05-ux.md §9, §2.4): the organization's audit
// entries with actor, action, target, result, time and request ID. `?action=`,
// `?from=` and `?until=` narrow the list; "load more" follows the page token.
import { Loader2, ScrollText, ShieldCheck, X } from "lucide-react";
import { useEffect, useId, useRef, useState } from "react";
import type { Page } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { DataTable } from "@/components/DataTable";
import { EmptyState } from "@/components/EmptyState";
import { Ident } from "@/components/Ident";
import { ImeSafeForm } from "@/components/ImeSafeForm";
import { NextStep } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { PartialNote } from "@/components/PartialNote";
import { ToneBadge } from "@/components/PhaseBadge";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionBody } from "@/components/Section";
import { HeaderLink, TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code, Dash } from "@/components/Values";
import { Button } from "@/components/ui/button";
import { FieldError } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { Link } from "@/router/Link";
import { navigate } from "@/router/navigation";
import {
  auditQuery,
  hasAuditFilters,
  isAuditDate,
  loadAuditPage,
  parseAuditFilters,
  subjectRoute,
  toRange,
  validAuditRange,
  type AuditFilters,
} from "./security";
import type { AuditEntry } from "@/api/types";
import { securityCli } from "@/lib/cli";

/** The CLI takes full timestamps, so a plain date becomes the same UTC range the page queries. */
function commandFilters(filters: AuditFilters) {
  return { action: filters.action, ...toRange(filters) };
}

/** Entries loaded in total before the list stops offering more. */
const MAX_ENTRIES = 1000;

const RESULT_TONE: Readonly<Record<AuditEntry["result"], "ok" | "warn" | "bad">> = {
  allowed: "ok",
  completed: "ok",
  denied: "warn",
  failed: "bad",
};

export function AuditPage({ params, query }: PageProps<"audit">) {
  const { t, locale } = useI18n();
  const org = params.org;
  const filters = parseAuditFilters(query);
  const valid = validAuditRange(filters);
  const ignored = (query.from?.trim() && !filters.from) || (query.until?.trim() && !filters.until);
  // Bumped on refresh so the "load more" state under a page starts over.
  const [generation, setGeneration] = useState(0);
  const filterKey = JSON.stringify(auditQuery(filters));

  return (
    <>
      <PageHeader
        title={t("screen.audit")}
        screen="SC-07"
        icon={ScrollText}
        description={t("audit.description")}
        actions={
          <>
            <HeaderLink to={{ name: "security", params: { org } }} icon={ShieldCheck}>
              {t("audit.openSecurity")}
            </HeaderLink>
            {valid ? <RefreshButton onClick={() => setGeneration((n) => n + 1)} /> : null}
          </>
        }
      />
      <FilterForm key={filterKey} org={org} filters={filters} />
      {ignored ? (
        <p role="note" className="text-sm text-warning">
          {locale === "ko"
            ? "링크에 잘못된 날짜나 시간대가 있어 해당 조건을 제외했습니다. 조회 기간을 확인합니다."
            : "An invalid date or time zone in the link was ignored. Check the date range."}
        </p>
      ) : null}
      {valid ? <AuditResults key={`${generation}:${filterKey}`} org={org} filters={filters} /> : null}
    </>
  );
}

function AuditResults({ org, filters }: { org: string; filters: AuditFilters }) {
  const { client } = useAppContext();
  const { t } = useI18n();
  const filtered = hasAuditFilters(filters);
  const first = useApi(
    (signal) => loadAuditPage(client, org, filters, undefined, signal),
    [client, org, filters.action, filters.from, filters.until],
  );
  return (
    <>
      <AsyncContent
        state={first}
        isEmpty={(data) => !data.nextPageToken && data.items.length === 0}
        empty={
          <EmptyState icon={ScrollText}>
            {filtered ? t("audit.emptyFiltered") : t("audit.empty")}
          </EmptyState>
        }
      >
        {(data) => <AuditLog org={org} filters={filters} first={data} />}
      </AsyncContent>
      <NextStep command={securityCli.auditList(org, commandFilters(filters))}>{t("audit.nextCli")}</NextStep>
    </>
  );
}

/** A date input; a full timestamp from the URL cannot be shown in one, so it stays visible as read-only text and is kept on submit. */
function WhenInput({ id, name, value, errorId }: {
  id: string; name: "from" | "until"; value: string | undefined; errorId: string | undefined;
}) {
  const { t, locale } = useI18n();
  const [clear, setClear] = useState(false);
  const props = { id, name, "aria-invalid": Boolean(errorId), "aria-describedby": errorId };
  if (!clear && value !== undefined && !isAuditDate(value)) {
    const label = name === "from" ? t("audit.filterFrom") : t("audit.filterUntil");
    return (
      <div className="flex min-w-0 items-center gap-1">
        <Input {...props} defaultValue={value} readOnly className="w-64 min-w-0 font-mono" />
        <Button type="button" variant="ghost" size="icon-sm" onClick={() => setClear(true)}
          aria-label={locale === "ko" ? `${label} 지우기` : `Clear ${label}`}>
          <X />
        </Button>
      </div>
    );
  }
  return <Input {...props} type="date" defaultValue={clear ? "" : value ?? ""} />;
}

function FilterForm({ org, filters }: { org: string; filters: AuditFilters }) {
  const { t, locale } = useI18n();
  const actionId = useId();
  const fromId = useId();
  const untilId = useId();
  const errorId = useId();
  const [invalid, setInvalid] = useState(() => !validAuditRange(filters));
  return (
    <ImeSafeForm
      aria-label={t("audit.filterTitle")}
      className="flex flex-wrap items-end gap-4"
      onInput={() => setInvalid(false)}
      onSubmit={(event) => {
        event.preventDefault();
        const data = new FormData(event.currentTarget);
        const text = (name: string) => {
          const value = data.get(name);
          return typeof value === "string" ? value : "";
        };
        const next = parseAuditFilters({ action: text("action"), from: text("from"), until: text("until") });
        if (!validAuditRange(next)) {
          setInvalid(true);
          (event.currentTarget.elements.namedItem("until") as HTMLInputElement).focus();
          return;
        }
        setInvalid(false);
        navigate({ name: "audit", params: { org }, query: auditQuery(next) });
      }}
    >
      <div className="flex min-w-48 flex-col gap-2">
        <Label htmlFor={actionId}>{t("audit.filterAction")}</Label>
        <Input
          id={actionId}
          name="action"
          defaultValue={filters.action ?? ""}
          placeholder={t("audit.filterActionHint")}
          autoComplete="off"
          spellCheck={false}
          maxLength={64}
          className="font-mono"
        />
      </div>
      <div className="flex min-w-0 flex-col gap-2">
        <Label htmlFor={fromId}>{t("audit.filterFrom")}</Label>
        <WhenInput id={fromId} name="from" value={filters.from} errorId={invalid ? errorId : undefined} />
      </div>
      <div className="flex min-w-0 flex-col gap-2">
        <Label htmlFor={untilId}>{t("audit.filterUntil")}</Label>
        <WhenInput id={untilId} name="until" value={filters.until} errorId={invalid ? errorId : undefined} />
      </div>
      <div className="flex items-center gap-2">
        <Button type="submit" size="sm">
          {t("audit.apply")}
        </Button>
        {hasAuditFilters(filters) ? (
          <Button asChild variant="ghost" size="sm">
            <Link to={{ name: "audit", params: { org } }}>{t("audit.reset")}</Link>
          </Button>
        ) : null}
      </div>
      {invalid ? (
        <FieldError id={errorId} className="basis-full">
          {locale === "ko"
            ? "끝 날짜는 시작 날짜와 같거나 이후여야 합니다. 시각을 지정한 경우 종료 시각은 시작 시각보다 늦어야 합니다."
            : "Use the same or a later end date. For exact timestamps the end must be after the start."}
        </FieldError>
      ) : null}
    </ImeSafeForm>
  );
}

/** The first page plus the pages "load more" appended. */
function AuditLog({ org, filters, first }: { org: string; filters: AuditFilters; first: Page<AuditEntry> }) {
  const { client } = useAppContext();
  const { t, formatNumber } = useI18n();
  const [items, setItems] = useState<AuditEntry[]>(first.items);
  const [next, setNext] = useState<string | undefined>(first.nextPageToken);
  const [loading, setLoading] = useState(false);
  const [failed, setFailed] = useState(false);
  const capped = items.length >= MAX_ENTRIES;
  const pending = useRef<AbortController | undefined>(undefined);
  useEffect(() => () => pending.current?.abort(), []);

  const loadMore = () => {
    if (!next || loading) return;
    pending.current?.abort();
    const controller = new AbortController();
    pending.current = controller;
    setLoading(true);
    setFailed(false);
    loadAuditPage(client, org, filters, next, controller.signal).then(
      (page) => {
        if (controller.signal.aborted) return;
        setItems((current) => [...current, ...page.items]);
        setNext(page.nextPageToken);
        setLoading(false);
      },
      () => {
        if (controller.signal.aborted) return;
        setFailed(true);
        setLoading(false);
      },
    );
  };

  return (
    <>
      {capped && next ? <PartialNote>{t("audit.partial", { count: formatNumber(items.length) })}</PartialNote> : null}
      <Section icon={ScrollText} title={t("audit.title")} count={items.length} flush>
        <DataTable
          caption={t("audit.title")}
          minWidth="min-w-[64rem]"
          columns={[
            { label: t("audit.colTime") },
            { label: t("audit.colActor") },
            { label: t("audit.colAction") },
            { label: t("audit.colTarget") },
            { label: t("audit.colResult") },
            { label: t("audit.colRequest") },
            { label: t("audit.colDetails") },
          ]}
        >
          {items.map((entry) => (
            <AuditRow key={entry.uid} org={org} entry={entry} />
          ))}
        </DataTable>
        <SectionBody className="items-start">
          {next && !capped ? (
            <div className="flex flex-wrap items-center gap-3">
              <Button type="button" variant="outline" size="sm" onClick={loadMore} disabled={loading}>
                {loading ? <Loader2 className="animate-spin" /> : null}
                {loading ? t("audit.loadingMore") : t("audit.loadMore")}
              </Button>
              {failed ? (
                <p role="alert" className="text-sm text-destructive">
                  {t("audit.loadMoreFailed")}
                </p>
              ) : null}
            </div>
          ) : capped ? null : (
            <p className="text-sm text-muted-foreground">{t("audit.endNote")}</p>
          )}
        </SectionBody>
      </Section>
    </>
  );
}

function AuditRow({ org, entry }: { org: string; entry: AuditEntry }) {
  const { t, formatNumber } = useI18n();
  const route = entry.subjectRef ? subjectRoute(entry.subjectRef, org) : undefined;
  const pathIds = Object.entries(entry.pathIds ?? {});
  return (
    <TableRow>
      <TableCell className="whitespace-nowrap text-muted-foreground">
        <Time value={entry.at} />
      </TableCell>
      <TableCell>{entry.actorRef ? <Ident value={entry.actorRef} className="max-w-[14ch]" /> : <span className="text-muted-foreground">{t("audit.noActor")}</span>}</TableCell>
      <TableCell>
        <UntrustedText text={entry.action} source="audit" mono truncate className="max-w-[10rem] text-[0.8125rem]" />
      </TableCell>
      <TableCell>
        {entry.subjectRef ? (
          <div className="flex flex-col gap-0.5">
            <Code muted>{entry.subjectRef.kind}</Code>
            {route ? (
              <TextLink to={route}>
                <Ident value={entry.subjectRef.uid} className="max-w-[14ch]" />
              </TextLink>
            ) : (
              <Ident value={entry.subjectRef.uid} className="max-w-[14ch]" />
            )}
          </div>
        ) : (
          <Dash />
        )}
      </TableCell>
      <TableCell>
        <ToneBadge tone={RESULT_TONE[entry.result]}>{entry.result}</ToneBadge>
      </TableCell>
      <TableCell>
        <Ident value={entry.requestId} className="max-w-[14ch]" />
      </TableCell>
      <TableCell>
        <ul className="flex flex-col gap-1 text-xs text-muted-foreground">
          {entry.code ? (
            <li>
              <Code>{entry.code}</Code>
            </li>
          ) : null}
          {entry.toolName ? (
            <li>
              <UntrustedText text={entry.toolName} source="audit" mono truncate className="max-w-[10rem]" />
            </li>
          ) : null}
          {entry.inputDigest ? (
            <li>
              <Ident value={entry.inputDigest} className="max-w-[12ch]" />
            </li>
          ) : null}
          {entry.count !== undefined ? <li>{t("audit.failures", { count: formatNumber(entry.count) })}</li> : null}
          {entry.planRef ? (
            <li>
              {t("audit.plan")}{" "}
              <TextLink to={{ name: "changePlan", params: { plan: entry.planRef } }}>
                <Ident value={entry.planRef} className="max-w-[12ch]" />
              </TextLink>
            </li>
          ) : null}
          {pathIds.map(([key, value]) => (
            <li key={key}>
              <UntrustedText text={`${key}=${value}`} source="audit" mono truncate className="max-w-[10rem]" />
            </li>
          ))}
          {!entry.code && !entry.toolName && !entry.inputDigest && entry.count === undefined && !entry.planRef && pathIds.length === 0 ? (
            <li>
              <Dash />
            </li>
          ) : null}
        </ul>
      </TableCell>
    </TableRow>
  );
}
