import { Plus } from "lucide-react";
import { useId, useLayoutEffect, useRef, type ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useI18n } from "@/i18n/I18nProvider";
import { fieldClass, fieldRow, PlanWarning } from "./ApplicationPlanForm";
import { useEditorLabels } from "./editorLabels";
import { usePlanLabels } from "./planLabels";
import {
  editableKeys, editableLimits, singlePort, supportedProbe, type Service, type ServiceSettings, type Variable,
} from "./serviceSettings";

interface Props {
  service: Service;
  values: ServiceSettings;
  change: (fields: Partial<ServiceSettings>) => void;
  docker: boolean;
  replicas?: ReactNode;
  hostname?: ReactNode;
}

const help = "text-xs text-muted-foreground";

export function ServiceFields({ service, values, change, docker, replicas, hostname }: Props) {
  const { t } = useI18n();
  const labels = useEditorLabels();
  const copy = usePlanLabels();
  const backend = singlePort(service);
  const http = backend?.protocol === "http" && supportedProbe(service);
  const { port, health, interval, timeout, cpu, memory, variables } = values;
  const limitsHint = useId();
  return (
    <>
      <div className={fieldRow}>
        {backend ? (
          <label className={fieldClass}>{backend.protocol === "tcp" ? labels.tcpPort : t("environment.launch.port")}
            <Input type="number" min={1} max={65535} inputMode="numeric" value={port}
              onChange={(e) => change({ port: e.currentTarget.value })} />
          </label>
        ) : <p className={help}>{labels.noPort}</p>}
        {replicas}
        {http ? (
          <label className={fieldClass}>{t("environment.launch.health")}
            <Input value={health} placeholder="/healthz" maxLength={1024} spellCheck={false}
              onChange={(e) => change({ health: e.currentTarget.value })} />
          </label>
        ) : null}
        {hostname}
        {http && health ? (
          <>
            <label className={fieldClass}>{labels.interval}
              <Input type="number" min={1} max={300} inputMode="numeric" value={interval}
                onChange={(e) => change({ interval: e.currentTarget.value })} />
            </label>
            <label className={fieldClass}>{labels.timeout}
              <Input type="number" min={1} max={60} inputMode="numeric" value={timeout}
                onChange={(e) => change({ timeout: e.currentTarget.value })} />
            </label>
          </>
        ) : null}
      </div>
      {http && service.probes?.readiness && !health ? <PlanWarning>{copy.removeProbe}</PlanWarning> : null}
      {!docker ? <p className={help}>{labels.dockerOnly}</p> : (
        <>
          {editableLimits(service) ? (
            <fieldset className="min-w-0 space-y-2">
              <legend className="text-sm font-medium">{labels.limits}</legend>
              <div className={fieldRow}>
                <label className={fieldClass}>{labels.cpu}
                  <Input value={cpu} placeholder="500m" spellCheck={false} aria-describedby={limitsHint}
                    onChange={(e) => change({ cpu: e.currentTarget.value })} />
                </label>
                <label className={fieldClass}>{labels.memory}
                  <Input value={memory} placeholder="256Mi" spellCheck={false} aria-describedby={limitsHint}
                    onChange={(e) => change({ memory: e.currentTarget.value })} />
                </label>
              </div>
              <p id={limitsHint} className={help}>{labels.limitHint}</p>
            </fieldset>
          ) : <p className={help}>{labels.keepLimits}</p>}
          <Variables service={service} edits={variables} onChange={(next) => change({ variables: next })} />
        </>
      )}
    </>
  );
}

function Variables({ service, edits, onChange }: {
  service: Service; edits: readonly Variable[]; onChange: (edits: Variable[]) => void;
}) {
  const labels = useEditorLabels();
  const hint = useId();
  const keys = editableKeys(service);
  const add = useRef<HTMLButtonElement>(null);
  const focus = useRef<number | undefined>(undefined);
  const rows = useRef(new Map<number, HTMLElement>());
  useLayoutEffect(() => {
    if (focus.current !== undefined) rows.current.get(focus.current)?.focus();
    focus.current = undefined;
  }, [edits]);
  function create(kind: Variable["kind"], key = "") {
    const id = Math.max(0, ...edits.map((v) => v.id)) + 1;
    focus.current = id;
    onChange([...edits, { kind, key, id, value: "" }]);
  }
  function undo(id: number) {
    onChange(edits.filter((row) => row.id !== id));
    add.current?.focus();
  }
  function rowInput(row: Variable) {
    const { id, key, kind, value, empty } = row;
    const capture = (node: HTMLElement | null) => {
      if (node) rows.current.set(id, node);
      else rows.current.delete(id);
    };
    const update = (changes: Partial<Variable>) => onChange(edits.map((e) => e.id === id ? { ...e, ...changes } : e));
    return (
      <div key={id} role="group" aria-label={kind === "add" ? labels.variables + " · " + id : key}
        className="flex min-w-0 flex-wrap items-center gap-2 rounded-md border p-2">
        {kind === "add" ? (
          <label className={fieldClass + " flex-1 basis-36"}>{labels.variableKey}
            <Input ref={capture} className="font-mono" value={key} placeholder="LOG_LEVEL"
              spellCheck={false} onChange={(e) => update({ key: e.currentTarget.value })} />
          </label>
        ) : <code className="min-w-0 flex-1 basis-36 text-sm [overflow-wrap:anywhere]">{key}</code>}
        {kind === "remove" ? <span className="text-sm text-warning">{labels.removing}</span> : (
          <div className="min-w-0 flex-1 basis-48 space-y-1">
            <label className={fieldClass}>{labels.variableValue}
              <Input ref={kind === "set" ? capture : undefined}
                value={value} disabled={!!empty} aria-describedby={hint} spellCheck={false} autoComplete="off"
                onChange={(e) => update({ value: e.currentTarget.value })} />
            </label>
            <label className="flex items-center gap-2 text-xs">
              <input type="checkbox" checked={!!empty} onChange={(e) => update({ empty: e.currentTarget.checked, value: "" })} />
              {labels.emptyValue}
            </label>
          </div>
        )}
        <Button type="button" ref={kind === "remove" ? capture : undefined} size="sm" variant="outline" onClick={() => undo(id)}>
          {kind === "add" ? labels.remove : labels.undo}
        </Button>
      </div>
    );
  }
  return (
    <fieldset className="min-w-0 space-y-2">
      <legend className="text-sm font-medium">{labels.variables}</legend>
      <p id={hint} className={help}>{labels.variableHint}</p>
      {keys.map((key) => {
        const edit = edits.find((row) => row.kind !== "add" && row.key === key);
        return edit ? rowInput(edit) : (
          <div key={key} className="flex min-w-0 flex-wrap items-center gap-2">
            <code className="min-w-0 flex-1 text-sm [overflow-wrap:anywhere]">{key}</code>
            <Button type="button" size="sm" variant="outline" aria-label={key + " · " + labels.replace}
              onClick={() => create("set", key)}>{labels.replace}</Button>
            <Button type="button" size="sm" variant="outline" aria-label={key + " · " + labels.remove}
              onClick={() => create("remove", key)}>{labels.remove}</Button>
          </div>
        );
      })}
      {edits.filter((row) => row.kind === "add").map(rowInput)}
      <Button ref={add} type="button" size="sm" variant="outline" onClick={() => create("add")}>
        <Plus aria-hidden />{labels.variableAdd}
      </Button>
    </fieldset>
  );
}
