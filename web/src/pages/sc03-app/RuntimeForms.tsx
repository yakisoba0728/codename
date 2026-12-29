import { ArrowRight } from "lucide-react";
import { useState } from "react";
import type { Schemas } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import { PartialNote } from "@/components/PartialNote";
import { RefreshButton } from "@/components/RefreshButton";
import { TextLink } from "@/components/TextLink";
import { UntrustedText } from "@/components/UntrustedText";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { appChangeCommand, routeScope, type AppChange } from "@/lib/cli";
import type { AppDetail } from "./app";
import { ApplicationPlanForm, fieldClass, fieldRow, PlanWarning, type PlanControls } from "./ApplicationPlanForm";
import { VersionStamp } from "./parts";
import { canRetryShrink, hasRuntimeState, type PlanPlacement } from "./plan";
import { usePlanLabels } from "./planLabels";
import { selectClass } from "./ResultList";

interface RuntimeProps extends PlanControls {
  detail: AppDetail;
  placements: readonly PlanPlacement[];
}

function useRoutePresence(detail: AppDetail) {
  const { client } = useAppContext();
  const { org: orgId, project: projectId, environment: environmentId, uid: applicationRef } = detail.app.metadata;
  const inUse = hasRuntimeState(detail);
  return useApi(async (signal) => {
    if (inUse) return false;
    const page = await client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/routes", {
      path: { orgId, projectId, environmentId }, query: { applicationRef, pageSize: 1 }, signal,
    });
    return page.items.length > 0 || !!page.nextPageToken;
  }, [client, orgId, projectId, environmentId, applicationRef, inUse]);
}

function ActiveRevisions({ detail, placements }: Pick<RuntimeProps, "detail" | "placements">) {
  const { t } = useI18n();
  return (
    <ul className="flex max-h-56 min-w-0 flex-col gap-2 overflow-y-auto text-sm">
      {placements.map(({ ref, name, state }) => (
        <li key={ref} className="flex min-w-0 flex-wrap items-baseline gap-2 [overflow-wrap:anywhere]">
          <span className="font-medium">{name}</span>
          <span className="text-muted-foreground">{t("release.colActive")}</span>
          <VersionStamp uid={state?.activeRevision} versions={detail.versions} />
        </li>
      ))}
    </ul>
  );
}

export function ScaleForm({ detail, placements, ...controls }: RuntimeProps) {
  const { t } = useI18n();
  const copy = usePlanLabels();
  const routes = useRoutePresence(detail);
  const [ref, setRef] = useState(placements.length === 1 ? placements[0]?.ref ?? "" : "");
  const [count, setCount] = useState("");
  const selected = placements.find((p) => p.ref === ref);
  const { uid: appId, generation: baseGeneration } = detail.app.metadata;
  const live = hasRuntimeState(detail);
  const single = selected && (detail.app.spec.services[selected.service]?.availability !== "replicated" ||
    !!selected.scheduling?.serverRef || !!detail.app.spec.services[selected.service]?.volumes?.length);
  const limit = single ? 1 : selected && detail.groups.get(selected.groupRef)?.spec.runtime === "docker" ? 32 : 100;
  const min = live ? 1 : 0;
  const replicas = Number(count);
  const retry = selected && replicas === selected.replicas && canRetryShrink(selected, detail);
  const reason = !placements.length ? copy.unavailableScale
    : routes.status === "loading" ? t("app.loading")
    : routes.status === "ready" && routes.data ? copy.scaleRouted
    : !selected || !count ? t("planBox.missing")
    : !/^(?:0|[1-9][0-9]{0,2})$/.test(count) || replicas < min || replicas > limit ? copy.invalidCount(min, limit)
    : !retry && replicas === selected.replicas ? t("planBox.unchanged") : undefined;
  const body = selected && !reason ? { baseGeneration, placementRef: selected.ref, replicas } : undefined;
  const command = body && appChangeCommand(routeScope(controls.scope), appId, baseGeneration,
    replicas === 0 ? { kind: "stop", placement: ref } : { kind: "scale", placement: ref, replicas: count });

  return (
    <ApplicationPlanForm {...controls} title={t("planBox.scale")} reason={reason} command={command} danger={!!body && replicas === 0}
      request={body ? { kind: "scale", appId, body } : undefined}
      example={body && replicas === 0 ? { file: "scale.json", body: JSON.stringify(body, null, 2) } : undefined}>
      <div className={fieldRow}>
        <label className={fieldClass}>{t("planBox.placement")}
          <select className={selectClass} value={ref} onChange={(event) => { setRef(event.currentTarget.value); setCount(""); }}>
            {placements.length !== 1 ? <option value="">{t("planBox.choose")}</option> : null}
            {placements.map((p) => <option key={p.ref} value={p.ref}>{p.name} · {p.ref}</option>)}
          </select>
        </label>
        <label className={fieldClass}>{t("planBox.count")}
          <span className="flex items-center gap-3">
            <span className="tabular-nums text-muted-foreground">{selected?.replicas ?? "–"}</span>
            <ArrowRight aria-hidden className="size-4 shrink-0 text-muted-foreground" />
            <Input className="w-28" inputMode="numeric" type="number" min={min} max={limit} step="1"
              disabled={!selected} placeholder={`${min}–${limit}`} value={count} onChange={(event) => setCount(event.currentTarget.value)} />
          </span>
        </label>
      </div>
      {live && selected ? <ActiveRevisions detail={detail} placements={[selected]} /> : null}
      {routes.status === "error" ? <div className="flex items-center gap-2">
        <PartialNote>{copy.routeCheck}</PartialNote><RefreshButton onClick={routes.reload} />
      </div> : null}
      {routes.status === "ready" && routes.data ? null : (
        <div className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
          {live ? copy.scaleLive : copy.scaleDraft}
          {!live && selected ? (
            <Button type="button" variant="outline" size="sm" onClick={() => setCount(selected.replicas ? "0" : "1")}>
              {selected.replicas ? copy.stop : copy.start}
            </Button>
          ) : null}
        </div>
      )}
      {body && selected && (retry || replicas < selected.replicas) ? (
        <PlanWarning>{retry ? copy.shrinkRetry : replicas === 0 ? copy.zero : copy.shrink}</PlanWarning>
      ) : null}
    </ApplicationPlanForm>
  );
}

