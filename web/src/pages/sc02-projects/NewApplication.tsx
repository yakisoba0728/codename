import { Box, ChevronDown, ChevronUp } from "lucide-react";
import { useId, useRef, useState } from "react";
import { writesLocked } from "@/api/changes";
import { useAppContext } from "@/app/AppContext";
import { AsyncContent } from "@/components/AsyncContent";
import { Command } from "@/components/Command";
import { PartialNote } from "@/components/PartialNote";
import { RefreshButton } from "@/components/RefreshButton";
import { Section } from "@/components/Section";
import { TextLink } from "@/components/TextLink";
import { UntrustedText } from "@/components/UntrustedText";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useResource } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cli, firstAppCommands, routeScope, type NewApp } from "@/lib/cli";
import { ApplicationPlanForm, PlanWarning } from "../sc03-app/ApplicationPlanForm";
import { useEditorLabels } from "../sc03-app/editorLabels";
import { gitFields } from "../sc03-app/gitSource";
import { GitSourceFields, useGitChoices } from "../sc03-app/GitSourceFields";
import { usePlanLabels } from "../sc03-app/planLabels";
import { ServiceFields } from "../sc03-app/ServiceFields";
import { serviceSettings, type ServiceSettings } from "../sc03-app/serviceSettings";
import type { EnvironmentPath, EnvironmentView } from "./environment";
import { loadLaunchOptions, registryPath, replicaLimit, type LaunchOptions } from "./launch";
import { newAppPlan, presetService, presets, type Preset } from "./newAppPlan";
import { isProduction } from "./projects";

const label = "flex min-w-0 flex-col gap-1.5 text-sm font-medium";
const select = "h-9 w-full min-w-0 rounded-md border border-input bg-background px-2.5 text-sm focus-visible:ring-2 focus-visible:ring-ring";
const row = "grid min-w-0 gap-3 md:grid-cols-2";

interface Props {
  path: EnvironmentPath;
  view: EnvironmentView;
  reloadEnvironment: () => void;
}

export function NewApplication({ path, view, reloadEnvironment, initiallyOpen = false }: Props & { initiallyOpen?: boolean }) {
  const { t } = useI18n();
  const { access } = useAppContext();
  const [open, setOpen] = useState(initiallyOpen);
  const opener = useRef<HTMLButtonElement>(null);
  if (writesLocked(access)) return <PartialNote>{t("planBox.locked")}</PartialNote>;
  const close = () => { setOpen(false); opener.current?.focus(); };
  return (
    <Section icon={Box} title={t("environment.launch.title")} description={t("environment.launch.hint")} flush
      aside={
        <Button ref={opener} type="button" size="sm" variant={open ? "outline" : "default"} aria-expanded={open} onClick={() => setOpen(!open)}>
          {open ? <ChevronUp aria-hidden /> : <ChevronDown aria-hidden />}
          {open ? t("environment.launch.close") : t("environment.launch.open")}
        </Button>
      }>
      {open ? <Options path={path} view={view} reloadEnvironment={reloadEnvironment} close={close} /> : null}
    </Section>
  );
}

function Options({ path, view, reloadEnvironment, close }: Props & { close: () => void }) {
  const { client } = useAppContext();
  // Keep the form mounted while refreshing a newly connected group or
  // registry. Do not offer a plan against the previous list during that read.
  const [version, setVersion] = useState(0);
  const options = useResource(async (signal) => ({
    value: await loadLaunchOptions(client, path, signal), version,
  }), [client, path.org, path.project, path.env], version);
  return (
    <div className="min-w-0 p-5">
      <AsyncContent state={options}>
        {(resources) => <Draft path={path} view={view} options={resources.value} refreshing={resources.version !== version}
          reload={() => setVersion((n) => n + 1)} reloadEnvironment={reloadEnvironment} close={close} />}
      </AsyncContent>
    </div>
  );
}

