import { Boxes, ChevronRight, Eye, FolderOpen, Layers3 } from "lucide-react";
import { useState } from "react";
import { assertResponse, validId } from "@/api/changes";
import type { Application, Environment, Project } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import { AsyncContent } from "@/components/AsyncContent";
import { PhaseBadge } from "@/components/PhaseBadge";
import { Section, SectionNote } from "@/components/Section";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useApi } from "@/hooks/useApi";
import { PreviewAccessActions } from "../sc03-app/PreviewAccessActions";
import { CurrentRole, IdLine, Pager, Reload, useKorean, usePager } from "./Shared";

interface ProjectPath { orgId: string; projectId: string }
interface EnvironmentPath extends ProjectPath { environmentId: string }

// The grant is read from this user's current org, never from a URL,
// another page's context or a previous project selection.
export function ReaderPanel({ orgId }: { orgId: string }) {
  const ko = useKorean();
  return <CurrentRole orgId={orgId} role="member">{(org) => {
    const projectId = org.status.readProjectRef;
    if (!validId(projectId)) return null;
    return <div className="grid min-w-0 gap-5">
      <div className="flex min-w-0 flex-wrap items-center gap-2 text-sm">
        <Badge variant="outline"><Eye aria-hidden />{ko ? "읽기 전용" : "Read only"}</Badge>
        <UntrustedText text={org.metadata.name} source="organization" />
        <IdLine label={ko ? "조직 ID" : "Organization ID"} value={orgId} />
      </div>
      <GrantedProject path={{ orgId, projectId }} />
    </div>;
  }}</CurrentRole>;
}

function GrantedProject({ path }: { path: ProjectPath }) {
  const ko = useKorean();
  const { client } = useAppContext();
  const state = useApi(async (signal) => {
    const project = await client.get("/api/v1/organizations/{orgId}/projects/{projectId}", { path, signal });
    assertResponse(project?.kind === "Project" && project.metadata?.org === path.orgId && project.metadata.uid === path.projectId);
    return project;
  }, [client, path.orgId, path.projectId]);
  return <AsyncContent state={state}>{(project) => <>
    <Section icon={FolderOpen} title={ko ? "내 프로젝트" : "My project"}
      description={ko ? "이 프로젝트의 환경과 앱 상태를 확인할 수 있습니다." : "Explore environments and application status in this project."}
      aside={<Reload onClick={state.reload} />}>
      <ResourceSummary item={project} />
    </Section>
    <Environments path={path} />
  </>}</AsyncContent>;
}

function ResourceSummary({ item }: { item: Project | Environment | Application }) {
  const ko = useKorean();
  return <div className="grid min-w-0 gap-2">
    <div className="flex flex-wrap items-center gap-2">
      <UntrustedText text={item.metadata.name} source={item.kind} className="font-semibold" />
      <PhaseBadge phase={item.status.phase} />
      <span className="text-xs text-muted-foreground">{ko ? "세대 " : "Generation "}{item.metadata.generation}</span>
    </div>
    <IdLine label="ID" value={item.metadata.uid} />
    <p className="text-xs text-muted-foreground">
      {ko ? "최종 변경 " : "Updated "}<Time value={item.metadata.updatedAt} />
    </p>
  </div>;
}

function ChooseResource({ item, selected, choose }: {
  item: Environment | Application; selected: boolean; choose: () => void;
}) {
  const ko = useKorean();
  return <li className="flex min-w-0 flex-wrap items-center justify-between gap-3 py-3 first:pt-0">
    <ResourceSummary item={item} />
    <Button type="button" variant={selected ? "secondary" : "outline"} size="sm" aria-pressed={selected}
      aria-label={(item.kind === "Environment" ? (ko ? "환경 열기 " : "Open environment ") : (ko ? "앱 열기 " : "Open application ")) + item.metadata.name}
      onClick={choose}>
      {selected ? (ko ? "선택됨" : "Selected") : (ko ? "열기" : "Open")}<ChevronRight aria-hidden />
    </Button>
  </li>;
}

function Environments({ path }: { path: ProjectPath }) {
  const { client } = useAppContext();
  const ko = useKorean();
  const pager = usePager();
  const [selected, setSelected] = useState("");
  const title = ko ? "환경" : "Environments";
  const state = useApi(async (signal) => {
    const page = await client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments", {
      path, query: pager.query, signal,
    });
    assertResponse(Array.isArray(page?.items) && page.items.every((item) => item.kind === "Environment" &&
      item.metadata.org === path.orgId && item.metadata.project === path.projectId && validId(item.metadata.uid)));
    return page;
  }, [client, path.orgId, path.projectId, pager.cursor]);
  return <AsyncContent state={state}>{(page) => {
    const picked = page.items.find((item) => item.metadata.uid === selected);
    return <>
      <Section title={title} icon={Layers3} aside={<Reload onClick={state.reload} />}>
        {!page.items.length && <SectionNote>{ko ? "환경이 없습니다." : "No environments yet."}</SectionNote>}
        <ul className="divide-y">{page.items.map((item) =>
          <ChooseResource key={item.metadata.uid} item={item} selected={item === picked} choose={() => setSelected(item.metadata.uid)} />)}
        </ul>
        <Pager pager={pager} label={title} next={page.nextPageToken} onMove={() => setSelected("")} />
      </Section>
      {picked && <Applications key={picked.metadata.uid} path={{ ...path, environmentId: picked.metadata.uid }} env={picked} />}
    </>;
  }}</AsyncContent>;
}