export function RestartForm({ detail, placements, ...controls }: RuntimeProps) {
  const { t } = useI18n();
  const copy = usePlanLabels();
  const [ref, setRef] = useState(placements.length === 1 ? placements[0]?.ref ?? "" : "");
  const { app } = detail;
  const { uid: appId, generation: baseGeneration } = app.metadata;
  const declared = app.spec.placements.filter((p) => p.replicas > 0);
  const all = placements.length > 1 && declared.length === placements.length;
  const services = [...new Set(placements.map((p) => p.service))].filter((name) => {
    const count = placements.filter((p) => p.service === name).length;
    return count > 1 && count === declared.filter((p) => p.service === name).length;
  });
  const service = services.find((name) => ref === `service/${name}`);
  const selected = all && ref === "all" ? placements : placements.filter((p) => service ? p.service === service : p.ref === ref);
  const one = selected.length === 1 ? selected[0] : undefined;
  const body: Schemas["RestartPlan"] = { baseGeneration, ...(one ? { placementRef: one.ref } : service ? { service } : {}) };
  const change: AppChange = one ? { kind: "restart", placement: one.ref } :
    service ? { kind: "restartService", service } : { kind: "restartAll" };
  const command = selected.length ? appChangeCommand(routeScope(controls.scope), appId, baseGeneration, change) : undefined;
  return (
    <ApplicationPlanForm {...controls} title={t("planBox.restart")} command={command}
      reason={!selected.length ? t("planBox.missing") : undefined}
      request={selected.length ? { kind: "restart", appId, body } : undefined}>
      <label className={fieldClass}>{t("planBox.placement")}
        <select className={selectClass} value={ref} onChange={(event) => setRef(event.currentTarget.value)}>
          {placements.length !== 1 ? <option value="">{t("planBox.choose")}</option> : null}
          {placements.map((p) => <option key={p.ref} value={p.ref}>{p.name} · {p.ref}</option>)}
          {services.map((name) => <option key={name} value={`service/${name}`}>{copy.restartService(name)}</option>)}
          {all ? <option value="all">{copy.restartAll}</option> : null}
        </select>
      </label>
      {selected.length ? (
        <>
          <ActiveRevisions detail={detail} placements={selected} />
          <PlanWarning>{one ? t("planBox.restartNote") : copy.restartMany}</PlanWarning>
        </>
      ) : null}
    </ApplicationPlanForm>
  );
}

export function ArchiveForm({ detail, ...controls }: Omit<RuntimeProps, "placements">) {
  const copy = usePlanLabels();
  const { t } = useI18n();
  const [agreed, setAgreed] = useState(false);
  const routes = useRoutePresence(detail);
  const { uid: appId, name, generation: baseGeneration } = detail.app.metadata;
  const blocked = hasRuntimeState(detail) || (routes.status === "ready" && routes.data);
  const reason = blocked ? copy.inUse : routes.status === "loading" ? t("app.loading") : !agreed ? copy.acknowledge : undefined;
  const { org, project, env } = controls.scope;
  return (
    <ApplicationPlanForm {...controls} title={copy.archive} danger reason={reason}
      command={!reason ? appChangeCommand(routeScope(controls.scope), appId, baseGeneration, { kind: "archive" }) : undefined}
      request={!reason ? { kind: "archive", appId, body: { baseGeneration } } : undefined}>
      <PlanWarning>
        <div className="mb-1 font-medium"><UntrustedText text={name} source="application" /> · {appId}</div>
        {copy.archiveRisk}
      </PlanWarning>
      {routes.status === "error" ? <div className="flex items-center gap-2">
        <PartialNote>{copy.routeCheck}</PartialNote><RefreshButton onClick={routes.reload} />
      </div> : null}
      {blocked ? (
        <div className="flex flex-wrap gap-3 text-sm">
          <TextLink to={{ name: "domains", params: { org, project, env } }}>{t("screen.domains")}</TextLink>
          <TextLink to={{ name: "operations", query: { org, app: appId } }}>{t("appDetail.openOperations")}</TextLink>
        </div>
      ) : (
        <label className="flex items-start gap-2 text-sm font-medium">
          <input type="checkbox" className="mt-0.5 size-4 shrink-0" checked={agreed} onChange={(event) => setAgreed(event.currentTarget.checked)} />
          {copy.acknowledge}
        </label>
      )}
    </ApplicationPlanForm>
  );
}
