import { useAppContext } from "@/app/AppContext";
import { PartialNote } from "@/components/PartialNote";
import { ProblemCard } from "@/components/ProblemCard";
import { RefreshButton } from "@/components/RefreshButton";
import { Input } from "@/components/ui/input";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { registryPath } from "../sc02-projects/launch";
import { fieldClass, fieldRow } from "./ApplicationPlanForm";
import { useEditorLabels } from "./editorLabels";
import { loadBuildPools, loadSources, type GitFields, type Registry } from "./gitSource";
import { usePlanLabels } from "./planLabels";
import { selectClass } from "./ResultList";

export function useGitChoices(orgId: string, enabled: boolean) {
  const { client } = useAppContext();
  const sources = useApi(async (signal) => enabled ? loadSources(client, orgId, signal) : undefined, [client, orgId, enabled]);
  const pools = useApi(async (signal) => enabled ? loadBuildPools(client, orgId, signal) : undefined, [client, orgId, enabled]);
  const items = sources.status === "ready" ? sources.data?.items ?? [] : [];
  return { sources, pools, items };
}

interface Props {
  choices: ReturnType<typeof useGitChoices>;
  registries: readonly Registry[];
  fields: GitFields;
  change: (patch: Partial<GitFields>) => void;
}

export function GitSourceFields({ choices, registries, fields, change }: Props) {
  const { t } = useI18n();
  const copy = usePlanLabels();
  const labels = useEditorLabels();
  const { sources, pools, items } = choices;
  const selected = items.find((row) => row.uid === fields.source);
  const available = pools.status === "ready" ? pools.data?.items ?? [] : [];
  const output = registries.find((row) => row.uid === fields.registry);
  return (
    <fieldset className="flex min-w-0 flex-col gap-3 rounded-lg border bg-muted/20 p-3">
      <legend className="px-1 text-sm font-medium">{labels.git}</legend>
      {sources.status === "loading" ? <p role="status" className="text-sm">{t("app.loading")}</p>
        : sources.status === "error" ? <ProblemCard error={sources.error} onRetry={sources.reload} headingLevel={3} />
        : !items.length || !sources.data?.complete ? (
          <div className="flex flex-wrap items-center gap-2">
            <PartialNote>{items.length ? t("environment.launch.partial") : labels.noConnections}</PartialNote>
            <RefreshButton onClick={sources.reload} />
          </div>
        ) : null}
      <div className={fieldRow}>
        <label className={fieldClass}>{labels.connection}
          <select className={selectClass} value={selected?.uid ?? ""} disabled={!items.length} onChange={(e) => {
            const source = e.currentTarget.value;
            change({ source, ...(source !== fields.source ? { repository: "" } : {}) });
          }}>
            <option value="">{t("planBox.choose")}</option>
            {items.map((row) => (
              <option key={row.uid} value={row.uid}>{row.name} · {row.repositoryId} · {row.approvedBranch.text}</option>
            ))}
          </select>
        </label>
        <label className={fieldClass}>{labels.repository}
          <Input value={fields.repository} placeholder="owner/repository" spellCheck={false}
            onChange={(e) => change({ repository: e.currentTarget.value })} />
        </label>
      </div>
      {selected ? (
        <div className="flex flex-wrap items-center gap-2 text-sm [overflow-wrap:anywhere]">
          {labels.branch}<code>{selected.approvedBranch.text}</code>
          <code className="text-xs text-muted-foreground">{selected.uid}</code>
        </div>
      ) : null}
      <p className="text-xs text-muted-foreground">{labels.claimHint}</p>
      <label className={fieldClass}>{labels.output}
        <select className={selectClass} value={output?.uid ?? ""} disabled={!registries.length}
          onChange={(e) => change({ registry: e.currentTarget.value })}>
          <option value="">{t("planBox.choose")}</option>
          {registries.map((r) => <option key={r.uid} value={r.uid}>{r.name} · {registryPath(r)} · {r.uid}</option>)}
        </select>
      </label>
      <p className="text-xs text-muted-foreground">{labels.push}</p>
      <div className="grid min-w-0 gap-3 md:grid-cols-3">
        <label className={fieldClass}>{labels.context}
          <Input value={fields.context} placeholder="." spellCheck={false} onChange={(e) => change({ context: e.currentTarget.value })} />
        </label>
        <label className={fieldClass}>{labels.dockerfile}
          <Input value={fields.dockerfile} placeholder="Dockerfile" spellCheck={false}
            onChange={(e) => change({ dockerfile: e.currentTarget.value })} />
        </label>
        <label className={fieldClass}>{labels.target}
          <Input value={fields.target} placeholder="production" spellCheck={false}
            onChange={(e) => change({ target: e.currentTarget.value })} />
        </label>
      </div>
      <p className="text-xs text-muted-foreground">{labels.paths}</p>
      <div className="min-w-0 space-y-1 border-t pt-2 text-xs text-muted-foreground">
        <p className="font-medium text-foreground">{labels.pools}</p>
        <p>{labels.poolHint}</p>
        {pools.status === "loading" ? null : !available.length ? (
          <div className="flex flex-wrap items-center gap-2">
            <PartialNote>{pools.status === "error" ? copy.poolsUnavailable : labels.poolEmpty}</PartialNote>
            <RefreshButton onClick={pools.reload} />
          </div>
        ) : (
          <ul className="max-h-32 space-y-1 overflow-auto [overflow-wrap:anywhere]">
            {available.map(({ metadata, spec }) => (
              <li key={metadata.uid}>{metadata.name} · {spec.architecture} · {labels.builders(spec.serverRefs.length, spec.maxConcurrent)}</li>
            ))}
          </ul>
        )}
        {pools.status === "ready" && pools.data && !pools.data.complete ? <PartialNote>{copy.partialPools}</PartialNote> : null}
      </div>
    </fieldset>
  );
}
