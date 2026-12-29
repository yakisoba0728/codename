import { ArrowRight, ClipboardList } from "lucide-react";
import { useMemo, useState } from "react";
import { Command } from "@/components/Command";
import { Section } from "@/components/Section";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useI18n } from "@/i18n/I18nProvider";
import { appChangeCommand, routeScope, type AppChange } from "@/lib/cli";
import { activeRevisions, type AppDetail, type AppScope, type PlacementRow } from "./app";
import { useAppLabels } from "./labels";
import { VersionNotes, VersionStamp } from "./parts";
import { selectClass } from "./ResultList";
import { RevisionComparison } from "./RevisionComparison";
import { matchesApplication, revisionFields, revisionIssue, validDigest, validRef, type Versions } from "./versions";

const labelClass = "flex min-w-0 flex-col gap-2 text-sm font-medium";

type Action = "deploy" | "scale" | "restart" | "rollback";
type Source = "image" | "git" | "revision";

export function AppPlanPanel({ detail, params, rows }: { detail: AppDetail; params: AppScope; rows: readonly PlacementRow[] }) {
  const { t, formatNumber } = useI18n();
  const labels = useAppLabels();
  const { app, versions } = detail;
  const { generation, uid } = app.metadata;
  const declarations = new Map(app.spec.placements.map((p) => [p.name, p]));
  const states = new Map(rows.map((row) => [row.ref, row]));
  const placements = (app.status.placements ?? []).filter((p) => validRef(p.placementRef) && declarations.has(p.name));
  const running = placements.filter((p) => validRef(states.get(p.placementRef)?.activeRevision));
  const scalable = running.filter((row) => {
    const p = declarations.get(row.name);
    const service = p && app.spec.services[p.service];
    return service?.availability === "replicated" && !service.volumes?.length && !p?.scheduling?.serverRef;
  });
  const destinations = placements.filter((p) => states.get(p.placementRef)?.rollbackRevision);
  const { active } = activeRevisions(rows);
  const image = app.spec.source?.image;
  const pinned = image?.includes("@") ? image.slice(image.indexOf("@") + 1) : undefined;
  const [action, setAction] = useState<Action>("deploy");
  const [source, setSource] = useState<Source>(app.spec.source?.git ? "git" : "image");
  const [digest, setDigest] = useState("");
  const [commit, setCommit] = useState("");
  const [revision, setRevision] = useState("");
  const [target, setTarget] = useState("");
  const [replicas, setReplicas] = useState("");
  const choices = action === "rollback" ? destinations : action === "scale" ? scalable : running;
  const choice = choices.length === 1 ? choices[0] : choices.find((p) => p.placementRef === target);
  const placement = choice?.placementRef ?? "";
  const declaration = choice && declarations.get(choice.name);
  const state = states.get(placement);
  const previous = state?.rollbackRevision;
  const actions: { value: Action; label: string }[] = [{ value: "deploy", label: t("planBox.deploy") }];
  if (scalable.length) actions.push({ value: "scale", label: t("planBox.scale") });
  if (running.length) actions.push({ value: "restart", label: t("planBox.restart") });
  if (destinations.length) actions.push({ value: "rollback", label: t("planBox.rollback") });

  function clearSelection() {
    setTarget("");
    setReplicas("");
    setRevision("");
    setCommit("");
    setDigest("");
  }

  function change(): AppChange {
    if (action === "scale") return { kind: "scale", placement, replicas };
    if (action === "restart") return { kind: "restart", placement };
    if (action === "rollback") return { kind: "rollback", placement, revision: previous ?? "" };
    if (source === "git") return { kind: "git", commit: app.spec.source?.git ? commit : "" };
    if (source === "revision") {
      return { kind: "revision", revision: versions.revisions.has(revision) ? revision : "" };
    }
    return { kind: "image", digest: pinned ?? digest };
  }

  const selected = action === "deploy" && source === "revision" && revision ? revision : undefined;
  const issue = selected ? revisionIssue(versions, selected, pinned) : undefined;
  const alreadyActive = selected && running.length === app.spec.placements.length && running.length > 0 &&
    running.every((p) => states.get(p.placementRef)?.activeRevision === selected);
  const unchanged = action === "scale" && replicas !== "" && declaration?.replicas === Number(replicas);
  const blocked = !matchesApplication(app, params) ? labels.scopeMismatch
    : action === "deploy" && app.spec.placements.length === 0 ? t("appDetail.placementsDeclNone")
    : action === "deploy" && source === "image" && pinned !== undefined && !validDigest(pinned) ? labels.invalidPin
    : issue && issue !== "pinUnknown" ? labels[issue]
    : unchanged ? t("planBox.unchanged") : undefined;
  const command = !blocked && actions.some((a) => a.value === action)
    ? appChangeCommand(routeScope(params), uid, generation, change())
    : undefined;

  return (
    <Section
      icon={ClipboardList}
      title={t("planBox.title")}
      description={t("planBox.hint")}
      aside={<span className="text-xs text-muted-foreground">{t("planBox.generation", { n: formatNumber(generation) })}</span>}
    >
      <div className="flex min-w-0 flex-col gap-4">
        <div role="group" aria-label={t("planBox.action")} className="flex flex-wrap gap-1.5">
          {actions.map(({ value, label }) => (
            <Button key={value} size="sm" type="button" variant={value === action ? "default" : "outline"}
              aria-pressed={value === action} onClick={() => {
                if (value !== action) { clearSelection(); setAction(value); }
              }}>
              {label}
            </Button>
          ))}
        </div>
        <div className="grid min-w-0 items-end gap-3 md:grid-cols-[minmax(10rem,1fr)_minmax(0,2fr)]">
          {action === "deploy" ? (
            <>
              <label className={labelClass}>
                {t("planBox.source")}
                <select className={selectClass} value={source} onChange={(e) => {
                  clearSelection();
                  setSource(e.currentTarget.value as Source);
                }}>
                  <option value="image">{t("planBox.image")}</option>
                  {app.spec.source?.git ? <option value="git">{t("planBox.git")}</option> : null}
                  {versions.revisions.size ? <option value="revision">{t("planBox.revision")}</option> : null}
                </select>
              </label>
              {source === "revision" ? (
                <RevisionPicker versions={versions} active={active} value={revision} onChange={setRevision} />
              ) : (
                <label className={labelClass}>
                  {source === "git" ? t("planBox.commit") : t("planBox.digest")}
                  <Input className="font-mono" autoComplete="off" spellCheck={false} maxLength={128}
                    readOnly={source === "image" && pinned !== undefined}
                    placeholder={source === "git" ? t("planBox.commitHint") : "sha256:…"}
                    value={source === "git" ? commit : pinned ?? digest}
                    onChange={(e) => (source === "git" ? setCommit : setDigest)(e.currentTarget.value.trim())} />
                </label>
              )}
            </>
          ) : (
            <>
              <label className={labelClass}>
                {t("planBox.placement")}
                <select className={selectClass} value={placement} onChange={(e) => { setTarget(e.currentTarget.value); setReplicas(""); }}>
                  {choices.length !== 1 ? <option value="">{t("planBox.choose")}</option> : null}
                  {choices.map((p) => (
                    <option key={p.placementRef} value={p.placementRef}>{p.name} · {p.placementRef}</option>
                  ))}
                </select>
              </label>
              {action === "scale" ? (
                <label className={labelClass}>
                  {t("planBox.count")}
                  <span className="flex items-center gap-3">
                    <span className="tabular-nums text-muted-foreground">{declaration?.replicas ?? "–"}</span>
                    <ArrowRight aria-hidden className="size-4 shrink-0 text-muted-foreground" />
                    <Input className="w-28" inputMode="numeric" type="number" min="1" max="100" step="1"
                      placeholder="1–100" value={replicas} onChange={(e) => setReplicas(e.currentTarget.value)} />
                  </span>
                </label>
              ) : (
                <p className="min-w-0 break-words py-2 text-sm text-muted-foreground">
                  {action === "restart" ? t("planBox.restartNote") : t("planBox.restoreTarget", { id: previous ?? "–" })}
                </p>
              )}
            </>
          )}
        </div>
        {action === "deploy" && source === "image" ? (
          pinned !== undefined ? <p className="text-sm text-muted-foreground">{labels.pinned}</p>
            : <ImagePicker versions={versions} digest={digest} onChange={setDigest} />
        ) : null}
        {action === "deploy" && app.spec.placements.length > 0 ? (
          <p className="text-sm text-muted-foreground">{labels.deployAll(formatNumber(app.spec.placements.length))}</p>
        ) : null}
        {selected ? (
          <>
            <RevisionComparison versions={versions} active={active} destination={selected} title={labels.selected} />
            {alreadyActive ? <p role="status" className="text-sm text-warning">{labels.activeEverywhere}</p> : null}
            {issue === "pinUnknown" ? <p role="status" className="text-sm text-warning">{labels.pinUnknown}</p> : null}
          </>
        ) : null}
        {action === "rollback" && previous ? (
          <>
            <RevisionComparison versions={versions} active={state?.activeRevision ? [state.activeRevision] : []}
              destination={previous} title={t("release.colRollback")} />
            <p className="text-sm text-muted-foreground">{labels.rollbackOnly}</p>
          </>
        ) : null}
        {(action === "scale" || action === "restart") && state ? (
          <div className="flex flex-wrap items-baseline gap-2 text-sm">
            {t("release.colActive")} <VersionStamp uid={state.activeRevision} versions={versions} />
          </div>
        ) : null}
        {command ? (
          <div className="flex min-w-0 flex-col items-start gap-2">
            <Command className="w-full justify-between">{command}</Command>
            <p className="text-xs text-muted-foreground">{t("planBox.review")}</p>
          </div>
        ) : (
          <p role="status" className="text-sm text-muted-foreground">
            {blocked ?? (action === "deploy" && source === "image" ? t("planBox.digestHint")
              : action === "deploy" && source === "git" && commit ? labels.invalidCommit
              : action === "scale" && choice && replicas ? labels.invalidReplicas
              : action === "rollback" ? labels.rollbackOne : t("planBox.missing"))}
          </p>
        )}
        <VersionNotes versions={versions} />
      </div>
    </Section>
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

function ImagePicker({ versions, digest, onChange }: {
  versions: Versions; digest: string; onChange: (value: string) => void;
}) {
  const labels = useAppLabels();
  const images = useMemo(() => new Map([...versions.artifacts.values()].map((image) => [image.spec.digest, image])), [versions]);
  if (!images.size) return null;
  return (
    <label className={labelClass}>
      {labels.registered}
      <select className={selectClass} value={images.has(digest) ? digest : ""} onChange={(e) => onChange(e.currentTarget.value)}>
        <option value="">{labels.manual}</option>
        {[...images.values()].map(({ spec }) => (
          <option key={spec.digest} value={spec.digest}>{spec.digest} · {spec.platforms.join(", ")}</option>
        ))}
      </select>
    </label>
  );
}
