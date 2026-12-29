import { Boxes, GitBranch, Hammer, Pencil } from "lucide-react";
import { useState } from "react";
import { validId } from "@/api/changes";
import { collectPages } from "@/api/paging";
import type { Schemas } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import { CheckField, SelectField, TextField } from "@/components/ActionFields";
import { AsyncContent } from "@/components/AsyncContent";
import { Code } from "@/components/Values";
import { CredentialFields } from "@/components/CredentialFields";
import { Ident } from "@/components/Ident";
import { NameField, PlanDialog } from "@/components/PlanDialog";
import { RefreshButton } from "@/components/RefreshButton";
import { TextLink } from "@/components/TextLink";
import { UntrustedText } from "@/components/UntrustedText";
import { Button } from "@/components/ui/button";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { isRepository, isResourceName } from "@/lib/cli";
import { validDestination } from "@/lib/destination";

type Registry = Schemas["RegistrySummary"];
type Source = Schemas["GitHubSourceSummary"];
type Pool = Schemas["BuildPool"];
type Tab = "registry" | "github" | "build";
const validGeneration = (n?: number) => Boolean(n && Number.isSafeInteger(n) && n > 0);

function validBranch(raw: string) {
  const name = raw.replace(/^refs\/heads\//, "");
  return name.length <= 244 && !name.startsWith("-") && !name.includes("..") && !name.endsWith(".") &&
    name.split("/").every((s) => /^[A-Za-z0-9_.-]+$/.test(s) && !s.startsWith(".") && !s.endsWith(".lock"));
}

export function GitHubPlan({ orgId, source }: { orgId: string; source?: Source }) {
  const ko = useI18n().locale === "ko";
  if (source && (!validGeneration(source.generation) || !validId(source.uid) || source.approvedBranch.truncated)) return null;
  const title = source ? (ko ? "GitHub 연동 편집" : "Edit GitHub connection") : (ko ? "GitHub 연결" : "Connect GitHub");
  return (
    <PlanDialog title={title} icon={source ? Pencil : GitBranch} primary={!source}
      target={source ? source.uid + ":" + source.generation : orgId}
      description={ko ? "GitHub 앱과 설치 ID, 저장소 번호를 확인합니다. 선택한 브랜치와 조직 시크릿 버전이 계획에 고정됩니다." :
        "Check the GitHub App, installation and repository IDs. The approved branch and organization secret versions are pinned in the plan."}
      validate={(input) => validBranch(input.get("branch")) ? undefined : (ko ? "허용할 브랜치 이름을 확인합니다." : "Check the approved branch name.")}
      create={(client, input, options) => client.post("/api/v1/organizations/{orgId}/sources/github/plan", {
        path: { orgId }, body: {
          name: source?.name ?? input.get("name"), baseGeneration: source?.generation ?? 0,
          appId: input.get("app"), installationId: input.get("installation"), repositoryId: input.get("repository"),
          approvedBranch: input.get("branch"), privateKeyRef: input.get("privateKey"), webhookSecretRef: input.get("webhook"),
        }, ...options,
      })}>
      <NameField readOnly={Boolean(source)} defaultValue={source?.name} placeholder="storefront" />
      <div className="grid min-w-0 gap-3 sm:grid-cols-2">
        <TextField name="app" label={ko ? "GitHub 앱 ID" : "GitHub App ID"} required inputMode="numeric" pattern="[0-9]{1,20}" maxLength={20} />
        <TextField name="installation" label={ko ? "설치 ID" : "Installation ID"} required inputMode="numeric" pattern="[0-9]{1,20}" maxLength={20} />
      </div>
      <TextField name="repository" label={ko ? "저장소 ID" : "Repository ID"} required inputMode="numeric" pattern="[0-9]{1,20}"
        maxLength={20} defaultValue={source?.repositoryId} />
      <TextField name="branch" label={ko ? "허용 브랜치" : "Approved branch"} required spellCheck={false}
        defaultValue={source?.approvedBranch.text ?? "main"} maxLength={255} />
      <CredentialFields orgId={orgId} fields={[
        { name: "privateKey", label: ko ? "GitHub 앱 개인 키" : "App private key", purpose: "source-key" },
        { name: "webhook", label: ko ? "웹훅 시크릿" : "Webhook secret", purpose: "webhook" },
      ]} />
    </PlanDialog>
  );
}

export function RegistryPlan({ orgId, registry }: { orgId: string; registry?: Registry }) {
  const ko = useI18n().locale === "ko";
  if (registry && (!validGeneration(registry.generation) || !validId(registry.uid))) return null;
  return (
    <PlanDialog title={registry ? (ko ? "레지스트리 편집" : "Edit registry") : (ko ? "레지스트리 연결" : "Connect registry")}
      icon={registry ? Pencil : Boxes} primary={!registry} target={registry ? registry.uid + ":" + registry.generation : orgId}
      description={ko ? "이미지를 주고받을 저장소 한 곳을 승인합니다. 기존 인증 정보는 다시 선택하며 ‘없음’을 선택하면 연결이 제거됩니다." :
        "Approve one image repository. Re-select existing credentials. Choosing no credential removes that binding."}
      validate={(input) => {
        const origin = input.get("origin");
        if (!validDestination(origin, true) || !isRepository(origin.slice(8) + "/" + input.get("repository"))) {
          return ko ? "HTTPS 주소에는 호스트만 입력하고 저장소 경로는 태그 없이 따로 입력합니다." :
            "Use an HTTPS origin without a path. Enter the repository separately without a tag.";
        }
        return undefined;
      }}
      create={(client, input, options) => client.post("/api/v1/organizations/{orgId}/registries/plan", {
        path: { orgId }, body: {
          name: registry?.name ?? input.get("name"), origin: input.get("origin"), repository: input.get("repository"),
          baseGeneration: registry?.generation ?? 0, pullCredentialRef: input.get("pull") || undefined, pushCredentialRef: input.get("push") || undefined,
        }, ...options,
      })}>
      <NameField readOnly={Boolean(registry)} defaultValue={registry?.name} placeholder="store-api" />
      <TextField label={ko ? "레지스트리 주소" : "Registry origin"} name="origin" type="url" maxLength={2048}
        required defaultValue={registry?.origin} placeholder="https://ghcr.io" spellCheck={false} />
      <TextField label={ko ? "저장소 경로" : "Repository path"} name="repository" required maxLength={256}
        defaultValue={registry?.repository} placeholder="team/api" spellCheck={false} />
      <CredentialFields orgId={orgId} editing={Boolean(registry)} fields={[
        { name: "pull", label: ko ? "다운로드 인증 정보" : "Pull credential", purpose: "registry-pull", optional: true },
        { name: "push", label: ko ? "업로드 인증 정보" : "Push credential", purpose: "registry-push", optional: true },
      ]} />
    </PlanDialog>
  );
}

function BuilderSelection({ orgId, pool }: { orgId: string; pool?: Pool }) {
  const { client } = useAppContext();
  const ko = useI18n().locale === "ko";
  const servers = useApi((signal) => collectPages((pageToken) => client.get("/api/v1/organizations/{orgId}/servers", {
    path: { orgId }, query: { pageSize: 100, pageToken }, signal,
  })), [orgId, client]);
  return (
    <AsyncContent state={servers}>{(list) => {
      const choices = list.items.filter((server) => server.kind === "Server" && server.metadata.org === orgId &&
        validId(server.metadata.uid) && server.status.phase !== "Decommissioned" && server.spec.roles.length === 1 &&
        server.spec.roles[0] === "builder" && !server.status.conditions.some((c) => c.type === "IsolationDegraded" && c.status === "True"));
      const hidden = pool?.spec.serverRefs.filter((id) => !choices.some((server) => server.metadata.uid === id)) ?? [];
      return (
        <fieldset className="grid min-w-0 gap-2">
          <legend className="mb-2 text-sm font-medium">{ko ? "빌드 전용 서버" : "Dedicated builders"}</legend>
          {choices.map(({ metadata, status }) => (
            <CheckField key={metadata.uid} name="builder" value={metadata.uid} defaultChecked={pool?.spec.serverRefs.includes(metadata.uid)}
              label={metadata.name + " · " + status.phase + " · " + metadata.uid.slice(-8)} />
          ))}
          {choices.length ? null : <p className="text-sm">{ko ? "builder 역할만 가진 서버를 먼저 추가합니다." : "First add a server with the builder role only."}</p>}
          {hidden.length > 0 || !list.complete ? (
            <CheckField name="partial" required label={ko ?
              "목록에 없는 기존 멤버가 제거될 수 있습니다. 표시된 선택으로 교체합니다." :
              "Unlisted members may be removed. Replace membership with this selection."} />
          ) : null}
        </fieldset>
      );
    }}</AsyncContent>
  );
}

export function BuildPoolPlan({ orgId, pool }: { orgId: string; pool?: Pool }) {
  const ko = useI18n().locale === "ko";
  if (pool && (pool.metadata.org !== orgId || !validId(pool.metadata.uid) || !validGeneration(pool.metadata.generation))) return null;
  return (
    <PlanDialog title={pool ? (ko ? "빌드 풀 편집" : "Edit build pool") : (ko ? "빌드 풀 추가" : "New build pool")}
      icon={pool ? Pencil : Hammer} primary={!pool} target={pool ? pool.metadata.uid + ":" + pool.metadata.generation : orgId}
      description={ko ? "같은 아키텍처의 빌드 전용 서버를 선택합니다. 기존 풀을 편집하면 멤버 목록 전체를 교체합니다." :
        "Select dedicated builders of one architecture. Editing a pool replaces its membership."}
      validate={(input) => {
        const refs = input.all("builder");
        if (!refs.length || refs.length > 32 || new Set(refs).size !== refs.length) {
          return ko ? "빌드 전용 서버를 1~32개 선택합니다." : "Select 1–32 distinct builders.";
        }
        return undefined;
      }}
      create={(client, input, options) => client.post("/api/v1/organizations/{orgId}/build-pools/plan", {
        path: { orgId }, body: {
          name: pool?.metadata.name ?? input.get("name"), baseGeneration: pool?.metadata.generation ?? 0,
          spec: { serverRefs: input.all("builder"), architecture: input.get("architecture") === "arm64" ? "arm64" : "amd64",
            maxConcurrent: input.number("limit") },
        }, ...options,
      })}>
      <NameField readOnly={Boolean(pool)} defaultValue={pool?.metadata.name} placeholder="build-linux" />
      <SelectField name="architecture" label={ko ? "아키텍처" : "Architecture"} defaultValue={pool?.spec.architecture ?? "amd64"}>
        <option value="amd64">amd64</option>
        <option value="arm64">arm64</option>
      </SelectField>
      <TextField type="number" name="limit" label={ko ? "최대 동시 빌드 수" : "Concurrent build limit"} min={1} max={32}
        required defaultValue={pool?.spec.maxConcurrent ?? 1} />
      <BuilderSelection orgId={orgId} pool={pool} />
    </PlanDialog>
  );
}

function ConnectionList({ orgId, tab }: { orgId: string; tab: Tab }) {
  const { client } = useAppContext();
  const ko = useI18n().locale === "ko";
  const data = useApi(async (signal) => {
    const query = (pageToken?: string) => ({ path: { orgId }, query: { pageSize: 100, pageToken }, signal });
    if (tab === "registry") {
      const page = await collectPages((token) => client.get("/api/v1/organizations/{orgId}/registries", query(token)));
      return { complete: page.complete, rows: page.items.map((entry) => ({
        uid: entry.uid, name: entry.name, detail: entry.origin + "/" + entry.repository,
        edit: <RegistryPlan orgId={orgId} registry={entry} />,
      })) };
    }
    if (tab === "github") {
      const page = await collectPages((token) => client.get("/api/v1/organizations/{orgId}/sources", query(token)));
      return { complete: page.complete, rows: page.items.map((entry) => ({
        uid: entry.uid, name: entry.name,
        detail: [entry.repositoryId, entry.approvedBranch.text, entry.webhookPath].filter(Boolean).join(" · "),
        edit: <GitHubPlan orgId={orgId} source={entry} />,
      })) };
    }
    const page = await collectPages((token) => client.get("/api/v1/organizations/{orgId}/build-pools", query(token)));
    return { complete: page.complete, rows: page.items.filter((pool) => pool.kind === "BuildPool" && pool.metadata.org === orgId)
      .map((entry) => ({
        uid: entry.metadata.uid, name: entry.metadata.name,
        detail: [entry.spec.architecture, (ko ? "서버 수 " : "Builders ") + entry.spec.serverRefs.length,
          (ko ? "동시 실행 " : "Concurrent ") + entry.spec.maxConcurrent].join(" · "),
        edit: <BuildPoolPlan orgId={orgId} pool={entry} />,
      })) };
  }, [client, orgId, tab, ko]);
  return (
    <div className="grid min-w-0 gap-3">
      <div className="flex flex-wrap gap-2">
        {tab === "registry" ? <RegistryPlan orgId={orgId} /> : tab === "github" ? <GitHubPlan orgId={orgId} /> : <BuildPoolPlan orgId={orgId} />}
        <RefreshButton onClick={data.reload} />
      </div>
      <AsyncContent state={data}>{({ rows, complete }) => (
        <>
          {!complete ? <p className="text-sm text-warning">{ko ? "일부 항목만 표시합니다." : "Partial list."}</p> : null}
          {!rows.length ? <p className="text-sm text-muted-foreground">{ko ? "아직 등록된 항목이 없습니다." : "No entries yet."}</p> : null}
          {rows.filter((row) => validId(row.uid) && isResourceName(row.name)).map((row) => (
            <div key={row.uid} className="flex min-w-0 flex-wrap items-center justify-between gap-3 border-t pt-3">
              <div className="grid min-w-0 gap-1 text-sm">
                <span className="flex flex-wrap items-center gap-2"><UntrustedText text={row.name} source={tab} className="font-medium" />
                  <Ident value={row.uid} /></span>
                <Code><UntrustedText text={row.detail} source={tab} mono /></Code>
              </div>
              {row.edit}
            </div>
          ))}
        </>
      )}</AsyncContent>
    </div>
  );
}

export function BuildConnections({ orgId }: { orgId: string }) {
  const ko = useI18n().locale === "ko";
  const [open, setOpen] = useState(false);
  const [tab, setTab] = useState<Tab>("registry");
  return (
    <details className="min-w-0 rounded-xl border bg-card" onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary className="cursor-pointer p-4 text-sm font-medium">
        {ko ? "이미지와 소스 연결 · OCI, GitHub, 빌드 풀" : "Images and sources · OCI, GitHub and build pools"}
      </summary>
      {open ? (
        <div className="grid min-w-0 gap-4 border-t p-4">
          <div className="flex flex-wrap items-center gap-2">
            {(["registry", "github", "build"] as const).map((id) => (
              <Button key={id} type="button" size="sm" aria-pressed={tab === id} variant={tab === id ? "secondary" : "ghost"} onClick={() => setTab(id)}>
                {id === "registry" ? (ko ? "OCI 레지스트리" : "OCI registries") : id === "github" ? "GitHub" : (ko ? "빌드 풀" : "Build pools")}
              </Button>
            ))}
            <TextLink to={{ name: "secrets", params: { org: orgId } }}>{ko ? "시크릿 관리" : "Manage secrets"}</TextLink>
          </div>
          <ConnectionList key={tab} tab={tab} orgId={orgId} />
        </div>
      ) : null}
    </details>
  );
}