function Applications({ path, env }: { path: EnvironmentPath; env: Environment }) {
  const { client } = useAppContext();
  const ko = useKorean();
  const pager = usePager();
  const [selected, setSelected] = useState("");
  const title = ko ? "앱" : "Applications";
  const state = useApi(async (signal) => {
    const page = await client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications", {
      path, query: pager.query, signal,
    });
    assertResponse(Array.isArray(page?.items) && page.items.every((item) => matchesApp(path, item)));
    return page;
  }, [client, path.orgId, path.projectId, path.environmentId, pager.cursor]);
  return <AsyncContent state={state}>{(page) => {
    const picked = page.items.find((item) => item.metadata.uid === selected);
    return <>
      <Section title={title} icon={Boxes} aside={<Reload onClick={state.reload} />}
        description={<UntrustedText text={env.metadata.name} source="environment" />}>
        {!page.items.length && <SectionNote>{ko ? "이 환경에 앱이 없습니다." : "No applications in this environment."}</SectionNote>}
        <ul className="divide-y">{page.items.map((item) =>
          <ChooseResource key={item.metadata.uid} item={item} selected={item === picked} choose={() => setSelected(item.metadata.uid)} />)}
        </ul>
        <Pager pager={pager} label={title} next={page.nextPageToken} onMove={() => setSelected("")} />
      </Section>
      {picked && <ApplicationDetails path={path} appId={picked.metadata.uid} />}
    </>;
  }}</AsyncContent>;
}

function matchesApp(path: EnvironmentPath, item: Application) {
  return item?.kind === "Application" && item.metadata?.org === path.orgId && item.metadata.project === path.projectId &&
    item.metadata.environment === path.environmentId && validId(item.metadata.uid);
}

function ApplicationDetails({ path, appId }: { path: EnvironmentPath; appId: string }) {
  const { client } = useAppContext();
  const ko = useKorean();
  const state = useApi(async (signal) => {
    const item = await client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}", {
      path: { ...path, appId }, signal,
    });
    assertResponse(matchesApp(path, item) && item.metadata.uid === appId);
    return item;
  }, [client, path.orgId, path.projectId, path.environmentId, appId]);
  return <Section title={ko ? "앱 상태" : "Application status"} aside={<Reload onClick={state.reload} />}>
    <AsyncContent state={state}>{(app) => {
      const services = Object.entries(app.spec?.services ?? {});
      const group = app.status.previewGroup;
      const scope = { org: path.orgId, project: path.projectId, env: path.environmentId, app: appId };
      return <div className="grid gap-4">
        <ResourceSummary item={app} />
        <p className="text-sm">{ko ? "관측된 세대 " : "Observed generation "}{app.status.observedGeneration}</p>
        {group?.spec.enabled && group.spec.autoDeploy && group.spec.applicationRef === appId && (
          <div className="flex flex-wrap items-center gap-2 empty:hidden">
            {group.candidates.map((candidate) => <PreviewAccessActions key={candidate.number}
              scope={scope} groupId={group.uid} candidate={candidate} reader />)}
          </div>
        )}
        {!services.length && <SectionNote>{ko ? "선언된 서비스가 없습니다." : "No services declared."}</SectionNote>}
        <ul className="divide-y">{services.map(([name, service]) => {
          const observed = app.status.services?.find((item) => item.name === name);
          return <li key={name} className="grid min-w-0 gap-1 py-3 first:pt-0">
            <div className="flex flex-wrap items-baseline gap-2">
              <UntrustedText text={name} source="service" className="font-medium" />
              <span className="text-xs text-muted-foreground">{service.type} · {service.availability}</span>
            </div>
            {observed ? <div className="flex flex-wrap gap-x-4 gap-y-1 text-sm">
              <span>{ko ? "준비된 복제본 " : "Ready replicas "}{observed.readyReplicas}</span>
              {observed.restarts !== undefined && <span>{ko ? "재시작 " : "Restarts "}{observed.restarts}</span>}
              <Time value={observed.observedAt} className="text-muted-foreground" />
            </div> : <SectionNote>{ko ? "관측 결과가 없습니다." : "No observation yet."}</SectionNote>}
          </li>;
        })}</ul>
      </div>;
    }}</AsyncContent>
  </Section>;
}
