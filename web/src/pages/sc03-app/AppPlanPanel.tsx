import { ArrowRight, ClipboardList } from "lucide-react";
import { useState } from "react";
import { Command } from "@/components/Command";
import { Section } from "@/components/Section";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useI18n } from "@/i18n/I18nProvider";
import { appChangeCommand, isUuid, routeScope, type AppChange } from "@/lib/cli";
import { currentRelease, type AppDetail, type AppScope } from "./app";

const selectClass =
  "h-9 w-full min-w-0 rounded-md border border-input bg-background px-3 text-sm shadow-xs focus-visible:ring-2 focus-visible:ring-ring";
const labelClass = "flex min-w-0 flex-col gap-2 text-sm font-medium";

type Action = "deploy" | "scale" | "restart" | "rollback";
type Source = "image" | "git" | "revision";

export function AppPlanPanel({ detail, params }: { detail: AppDetail; params: AppScope }) {
  const { t, formatNumber } = useI18n();
  const { app, revisions, releases } = detail;
  const { generation, uid, org, project, environment } = app.metadata;
  const release = currentRelease(releases.items);
  const placements = (app.status.placements ?? []).filter((p) => isUuid(p.placementRef));
  const scalable = placements.filter((row) => {
    const p = app.spec.placements.find((decl) => decl.name === row.name);
    const service = p && app.spec.services[p.service];
    return service?.availability === "replicated" && !service.volumes?.length && !p?.scheduling?.serverRef;
  });
  const destinations = (release?.status.placements ?? []).filter(
    (p) => isUuid(p.lastHealthyRevision) && p.lastHealthyRevision !== p.activeRevision &&
      placements.some((entry) => entry.placementRef === p.placementRef),
  );
  const versions = (revisions?.items ?? []).filter((r) =>
    r.spec.applicationRef === uid && r.metadata.org === org && r.metadata.project === project &&
    r.metadata.environment === environment && isUuid(r.metadata.uid),
  );
  const pinned = app.spec.source?.image?.split("@")[1];
  const [action, setAction] = useState<Action>("deploy");
  const [source, setSource] = useState<Source>(app.spec.source?.git ? "git" : "image");
  const [digest, setDigest] = useState(pinned && /^sha256:[0-9a-f]{64}$/.test(pinned) ? pinned : "");
  const [commit, setCommit] = useState("");
  const [revision, setRevision] = useState("");
  const [target, setTarget] = useState("");
  const [replicas, setReplicas] = useState("");
  const choices = action === "rollback" ? placements.filter((p) =>
    destinations.some((d) => d.placementRef === p.placementRef)) : action === "scale" ? scalable : placements;
  const placement = choices.length === 1 ? choices[0]?.placementRef ?? "" :
    choices.find((p) => p.placementRef === target)?.placementRef ?? "";
  const declaration = app.spec.placements.find((p) => p.name === choices.find((row) => row.placementRef === placement)?.name);
  const previous = destinations.find((p) => p.placementRef === placement)?.lastHealthyRevision;
  const actions: { value: Action; label: string }[] = [{ value: "deploy", label: t("planBox.deploy") }];
  if (placements.length && release) {
    if (scalable.length) actions.push({ value: "scale", label: t("planBox.scale") });
    actions.push({ value: "restart", label: t("planBox.restart") });
    if (destinations.length) actions.push({ value: "rollback", label: t("planBox.rollback") });
  }

  function change(): AppChange {
    if (action === "scale") return { kind: "scale", placement, replicas };
    if (action === "restart") return { kind: "restart", placement };
    if (action === "rollback") return { kind: "rollback", placement, revision: previous ?? "" };
    if (source === "git") return { kind: "git", commit: app.spec.source?.git ? commit : "" };
    if (source === "revision") {
      return { kind: "revision", revision: versions.some((v) => v.metadata.uid === revision) ? revision : "" };
    }
    return { kind: "image", digest: pinned ?? digest };
  }

  const matches = uid === params.app && org === params.org && project === params.project && environment === params.env;
  const unchanged = action === "scale" && declaration?.replicas === Number(replicas);
  const command = matches && actions.some((a) => a.value === action) && !unchanged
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
              aria-pressed={value === action} onClick={() => setAction(value)}>
              {label}
            </Button>
          ))}
        </div>
        <div className="grid min-w-0 items-end gap-3 md:grid-cols-[minmax(10rem,1fr)_minmax(0,2fr)]">
          {action === "deploy" ? (
            <>
              <label className={labelClass}>
                {t("planBox.source")}
                <select className={selectClass} value={source} onChange={(e) => setSource(e.currentTarget.value as Source)}>
                  <option value="image">{t("planBox.image")}</option>
                  {app.spec.source?.git ? <option value="git">{t("planBox.git")}</option> : null}
                  {versions.length ? <option value="revision">{t("planBox.revision")}</option> : null}
                </select>
              </label>
              {source === "revision" ? (
                <label className={labelClass}>
                  {t("planBox.revision")}
                  <select className={selectClass} value={revision} onChange={(e) => setRevision(e.currentTarget.value)}>
                    <option value="">{t("planBox.choose")}</option>
                    {versions.map((row) => <option key={row.metadata.uid} value={row.metadata.uid}>{row.metadata.uid}</option>)}
                  </select>
                </label>
              ) : (
                <label className={labelClass}>
                  {source === "git" ? t("planBox.commit") : t("planBox.digest")}
                  <Input className="font-mono" autoComplete="off" spellCheck={false} maxLength={128}
                    readOnly={source === "image" && pinned !== undefined}
                    placeholder={source === "git" ? t("planBox.commitHint") : "sha256:…"}
                    value={source === "git" ? commit : digest}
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
                    <option key={p.placementRef} value={p.placementRef}>{p.name} · {p.placementRef.slice(0, 8)}</option>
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
        {command ? (
          <div className="flex min-w-0 flex-col items-start gap-2">
            <Command className="w-full justify-between">{command}</Command>
            <p className="text-xs text-muted-foreground">{t("planBox.review")}</p>
          </div>
        ) : (
          <p role="status" className="text-sm text-muted-foreground">
            {unchanged ? t("planBox.unchanged") : action === "deploy" && source === "image" ? t("planBox.digestHint") : t("planBox.missing")}
          </p>
        )}
      </div>
    </Section>
  );
}
