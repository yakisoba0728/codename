import { useState } from "react";
import { useAppContext } from "@/app/AppContext";
import { PartialNote } from "@/components/PartialNote";
import { ProblemCard } from "@/components/ProblemCard";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cli, isResourceName, routeScope } from "@/lib/cli";
import { loadRegistries, registryPath, selectableGroup } from "../sc02-projects/launch";
import type { AppDetail } from "./app";
import { ApplicationPlanForm, fieldClass, fieldRow, PlanWarning, type PlanControls } from "./ApplicationPlanForm";
import { dockerService, editApplication, movablePlacements } from "./edit";
import { useEditorLabels } from "./editorLabels";
import { gitFields, type Registry } from "./gitSource";
import { GitSourceFields, useGitChoices } from "./GitSourceFields";
import { useAppLabels } from "./labels";
import { ImagePicker } from "./parts";
import type { PlanPlacement } from "./plan";
import { usePlanLabels } from "./planLabels";
import { selectClass } from "./ResultList";
import { ServiceFields } from "./ServiceFields";
import { serviceSettings, type ServiceSettings } from "./serviceSettings";
import { declaredImage } from "./versions";

interface Props extends PlanControls {
  detail: AppDetail;
  placements: readonly PlanPlacement[];
}

export function SpecForm({ detail, placements, ...controls }: Props) {
  const { t } = useI18n();
  const { client } = useAppContext();
  const labels = useAppLabels();
  const copy = usePlanLabels();
  const editor = useEditorLabels();
  const { app } = detail;
  const image = declaredImage(app.spec.source?.image);
  const [fromGit, setGitSource] = useState(false);
  const [git, setGit] = useState(() => gitFields(app.spec));
  const choices = useGitChoices(controls.scope.org, fromGit);
  const needRegistry = !!image || fromGit;
  const accounts = useApi(async (signal) => needRegistry ? loadRegistries(client, controls.scope.org, signal) : undefined,
    [client, controls.scope.org, needRegistry]);
  const registries: Registry[] = accounts.status === "ready" ? accounts.data?.items ?? [] : [];
  const services = Object.keys(app.spec.services).filter(isResourceName);
  const movable = movablePlacements(detail, placements);
  const [serviceName, setServiceName] = useState(services[0] ?? "");
  const service = app.spec.services[serviceName];
  const [drafts, setDrafts] = useState(new Map<string, ServiceSettings>());
  const [revision, setRevision] = useState(0);
  const values = drafts.get(serviceName) ?? (service ? serviceSettings(service) : undefined);
  function change(patch?: Partial<ServiceSettings>) {
    const edits = new Map(drafts);
    if (patch && values) edits.set(serviceName, { ...values, ...patch });
    else edits.delete(serviceName);
    setDrafts(edits);
    setRevision((previous) => previous + 1);
  }
  const [registry, setRegistry] = useState("");
  const [pin, setPin] = useState(image?.pin ?? "");
  const [placement, setPlacement] = useState(movable[0]?.ref ?? "");
  const [group, setGroup] = useState("");
  const selected = movable.find((p) => p.ref === placement);
  const groups = [...detail.groups.values()].filter((g) => selectableGroup(g) && g.metadata.uid !== selected?.groupRef);
  const result = editApplication(detail, placements, registries, {
    registry, pin, placement, group, services: drafts, revision,
    git: fromGit ? { fields: git, sources: choices.items } : undefined,
  });
  const field = {
    ...editor, port: t("environment.launch.port"), health: t("environment.launch.health"),
    group: t("environment.launch.group"), image: t("planBox.image"),
  };
  const issue = "issue" in result ? result.issue : undefined;
  const message = !issue ? undefined :
    issue === "port" || issue === "health" || issue === "replicas" ? t(`environment.launch.problem.${issue}`) :
    issue === "invalidPlacements" || issue === "invalidPin" ? labels[issue] :
    issue === "unsupported" || issue === "gitBinding" || issue === "unchanged" || issue === "registryMissing" ? copy[issue] : editor[issue];
  const reason = "issue" in result && result.service ? `${result.service} · ${message}` : message;

  return (
    <ApplicationPlanForm {...controls} title={copy.edit} reason={reason}
      request={"request" in result ? result.request : undefined}
      command={cli.specApply(routeScope(controls.scope))} alternative={<p>{copy.specCli}</p>}>
      <p className="text-sm text-muted-foreground">{copy.editable}</p>
      <label className={fieldClass}>{editor.source}
        <select className={selectClass} value={fromGit ? "git" : "keep"} onChange={(e) => setGitSource(e.currentTarget.value === "git")}>
          <option value="keep">{image ? editor.image : editor.keep}</option>
          <option value="git">{editor.git}</option>
        </select>
      </label>
      {needRegistry && accounts.status === "error" ? <ProblemCard error={accounts.error} headingLevel={3} onRetry={accounts.reload} />
        : accounts.status === "ready" && accounts.data && !accounts.data.complete ? <PartialNote>{copy.registryPartial}</PartialNote> : null}
      {fromGit ? (
        <>
          {image ? <PlanWarning>{editor.replaceImage}</PlanWarning> : null}
          <GitSourceFields choices={choices} fields={git} registries={registries}
            change={(patch) => setGit((current) => ({ ...current, ...patch }))} />
        </>
      ) : image ? (
        <>
          <div className={fieldRow}>
            <label className={fieldClass}>{t("environment.launch.registry")}
              <select className={selectClass} value={registry} onChange={(event) => {
                const next = event.currentTarget.value;
                setRegistry(next);
                setPin(next ? "" : image.pin ?? "");
              }}>
                <option value="">{copy.keepSource} · {image.name}</option>
                {registries.filter((r) => registryPath(r) !== image.repository).map((r) => (
                  <option key={r.uid} value={r.uid}>{r.name} · {registryPath(r)} · {r.uid}</option>
                ))}
              </select>
            </label>
            <label className={fieldClass}>{copy.pin}
              <Input value={pin} onChange={(event) => setPin(event.currentTarget.value.trim())}
                placeholder="sha256:…" className="font-mono" spellCheck={false} />
            </label>
          </div>
          {!registry ? <ImagePicker versions={detail.versions} digest={pin} onChange={setPin} /> : null}
          {registry ? <PlanWarning>{copy.changedRegistry}</PlanWarning>
            : image.pin && !pin ? <PlanWarning>{copy.unpin}</PlanWarning> : null}
        </>
      ) : null}
      {service && values ? (
        <>
          <div className={fieldRow}>
            <label className={fieldClass}>{editor.service}
              <select className={selectClass} value={serviceName} onChange={(event) => setServiceName(event.currentTarget.value)}>
                {services.map((name) => <option key={name} value={name}>{name}</option>)}
              </select>
            </label>
            {drafts.has(serviceName) ? (
              <Button type="button" variant="outline" onClick={() => change()}>{editor.restore}</Button>
            ) : null}
          </div>
          {services.length > 1 ? <p className="text-xs text-muted-foreground">{editor.servicesHint}</p> : null}
          <ServiceFields key={serviceName} service={service} values={values} change={change}
            docker={dockerService(detail, serviceName, selected?.name, group)} />
        </>
      ) : null}
      {selected ? (
        <div className={fieldRow}>
          <label className={fieldClass}>{t("planBox.placement")}
            <select className={selectClass} value={placement} onChange={(event) => { setPlacement(event.currentTarget.value); setGroup(""); }}>
              {movable.map((p) => <option key={p.ref} value={p.ref}>{p.name} · {p.ref}</option>)}
            </select>
          </label>
          <label className={fieldClass}>{field.group}
            <select className={selectClass} value={group} onChange={(event) => setGroup(event.currentTarget.value)}>
              <option value="">{detail.groupNames.get(selected.groupRef)} · {selected.groupRef}</option>
              {groups.map((g) => (
                <option key={g.metadata.uid} value={g.metadata.uid}>{g.metadata.name} · {g.spec.runtime} · {g.status.phase} · {g.metadata.uid}</option>
              ))}
            </select>
          </label>
        </div>
      ) : <p className="text-sm text-muted-foreground">{copy.placementEdit}</p>}
      {selected ? <p className="text-xs text-muted-foreground">{t("environment.launch.groupScope")}</p> : null}
      {selected && !detail.groupsComplete ? <PartialNote>{t("environment.launch.partial")}</PartialNote> : null}
      {"changes" in result ? (
        <div className="flex min-w-0 flex-col gap-2 rounded-lg border bg-muted/20 p-3 text-sm">
          <span className="font-medium">{copy.preview} · {app.metadata.name}</span>
          <dl className="grid min-w-0 gap-2 [overflow-wrap:anywhere]">
            {result.changes.map((change) => (
              <div key={`${change.service ?? ""}/${change.field}`} className="grid min-w-0 gap-1 md:grid-cols-[minmax(8rem,1fr)_minmax(0,3fr)]">
                <dt className="text-muted-foreground">{change.service && `${change.service} · `}{field[change.field]}</dt>
                <dd className="font-mono text-xs">{change.before || "–"} → {change.after || "–"}</dd>
              </div>
            ))}
          </dl>
        </div>
      ) : null}
    </ApplicationPlanForm>
  );
}
