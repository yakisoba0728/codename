import { useState } from "react";
import type { Application } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import { Command } from "@/components/Command";
import { NamedRef } from "@/components/NamedRef";
import { ProblemCard } from "@/components/ProblemCard";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { appChangeCommand, cli, routeScope, type RollbackTarget } from "@/lib/cli";
import { placementNames } from "./app";
import { ApplicationPlanForm, fieldClass, PlanWarning, type PlanControls } from "./ApplicationPlanForm";
import { useAppLabels } from "./labels";
import { usePlanLabels } from "./planLabels";
import { selectClass } from "./ResultList";
import { RevisionComparison } from "./RevisionComparison";
import { indexVersions, revisionIssue, validRef, type Versions } from "./versions";

interface Destination extends RollbackTarget {
  active?: string;
}

interface Props extends PlanControls {
  app: Application;
  versions: Versions;
  destinations: readonly Destination[];
}

/** Older healthy revisions may have fallen off the bounded history list.
 * Resolve just that UID within this app before offering a plan. */
export function RollbackForm({ app, versions, destinations, ...controls }: Props) {
  const { t } = useI18n();
  const { client } = useAppContext();
  const labels = useAppLabels();
  const copy = usePlanLabels();
  const { uid: appId, generation: baseGeneration } = app.metadata;
  const names = placementNames(app);
  const [ref, setRef] = useState("");
  const target = destinations.length === 1 ? destinations[0] : destinations.find((item) => item.placement === ref);
  const { org, project, env } = controls.scope;
  const missing = target && !versions.revisions.has(target.revision) ? target.revision : undefined;
  const lookup = useApi(async (signal) => {
    if (!validRef(missing)) return;
    const revision = await client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/revisions/{revisionId}", {
      path: { orgId: org, projectId: project, environmentId: env, appId, revisionId: missing }, signal,
    });
    return indexVersions({ org, project, env, app: appId }, { items: [revision], complete: true }, undefined).revisions.get(missing);
  }, [client, org, project, env, appId, missing]);
  const loaded = missing && lookup.status === "ready" ? lookup.data : undefined;
  const compared = loaded ? {
    ...versions,
    revisions: new Map(versions.revisions).set(loaded.metadata.uid, loaded),
    names: new Map(versions.names).set(loaded.metadata.uid, loaded.metadata.name),
  } : versions;
  const issue = target && revisionIssue(compared, target.revision, undefined);
  const reason = !target ? labels.rollbackOne
    : !names.has(target.placement) || !validRef(target.revision) || target.revision === target.active ? labels.invalidPlacements
    : missing && lookup.status === "loading" ? t("app.loading")
    : issue === "missingRevision" ? copy.rollbackUnverified
    : issue ? labels[issue] : undefined;
  const body = target && !reason ? { baseGeneration, placementRef: target.placement, revisionRef: target.revision } : undefined;
  const command = body && appChangeCommand(routeScope(controls.scope), appId, baseGeneration, {
    kind: "rollback", placement: body.placementRef, revision: body.revisionRef,
  });
  return (
    <ApplicationPlanForm {...controls} title={t("planBox.rollback")} reason={reason}
      request={body ? { kind: "rollback", appId, body } : undefined} command={command}
      alternative={command ? (
        <>
          <p>{t("release.rollbackPlaceholder")}</p>
          <p>{t("release.rollbackStep2")}</p>
          <Command>{cli.planApply()}</Command>
        </>
      ) : undefined}>
      <p className="text-sm text-muted-foreground">{t("release.rollbackStep1")}</p>
      {destinations.length > 1 ? (
        <label className={fieldClass}>{t("planBox.placement")}
          <select className={selectClass} value={ref} onChange={(event) => setRef(event.currentTarget.value)}>
            <option value="">{t("planBox.choose")}</option>
            {destinations.map(({ placement }) => (
              <option key={placement} value={placement}>{names.get(placement)} · {placement}</option>
            ))}
          </select>
        </label>
      ) : target ? <NamedRef uid={target.placement} name={names.get(target.placement)} source="placement" /> : null}
      {target ? (
        <>
          <p className="text-sm [overflow-wrap:anywhere]">{t("planBox.restoreTarget", { id: target.revision })}</p>
          <RevisionComparison versions={compared} active={target.active ? [target.active] : []}
            destination={target.revision} title={t("release.colRollback")} />
          <PlanWarning>{labels.rollbackOnly}</PlanWarning>
        </>
      ) : null}
      {missing && lookup.status === "error" ? (
        <ProblemCard error={lookup.error} headingLevel={3} onRetry={lookup.reload} />
      ) : null}
    </ApplicationPlanForm>
  );
}
