import { useState } from "react";
import { useAppContext } from "@/app/AppContext";
import { PartialNote } from "@/components/PartialNote";
import { ProblemCard } from "@/components/ProblemCard";
import { Input } from "@/components/ui/input";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cli, routeScope } from "@/lib/cli";
import { loadRegistries, registryPath, selectableGroup } from "../sc02-projects/launch";
import type { AppDetail } from "./app";
import { ApplicationPlanForm, fieldClass, fieldRow, PlanWarning, type PlanControls } from "./ApplicationPlanForm";
import { editableHttp, editApplication, movablePlacements, type Registry } from "./edit";
import { useAppLabels } from "./labels";
import { ImagePicker } from "./parts";
import type { PlanPlacement } from "./plan";
import { usePlanLabels } from "./planLabels";
import { selectClass } from "./ResultList";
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
  const { app } = detail;
  const image = declaredImage(app.spec.source?.image);
  const accounts = useApi(async (signal) => !image ? undefined : loadRegistries(client, controls.scope.org, signal),
    [client, controls.scope.org, image?.repository]);
  const registries: Registry[] = accounts.status === "ready" ? accounts.data?.items ?? [] : [];
  const services = Object.entries(app.spec.services).filter(([, spec]) => editableHttp(spec));
  const movable = movablePlacements(detail, placements);
  const [serviceName, setServiceName] = useState(services[0]?.[0] ?? "");
  const service = app.spec.services[serviceName];
  const [port, setPort] = useState(String(service?.ports?.[0]?.port ?? ""));
  const oldHealth = service?.probes?.readiness?.httpGet?.path;
  const [health, setHealth] = useState(oldHealth ?? "");
  const [registry, setRegistry] = useState("");
  const [pin, setPin] = useState(image?.pin ?? "");
  const [placement, setPlacement] = useState(movable[0]?.ref ?? "");
  const [group, setGroup] = useState("");
  const selected = movable.find((p) => p.ref === placement);
  const groups = [...detail.groups.values()].filter((g) => selectableGroup(g) && g.metadata.uid !== selected?.groupRef);
  const result = editApplication(detail, placements, registries, { service: serviceName, port, health, registry, pin, placement, group });
  const field = {
    port: t("environment.launch.port"), health: t("environment.launch.health"),
    group: t("environment.launch.group"), image: t("planBox.image"),
  };
  const issue = "issue" in result ? result.issue : undefined;
  const reason = !issue ? undefined :
    issue === "port" || issue === "health" || issue === "replicas" ? t(`environment.launch.problem.${issue}`) :
    issue === "invalidPlacements" || issue === "invalidPin" ? labels[issue] : copy[issue];

  return (
    <ApplicationPlanForm {...controls} title={copy.edit} reason={reason}
      request={"request" in result ? result.request : undefined}
      command={cli.specApply(routeScope(controls.scope))} alternative={<p>{copy.specCli}</p>}>
      <p className="text-sm text-muted-foreground">{copy.editable}</p>
      {image ? (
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
          {accounts.status === "error" ? <ProblemCard error={accounts.error} headingLevel={3} onRetry={accounts.reload} />
            : accounts.status === "ready" && accounts.data && !accounts.data.complete ? <PartialNote>{copy.registryPartial}</PartialNote> : null}
          {registry ? <PlanWarning>{copy.changedRegistry}</PlanWarning>
            : image.pin && !pin ? <PlanWarning>{copy.unpin}</PlanWarning> : null}
        </>
      ) : <PartialNote>{copy.noSourceEdit}</PartialNote>}
      {services.length ? (
        <>
          <div className="grid min-w-0 gap-3 md:grid-cols-3">
            <label className={fieldClass}>{copy.service}
              <select className={selectClass} value={serviceName} onChange={(event) => {
                const name = event.currentTarget.value;
                setServiceName(name);
                setPort(String(app.spec.services[name]?.ports?.[0]?.port ?? ""));
                setHealth(app.spec.services[name]?.probes?.readiness?.httpGet?.path ?? "");
              }}>
                {services.map(([name]) => <option key={name} value={name}>{name}</option>)}
              </select>
            </label>
            <label className={fieldClass}>{field.port}
              <Input type="number" min={1} max={65535} inputMode="numeric" value={port} onChange={(event) => setPort(event.currentTarget.value)} />
            </label>
            <label className={fieldClass}>{field.health}
              <Input maxLength={1024} value={health} placeholder="/healthz" onChange={(event) => setHealth(event.currentTarget.value)} />
            </label>
          </div>
          {oldHealth && !health ? <PlanWarning>{copy.removeProbe}</PlanWarning> : null}
        </>
      ) : <PartialNote>{copy.noServiceEdit}</PartialNote>}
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
      {selected && !detail.groupsComplete ? <PartialNote>{t("environment.launch.partial")}</PartialNote> : null}
      {"changes" in result ? (
        <div className="flex min-w-0 flex-col gap-2 rounded-lg border bg-muted/20 p-3 text-sm">
          <span className="font-medium">{copy.preview} · {app.metadata.name}</span>
          <dl className="grid min-w-0 gap-2 [overflow-wrap:anywhere]">
            {result.changes.map((change) => (
              <div key={change.field} className="grid min-w-0 gap-1 md:grid-cols-[minmax(8rem,1fr)_minmax(0,3fr)]">
                <dt className="text-muted-foreground">{field[change.field]}</dt>
                <dd className="font-mono text-xs">{change.before || "–"} → {change.after || "–"}</dd>
              </div>
            ))}
          </dl>
        </div>
      ) : null}
    </ApplicationPlanForm>
  );
}