function Draft({ path, view, options, refreshing, reload, close, reloadEnvironment }: Props & {
  options: LaunchOptions; refreshing: boolean; reload: () => void; close: () => void;
}) {
  const { t, formatNumber } = useI18n();
  const { groups, registries, servers, partial, environments } = options;
  const pinHint = useId();
  const routeHint = useId();
  const groupHint = useId();
  const [env, setEnv] = useState(path.env);
  const switching = env !== path.env;
  const destination = environments.find((item) => item.metadata.uid === env);
  const workers = servers.filter((s) => s.spec.roles.includes("workload"));
  const edges = servers.filter((s) => s.spec.roles.includes("edge"));
  const [name, setName] = useState("");
  const [groupId, setGroup] = useState(groups.length === 1 ? groups[0]?.metadata.uid ?? "" : groups.length ? "" : "new");
  const [worker, setWorker] = useState(workers.length === 1 ? workers[0]?.metadata.uid ?? "" : "");
  const [edge, setEdge] = useState("");
  const [groupName, setGroupName] = useState("");
  const [registryId, setRegistry] = useState(registries.length === 1 ? registries[0]?.uid ?? "" : registries.length ? "" : "new");
  const [image, setImage] = useState("");
  const [registryName, setRegistryName] = useState("");
  const [digest, setDigest] = useState("");
  const editor = useEditorLabels();
  const copy = usePlanLabels();
  const [replicas, setReplicas] = useState("1");
  const [preset, setPreset] = useState<Preset>("web");
  const [fromGit, setGitSource] = useState(false);
  const [git, setGit] = useState(() => gitFields());
  const choices = useGitChoices(path.org, fromGit && !switching);
  const [fields, setFields] = useState(() => serviceSettings(presetService("web")));
  const [revision, setRevision] = useState(0);
  function change(patch: Partial<ServiceSettings>) {
    setFields((previous) => ({ ...previous, ...patch }));
    // Keep entered values out of the retry key.
    setRevision((previous) => previous + 1);
  }
  const { port, health, interval, timeout, cpu, memory, variables } = fields;
  const advanced = !!(cpu || memory || variables.length);
  const guide = !fromGit && (preset === "web" || preset === "static") && !advanced &&
    (!health || (interval === "10" && timeout === "3"));
  const [host, setHost] = useState("");
  const group = groups.find((item) => item.metadata.uid === groupId);
  const registry = registries.find((item) => item.uid === registryId);
  const newGroup = groupId === "new";
  const newRegistry = !fromGit && registryId === "new";
  const workerRef = workers.some((row) => row.metadata.uid === worker) ? worker : "";
  const edgeRef = edges.some((row) => row.metadata.uid === edge) ? edge : "";
  const routeEnabled = guide && (newGroup ? !!edgeRef : !!group?.spec.edgeServerRef);
  const docker = group?.spec.runtime === "docker";
  const maxReplicas = newGroup ? 1 : group ? replicaLimit(group) : 100;
  const form: NewApp = {
    name, digest, pinImage: !!digest, port, health,
    replicas: newGroup ? "1" : replicas,
    hostname: routeEnabled ? host : "",
    repository: newRegistry ? image : registry ? registryPath(registry) : "",
    registry: newRegistry ? { name: registryName || name } : { id: registry?.uid ?? "", generation: registry?.generation },
    group: newGroup ? { name: groupName || name, server: workerRef, ...(edgeRef ? { edge: edgeRef } : {}) } : { id: group?.metadata.uid ?? "" },
  };
  const draft = newAppPlan(path, view, options, form, {
    preset, fields, revision, git: fromGit ? { fields: git, sources: choices.items } : undefined,
  });
  const request = switching || refreshing ? undefined : draft.request;
  const scope = routeScope(path);
  const duplicate = view.apps.items.some((item) => item.metadata.name === name) ||
    (newGroup && groups.some((item) => item.metadata.name === (groupName || name))) ||
    (newRegistry && registries.some((item) => item.name === (registryName || name) || registryPath(item) === image));
  const plan = guide ? firstAppCommands(scope, form) : undefined;
  const invalid = !plan ? undefined : draft.error === "scope" ? "scope" : duplicate ? "duplicate" :
    Number(form.replicas) > maxReplicas ? "replicas" : "error" in plan ? plan.error : undefined;
  const issue = draft.error;
  const reason = refreshing ? t("app.loading") : switching ? t(destination ? "environment.launch.switchHint" : "environment.launch.problem.scope") :
    issue === "prerequisites" ? (guide ? t("environment.launch.prerequisites") : editor.prerequisites) :
    issue === "unsupported" ? copy.unsupported :
    issue === "scope" || issue === "name" || issue === "duplicate" || issue === "group" || issue === "replicas" ||
    issue === "port" || issue === "health" || issue === "registry" || issue === "digest"
      ? t(`environment.launch.problem.${issue}`) : issue ? editor[issue] : undefined;
  const commands = !refreshing && !switching && !invalid && plan && "steps" in plan ? plan : undefined;
  const example = request && !commands && !variables.length
    ? { file: "spec-plan.json", body: JSON.stringify(request.body, null, 2) } : undefined;

  return (
    <ApplicationPlanForm scope={path} title={t("environment.launch.title")} request={request} reason={reason}
      onCancel={close} reload={reloadEnvironment} command={request && !commands ? cli.specApply(scope) : undefined} example={example}
      alternative={commands ? <FirstDeployCommands plan={commands} /> : request && variables.length ? <p>{editor.omitValues}</p> : undefined}>
      <div className={row}>
        <label className={label}>{t("environment.launch.target")}
          <select className={select} value={env} disabled={!environments.length} onChange={(e) => setEnv(e.currentTarget.value)}>
            {[view.environment, ...environments].map(({ metadata: m }) => (
              <option key={m.uid} value={m.uid}>{view.project.metadata.name} / {m.name} · {m.uid}</option>
            ))}
          </select>
        </label>
        {destination ? (
          <TextLink to={{ name: "environment", params: { ...path, env: destination.metadata.uid }, query: { newApp: "1" } }}>
            {t("environment.launch.switch")}
          </TextLink>
        ) : (
          <div className="flex items-center gap-2 self-end">
            {groups.some((g) => g.status.phase === "Unknown") ? (
              <p className="text-sm text-muted-foreground">{t("environment.launch.ready")}</p>
            ) : null}
            {refreshing ? <p role="status" className="text-sm">{t("app.loading")}</p> : <RefreshButton onClick={reload} />}
          </div>
        )}
      </div>
      {switching ? null : (
        <>
          {partial || !view.apps.complete ? <PartialNote>{t("environment.launch.partial")}</PartialNote> : null}
          {isProduction(view.environment) ? <PlanWarning>{t("environment.launch.production")}</PlanWarning> : null}
          <div className={row}>
            <label className={label}>{t("environment.launch.name")}
              <Input placeholder="hello" value={name} maxLength={63} onChange={(e) => setName(e.currentTarget.value)} />
            </label>
            <label className={label}>{t("environment.launch.group")}
              <select className={select} aria-describedby={groupHint} value={group?.metadata.uid ?? (newGroup && guide ? "new" : "")} onChange={(e) => { setGroup(e.currentTarget.value); setReplicas("1"); setHost(""); }}>
                <option value="">{t("environment.launch.choose")}</option>
                {groups.map((g) => <option key={g.metadata.uid} value={g.metadata.uid}>{g.metadata.name} · {g.spec.runtime} · {g.status.phase} · {g.metadata.uid}</option>)}
                {guide ? <option value="new">{t("environment.launch.newGroup")}</option> : null}
              </select>
            </label>
          </div>
          <p id={groupHint} className="text-xs text-muted-foreground">{t("environment.launch.groupScope")}</p>
          <div className={row}>
            <label className={label}>{editor.preset}
              <select className={select} value={preset} onChange={(event) => {
                const next = presets.find((item) => item === event.currentTarget.value);
                if (!next || next === preset) return;
                const defaults = serviceSettings(presetService(next));
                change({ port: defaults.port, health: defaults.health, interval: defaults.interval, timeout: defaults.timeout });
                setPreset(next);
                setHost("");
              }}>
                {presets.map((item) => <option key={item} value={item}>{editor[item]}</option>)}
              </select>
            </label>
            <label className={label}>{editor.source}
              <select className={select} value={fromGit ? "git" : "image"} onChange={(e) => setGitSource(e.currentTarget.value === "git")}>
                <option value="image">{editor.image}</option>
                <option value="git">{editor.git}</option>
              </select>
            </label>
          </div>
          <p className="text-xs text-muted-foreground">{editor.presetHint}</p>
          {preset === "worker" ? <PlanWarning>{editor.workerHint}</PlanWarning> : null}
          {newGroup && guide ? (
            <div className="grid min-w-0 gap-3 rounded-lg border bg-muted/20 p-3 md:grid-cols-3">
              <label className={label}>{t("environment.launch.groupName")}
                <Input value={groupName} placeholder={name || "hello"} maxLength={63} onChange={(e) => setGroupName(e.currentTarget.value)} />
              </label>
              <label className={label}>{t("environment.launch.worker")}
                <select className={select} value={workerRef} onChange={(e) => setWorker(e.currentTarget.value)}>
                  <option value="">{workers.length ? t("environment.launch.choose") : t("environment.launch.noWorker")}</option>
                  {workers.map(({ metadata: m }) => <option key={m.uid} value={m.uid}>{m.name} · {m.uid.slice(0, 8)}</option>)}
                </select>
              </label>
              <label className={label}>{t("environment.launch.edge")}
                <select className={select} value={edgeRef} onChange={(e) => setEdge(e.currentTarget.value)}>
                  <option value="">{t("environment.launch.private")}</option>
                  {edges.map(({ metadata: m }) => <option key={m.uid} value={m.uid}>{m.name} · {m.uid.slice(0, 8)}</option>)}
                </select>
              </label>
            </div>
          ) : null}
          {fromGit ? (
            <GitSourceFields choices={choices} fields={git} registries={registries}
              change={(patch) => setGit((current) => ({ ...current, ...patch }))} />
          ) : (
            <>
              <div className={row}>
                <label className={label}>{t("environment.launch.registry")}
                  <select className={select} value={registry?.uid ?? (newRegistry && guide ? "new" : "")} onChange={(e) => { setRegistry(e.currentTarget.value); setDigest(""); }}>
                    <option value="">{t("environment.launch.choose")}</option>
                    {registries.map((r) => <option key={r.uid} value={r.uid}>{r.name} · {registryPath(r)}</option>)}
                    {guide ? <option value="new">{t("environment.launch.newRegistry")}</option> : null}
                  </select>
                </label>
                <label className={label}>{t("environment.launch.digest")}
                  <Input className="font-mono" placeholder="sha256:…" spellCheck={false} autoComplete="off" aria-describedby={pinHint}
                    value={digest} onChange={(e) => setDigest(e.currentTarget.value.trim())} />
                </label>
              </div>
              <p id={pinHint} className="text-xs text-muted-foreground">{t("environment.launch.pin")}</p>
              {newRegistry && guide ? (
                <div className={`${row} rounded-lg border bg-muted/20 p-3`}>
                  <label className={label}>{t("environment.launch.registryName")}
                    <Input value={registryName} placeholder={name || "hello"} maxLength={63} onChange={(e) => setRegistryName(e.currentTarget.value)} />
                  </label>
                  <label className={label}>{t("environment.launch.repository")}
                    <Input value={image} placeholder="registry.example.test/team/hello" autoComplete="off"
                      onChange={(e) => setImage(e.currentTarget.value.trim())} />
                  </label>
                </div>
              ) : null}
            </>
          )}
          <ServiceFields service={presetService(preset)} values={fields} change={change} docker={docker}
            replicas={(
              <label className={label}>{t("environment.launch.replicas", { count: formatNumber(maxReplicas) })}
                <Input type="number" min="1" max={maxReplicas} disabled={newGroup} value={form.replicas} onChange={(e) => setReplicas(e.currentTarget.value)} />
              </label>
            )}
            hostname={guide ? (
              <label className={label}>{t("environment.launch.hostname")}
                <Input value={form.hostname} disabled={!routeEnabled} aria-describedby={routeHint}
                  placeholder={routeEnabled ? "app.example.test" : t("environment.launch.private")}
                  onChange={(e) => setHost(e.currentTarget.value)} />
              </label>
            ) : undefined}
          />
          {guide ? <p id={routeHint} className="text-xs text-muted-foreground">{t("environment.launch.routeOnly")}</p> : null}
          {!docker && advanced ? (
            <Button variant="outline" type="button" onClick={() => change({ cpu: "", memory: "", variables: [] })}>
              {editor.resetDocker}
            </Button>
          ) : null}
          {request && group ? (
            <div className="flex min-w-0 flex-col gap-1 rounded-lg border bg-muted/20 p-3 text-sm [overflow-wrap:anywhere]">
              <span className="font-medium">{t("environment.launch.preview")} · {name}</span>
              <code className="text-xs">{draft.description}</code>
              <span><UntrustedText text={group.metadata.name} source="placement-group" /> · {group.spec.runtime} · {group.metadata.uid}</span>
              <span>{draft.service} · {preset === "worker" ? "TCP" : "HTTP"} {port} · × {replicas}</span>
              {health ? <span>{health} · {editor.interval} {interval} · {editor.timeout} {timeout}</span> : null}
              {cpu ? <span>{editor.cpu} · {cpu}</span> : null}
              {memory ? <span>{editor.memory} · {memory}</span> : null}
              {variables.length ? <span>{editor.variables} · {formatNumber(variables.length)}</span> : null}
              {!health && preset !== "worker" ? <span className="text-warning">{t("environment.launch.noHealth")}</span> : null}
            </div>
          ) : null}
          {guide && (!digest || newGroup || newRegistry) ? (
            <p className="text-sm text-muted-foreground">{t("environment.launch.cliOnly")}</p>
          ) : null}
          {invalid && invalid !== draft.error && (digest || invalid !== "digest") ? (
            <p className="text-sm text-warning" role="status">{t(`environment.launch.problem.${invalid}`)}</p>
          ) : null}
        </>
      )}
    </ApplicationPlanForm>
  );
}

