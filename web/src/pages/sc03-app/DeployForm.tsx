import { useMemo, useState } from "react";
import type { Schemas } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import { PartialNote } from "@/components/PartialNote";
import { RefreshButton } from "@/components/RefreshButton";
import { Input } from "@/components/ui/input";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { appChangeCommand, routeScope, type AppChange } from "@/lib/cli";
import { activeRevisions, type AppDetail } from "./app";
import { ApplicationPlanForm, fieldClass as labelClass, PlanWarning, type PlanControls } from "./ApplicationPlanForm";
import { useEditorLabels } from "./editorLabels";
import { loadBuildPools, validBranch } from "./gitSource";
import { useAppLabels } from "./labels";
import { ImagePicker, VersionNotes } from "./parts";
import type { PlanPlacement } from "./plan";
import { usePlanLabels } from "./planLabels";
import { selectClass } from "./ResultList";
import { RevisionComparison, SourceComparison } from "./RevisionComparison";
import { declaredImage, revisionFields, revisionIssue, validCommit, validDigest, validRef, type Versions } from "./versions";

type Source = "image" | "git" | "revision";

interface Props extends PlanControls {
  detail: AppDetail;
  placements: readonly PlanPlacement[];
}

export function DeployForm({ detail, placements, ...controls }: Props) {
  const { t, formatNumber } = useI18n();
  const { client } = useAppContext();
  const labels = useAppLabels();
  const copy = usePlanLabels();
  const editor = useEditorLabels();
  const { app, versions } = detail;
  const { uid: appId, generation: baseGeneration } = app.metadata;
  const git = app.spec.source?.git;
  const declared = app.spec.source?.image;
  const image = declaredImage(declared);
  const [source, setSource] = useState<Source>(git ? "git" : "image");
  const [value, setValue] = useState("");
  const [pool, setPool] = useState("");
  const [subset, setSubset] = useState(false);
  const [selection, setSelection] = useState<string[]>([]);
  const orgId = controls.scope.org;
  const pools = useApi(async (signal) => git ? loadBuildPools(client, orgId, signal) : { items: [], complete: true },
    [client, orgId, git]);
  const availablePools = pools.status === "ready" ? pools.data.items : [];
  const selected = subset ? placements.filter((p) => selection.includes(p.ref)) : placements;
  const { active } = activeRevisions(selected.flatMap((p) => p.state ? [p.state] : []));
  const placementRefs = subset ? selected.map((p) => p.ref) : undefined;
  const digest = image?.pin ?? value;
  const issue = source === "revision" && value ? revisionIssue(versions, value, image?.pin) : undefined;
  const alreadyActive = source === "revision" && value && selected.length > 0 && selected.length === placements.length &&
    selected.every((p) => p.state?.activeRevision === value);
  const blocked = !placements.length ? t("appDetail.placementsDeclNone")
    : !selected.length || selected.length > 100 || (subset && selection.length !== selected.length) ? t("planBox.missing")
    : selected.some((p) => p.replicas === 0) ? copy.stopped
    : declared !== undefined && !image ? labels.invalidPin
    : source === "git" && (!git || !value) ? t("planBox.commitHint")
    : source === "git" && !validCommit(value) ? labels.invalidCommit
    : source === "git" && pool && !availablePools.some((row) => row.metadata.uid === pool) ? copy.poolsUnavailable
    : source === "image" && !validDigest(digest) ? t("planBox.digestHint")
    : source === "revision" && !value ? t("planBox.missing")
    : issue ? labels[issue] : undefined;
  const change: AppChange = source === "revision" ? { kind: "revision", revision: value, placements: placementRefs }
    : source === "git" ? { kind: "git", commit: value, pool: pool || undefined, placements: placementRefs }
    : { kind: "image", digest, placements: placementRefs };
  const body: Schemas["DeployPlan"] = {
    baseGeneration,
    ...(placementRefs ? { placementRefs } : {}),
    ...(source === "revision" ? { revisionRef: value } : source === "git"
      ? { git: { sourceSha: value, ...(pool ? { buildPoolRef: pool } : {}) } }
      : { oci: { digest } }),
  };
  const command = !blocked ? appChangeCommand(routeScope(controls.scope), appId, baseGeneration, change) : undefined;

  return (
    <ApplicationPlanForm {...controls} title={t("planBox.deploy")} reason={blocked} command={command}
      request={!blocked ? { kind: "deploy", appId, body } : undefined}>
      <div className="grid min-w-0 items-end gap-3 md:grid-cols-[minmax(10rem,1fr)_minmax(0,2fr)]">
        <label className={labelClass}>
          {t("planBox.source")}
          <select className={selectClass} value={source} onChange={(event) => {
            const next = event.currentTarget.value;
            if (next !== "image" && next !== "git" && next !== "revision") return;
            setValue("");
            setPool("");
            setSource(next);
          }}>
            <option value="image">{t("planBox.image")}</option>
            {git ? <option value="git">{t("planBox.git")}</option> : null}
            {versions.revisions.size ? <option value="revision">{t("planBox.revision")}</option> : null}
          </select>
        </label>
        {source === "revision" ? (
          <RevisionPicker versions={versions} active={active} value={value} onChange={setValue} />
        ) : (
          <label className={labelClass}>
            {source === "git" ? t("planBox.commit") : t("planBox.digest")}
            <Input className="font-mono" spellCheck={false} maxLength={128}
              readOnly={source === "image" && !!image?.pin}
              placeholder={source === "git" ? t("planBox.commitHint") : "sha256:…"}
              value={source === "git" ? value : digest}
              onChange={(event) => setValue(event.currentTarget.value.trim())} />
          </label>
        )}
      </div>
      {source === "image" ? (
        image?.pin ? <p className="text-sm text-muted-foreground">{labels.pinned}</p>
          : <ImagePicker versions={versions} digest={digest} onChange={setValue} />
      ) : null}
      {source === "git" && git && validBranch(git.ref) ? (
        <p className="text-sm [overflow-wrap:anywhere]">{editor.declaredBranch} · <code>{git.ref}</code> · {editor.checkCommit}</p>
      ) : null}
      {source === "git" && availablePools.length ? (
        <label className={labelClass}>{copy.buildPool}
          <select className={selectClass} value={pool} onChange={(event) => setPool(event.currentTarget.value)}>
            <option value="">{copy.defaultPool}</option>
            {availablePools.map(({ metadata, spec, status }) => (
              <option key={metadata.uid} value={metadata.uid}>
                {metadata.name} · {spec.architecture} · {editor.builders(spec.serverRefs.length, spec.maxConcurrent)} · {status.phase} · {metadata.uid}
              </option>
            ))}
          </select>
        </label>
      ) : null}
      {source === "git" && availablePools.length > 1 ? <p className="text-xs text-muted-foreground">{editor.poolChoice}</p> : null}
      {source === "git" && (pools.status === "error" || (pools.status === "ready" && !availablePools.length)) ? (
        <div className="flex flex-wrap items-center gap-2">
          <PartialNote>{pools.status === "error" ? copy.poolsUnavailable : editor.poolEmpty}</PartialNote>
          <RefreshButton onClick={pools.reload} />
        </div>
      ) : source === "git" && pools.status === "ready" && !pools.data.complete ? <PartialNote>{copy.partialPools}</PartialNote> : null}
      {placements.length > 1 ? (
        <label className={labelClass}>{copy.target}
          <select className={selectClass} value={subset ? "subset" : "all"} onChange={(event) => {
            const next = event.currentTarget.value;
            if (next !== "subset" && next !== "all") return;
            setSubset(next === "subset");
            setSelection([]);
          }}>
            <option value="all">{copy.all}</option>
            <option value="subset">{copy.subset}</option>
          </select>
        </label>
      ) : null}
      {subset ? (
        <fieldset className="flex min-w-0 flex-col gap-2">
          <legend className="mb-2 text-sm font-medium">{copy.selected(selected.length, placements.length)}</legend>
          <div className="grid max-h-64 gap-2 overflow-y-auto md:grid-cols-2">
            {placements.map(({ name, service, ref, replicas }) => (
              <label key={ref} className="flex min-w-0 items-start gap-2 rounded-md border p-2 text-sm">
                <input type="checkbox" className="mt-1 size-4 shrink-0" disabled={replicas === 0} checked={selection.includes(ref)}
                  onChange={(event) => setSelection(event.currentTarget.checked ? [...selection, ref] : selection.filter((id) => id !== ref))} />
                <span className="min-w-0 [overflow-wrap:anywhere]">
                  {name} · {service} × {replicas}<code className="block text-xs text-muted-foreground">{ref}</code>
                </span>
              </label>
            ))}
          </div>
          {selected.length > 0 && selected.length < placements.length ? <PlanWarning>{copy.partial}</PlanWarning> : null}
        </fieldset>
      ) : placements.length ? <p className="text-sm text-muted-foreground">{labels.deployAll(formatNumber(placements.length))}</p> : null}
      {selected.some(({ service }) => app.spec.services[service]?.availability === "stateful") ? <PlanWarning>{copy.stateful}</PlanWarning> : null}
      {source === "revision" && validRef(value) && versions.revisions.has(value) ? (
        <>
          <RevisionComparison versions={versions} active={active} destination={value} title={labels.selected} />
          {alreadyActive ? <p role="status" className="text-sm text-warning">{labels.activeEverywhere}</p> : null}
        </>
      ) : null}
      {source === "image" && validDigest(digest) ? (
        <>
          <SourceComparison versions={versions} active={active} destination={digest} source="image" />
          {![...versions.artifacts.values()].some((item) => item.spec.digest === digest) ? <PartialNote>{copy.digestUnknown}</PartialNote> : null}
        </>
      ) : source === "git" && validCommit(value) ? (
        <SourceComparison versions={versions} active={active} destination={value} source="git" />
      ) : null}
      <VersionNotes versions={versions} />
    </ApplicationPlanForm>
  );
}

