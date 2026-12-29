import { Fragment, useState, type ReactNode } from "react";
import { RefreshCw } from "lucide-react";
import { validId } from "@/api/changes";
import type { ApiClient } from "@/api/client";
import { collectPages } from "@/api/paging";
import type { Application, Page } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import { SelectField } from "@/components/ActionFields";
import { Button } from "@/components/ui/button";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";

type Named = { metadata: { uid: string; name: string } };
type Load<T> = (client: ApiClient, pageToken: string | undefined, signal: AbortSignal) => Promise<Page<T>>;

type ResourceProps<T extends Named> = {
  name: string;
  label: string;
  scope: string;
  load: Load<T>;
  accepts: (item: T) => boolean;
  /** The second argument contains the same eligible page set as the selector. */
  children?: (item: T, choices: readonly T[]) => ReactNode;
  optional?: boolean;
  initial?: string;
  describe?: (item: T) => string;
};

/** Load on dialog open. A changed parent discards every downstream selection. */
export function ResourceField<T extends Named>(props: ResourceProps<T>) {
  return <Picker key={props.scope} {...props} />;
}

function Picker<T extends Named>({ scope, name, label, load, accepts, optional, initial, children, describe }: ResourceProps<T>) {
  const { client } = useAppContext();
  const ko = useI18n().locale === "ko";
  const [selected, setSelected] = useState(initial ?? "");
  const result = useApi((signal) => collectPages((token) => load(client, token, signal)), [client, scope]);
  const items = result.status === "ready" ? result.data.items.filter((item) => validId(item.metadata.uid) && accepts(item)) : [];
  const current = items.find((item) => item.metadata.uid === selected);
  const hint = result.status === "error" ? (
    <Button type="button" size="sm" variant="outline" onClick={result.reload}>
      <RefreshCw aria-hidden />{ko ? "목록 다시 불러오기" : "Reload choices"}
    </Button>
  ) : result.status === "ready" && !result.data.complete
    ? (ko ? "목록의 일부만 불러왔습니다." : "Only part of the list could be loaded.") : undefined;
  const placeholder = result.status === "loading" ? (ko ? "불러오는 중…" : "Loading…")
    : result.status === "error" ? (ko ? "조회 실패" : "Could not load")
    : items.length === 0 ? (ko ? "선택 가능한 항목이 없습니다" : "No eligible items")
    : optional ? (ko ? "선택 안 함" : "None") : (ko ? "선택하세요" : "Select an item");
  return (
    <>
      <SelectField name={name} label={label} required={!optional} hint={hint} value={current?.metadata.uid ?? ""}
        onChange={(event) => setSelected(event.target.value)}>
        <option value="">{placeholder}</option>
        {items.map((item) => (
          <option key={item.metadata.uid} value={item.metadata.uid} dir="auto">
            {describe ? describe(item) : item.metadata.name} · {item.metadata.uid.slice(-8)}
          </option>
        ))}
      </SelectField>
      {current && children ? <Fragment key={current.metadata.uid}>{children(current, items)}</Fragment> : null}
    </>
  );
}

export type EnvPath = { orgId: string; projectId: string; environmentId: string };
type Scope = { orgId: string; projectId?: string; environmentId?: string };

export function ProjectField({ orgId, children }: { orgId: string; children?: (projectId: string) => ReactNode }) {
  const ko = useI18n().locale === "ko";
  return (
    <ResourceField name="project" label={ko ? "프로젝트" : "Project"} scope={orgId}
      load={(client, pageToken, signal) => client.get("/api/v1/organizations/{orgId}/projects",
        { path: { orgId }, query: { pageSize: 100, pageToken }, signal })}
      accepts={(p) => p.kind === "Project" && p.metadata.org === orgId && p.status.phase !== "Decommissioned"}>
      {children ? (project) => children(project.metadata.uid) : undefined}
    </ResourceField>
  );
}

export function EnvironmentFields({ orgId, projectId, environmentId, children }: Scope & { children?: (path: EnvPath) => ReactNode }) {
  const ko = useI18n().locale === "ko";
  if (!projectId) return (
    <ProjectField orgId={orgId}>{(id) =>
      <EnvironmentFields orgId={orgId} projectId={id}>{children}</EnvironmentFields>}
    </ProjectField>
  );
  if (environmentId) return <>{children?.({ orgId, projectId, environmentId })}</>;
  return (
    <ResourceField name="environment" label={ko ? "환경" : "Environment"} scope={orgId + projectId}
      load={(client, pageToken, signal) => client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments",
        { path: { orgId, projectId }, query: { pageSize: 100, pageToken }, signal })}
      accepts={(e) => e.kind === "Environment" && e.metadata.org === orgId &&
        e.metadata.project === projectId && e.status.phase !== "Decommissioned"}>
      {children ? (env) => children({ orgId, projectId, environmentId: env.metadata.uid }) : undefined}
    </ResourceField>
  );
}

export function ApplicationFields({ children, accepts, ...scope }: Scope & {
  accepts?: (app: Application) => boolean;
  children: (app: Application) => ReactNode;
}) {
  const ko = useI18n().locale === "ko";
  return (
    <EnvironmentFields {...scope}>{(path) => (
      <ResourceField name="application" label={ko ? "앱" : "Application"} scope={path.orgId + path.projectId + path.environmentId}
        load={(client, pageToken, signal) => client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications",
          { path, query: { pageSize: 100, pageToken }, signal })}
        accepts={(app) => app.kind === "Application" && app.metadata.org === path.orgId &&
          app.metadata.project === path.projectId && app.metadata.environment === path.environmentId &&
          (!accepts || accepts(app))}>
        {children}
      </ResourceField>
    )}</EnvironmentFields>
  );
}