function FirstDeployCommands({ plan }: { plan: Extract<ReturnType<typeof firstAppCommands>, { steps: unknown }> }) {
  const { t, formatNumber } = useI18n();
  return (
    <div className="flex min-w-0 flex-col gap-3 rounded-lg border p-4">
      <p className="text-sm font-semibold">{t("environment.launch.review")}</p>
      <ol className="flex min-w-0 flex-col gap-3">
        {plan.steps.map(({ kind, command }, index) => (
          <li key={kind} className="flex min-w-0 flex-col gap-1.5">
            <span className="text-sm">{formatNumber(index + 1)}. {t(`environment.launch.step.${kind}`)}</span>
            {kind === "submit" ? (
              <div className="mb-1 flex min-w-0 flex-col gap-2 border-l-2 border-primary/60 pl-3">
                <span className="text-sm font-medium">{t("environment.launch.approval.title")}</span>
                <p className="text-sm text-muted-foreground">{t(`environment.launch.approval.${plan.approval.action}`)}</p>
                <Command className="justify-between">{plan.approval.command}</Command>
                {plan.approval.action === "sign" ? (
                  <details className="min-w-0 text-sm">
                    <summary className="cursor-pointer font-medium">{t("environment.launch.approval.next")}</summary>
                    <div className="mt-2 flex min-w-0 flex-col gap-2">
                      <p className="text-muted-foreground">{t("environment.launch.approval.trust")}</p>
                      <Command className="justify-between">{plan.approval.trustPreview}</Command>
                      <p className="text-muted-foreground">{t("environment.launch.approval.apply")}</p>
                      <p className="text-muted-foreground">{t("environment.launch.approval.publish")}</p>
                      <Command className="justify-between">{plan.approval.publish}</Command>
                    </div>
                  </details>
                ) : null}
              </div>
            ) : null}
            <Command className="justify-between">{command}</Command>
          </li>
        ))}
      </ol>
      <span className="text-sm">{t("environment.launch.status")}</span>
      <Command className="justify-between">{plan.status}</Command>
    </div>
  );
}