function RevisionPicker({ versions, active, value, onChange }: {
  versions: Versions; active: readonly string[]; value: string; onChange: (uid: string) => void;
}) {
  const labels = useAppLabels();
  const { t, formatTime } = useI18n();
  const [query, setQuery] = useState("");
  const index = useMemo(() => [...versions.revisions.values()].map(({ metadata }) => ({
    uid: metadata.uid,
    label: [metadata.name !== metadata.uid ? metadata.name : "", formatTime(metadata.createdAt), metadata.uid].filter(Boolean).join(" · "),
    search: revisionFields(versions, metadata.uid).join("\n").toLowerCase(),
  })), [versions, formatTime]);
  const term = query.trim().toLowerCase();
  const options = index.filter((row) => row.search.includes(term));
  const activeIds = new Set(active);
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <Input type="search" aria-label={labels.searchRevisions} placeholder={labels.searchRevisions}
        autoComplete="off" spellCheck={false} value={query} onChange={(e) => { setQuery(e.currentTarget.value); onChange(""); }} />
      <label className={labelClass}>
        {t("planBox.revision")}
        <select className={selectClass} value={value} disabled={!options.length} onChange={(e) => onChange(e.currentTarget.value)}>
          <option value="">{t("planBox.choose")}</option>
          {options.map((row) => (
            <option key={row.uid} value={row.uid}>{activeIds.has(row.uid) ? `[${labels.active}] ` : ""}{row.label}</option>
          ))}
        </select>
      </label>
      {!options.length ? <p role="status" className="text-sm text-muted-foreground">{labels.noMatches}</p> : null}
    </div>
  );
}
