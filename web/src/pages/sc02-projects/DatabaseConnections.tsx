import { Cable, Unplug } from "lucide-react";
import { assertResponse } from "@/api/changes";
import type { Application } from "@/api/types";
import { SelectField, TextField } from "@/components/ActionFields";
import { CopyButton } from "@/components/CopyButton";
import { PlanDialog } from "@/components/PlanDialog";
import type { EnvPath } from "@/components/ResourceFields";
import { TextLink } from "@/components/TextLink";
import { useI18n } from "@/i18n/I18nProvider";
import { canAttach, currentLink, prepareConnection, validDatabase } from "./databaseLink";
import { databaseProfile, type Database } from "./dataService";

type Scope = { path: EnvPath };
type Link = NonNullable<ReturnType<typeof currentLink>>;

function RedeployHint() {
  const ko = useI18n().locale === "ko";
  return <p>{ko ? "계획 적용 후 연결 앱의 아티팩트를 다시 등록하고 새 리비전을 배포하세요. 실행 중인 앱의 연결은 재배포 시 바뀝니다." :
    "After applying the plan, submit the client artifact again and deploy the new revision. The running connection changes on redeploy."}</p>;
}

type ConnectProps = Scope & { db: Database; apps: readonly Application[] };

// Filter all applications only for the database whose dialog is open.
function ClientChoice({ path, db, apps }: ConnectProps) {
  const ko = useI18n().locale === "ko";
  const choices = apps.filter((app) => canAttach(path, app, db));
  return (
    <SelectField label={ko ? "데이터베이스를 사용할 앱" : "Client application"} name="client" required defaultValue="" hint={choices.length ? undefined : (ko ?
      "같은 Docker 그룹의 단일 서비스 앱이 필요합니다. 복제본 한 개와 파일형 시크릿만 지원하며, 볼륨과 기존 PG 변수가 없어야 합니다." :
      "Choose a single-service app in the same Docker group with one replica, file secrets only, no volumes and no PG variables.")}>
      <option value="">{ko ? "앱 선택" : "Select an app"}</option>
      {choices.map(({ metadata }) => <option key={metadata.uid} value={metadata.uid}>{metadata.name} · {metadata.uid.slice(-8)}</option>)}
    </SelectField>
  );
}

function Attach({ path, db, apps }: ConnectProps) {
  const ko = useI18n().locale === "ko";
  return (
    <PlanDialog title={ko ? "앱 연결" : "Connect app"} icon={Cable} target={db.app.metadata.uid + ":" + db.app.metadata.generation}
      description={<div className="grid gap-2">
        <p>{db.app.metadata.name} · {ko ? "DB와 같은 서버에 앱을 고정하고 전용 네트워크와 비밀번호 파일을 공유합니다. 한 앱만 연결할 수 있습니다." :
          "Pin the app to the database server and share the private network and password file. Only one client may connect."}</p>
        <RedeployHint />
      </div>}
      validate={(input) => validDatabase(input.get("database")) ? undefined :
        (ko ? "기존 논리 DB 이름을 확인하세요. 템플릿과 복원용 이름은 제외됩니다." :
          "Use an existing database name. Template and restore names are reserved.")}
      create={async (client, input, options) => {
        const app = apps.find((item) => item.metadata.uid === input.get("client"));
        assertResponse(app !== undefined && canAttach(path, app, db));
        const body = await prepareConnection(client, path, app, db.app.metadata.uid, options.signal,
          { db, database: input.get("database") });
        options.signal.throwIfAborted();
        return client.post("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/spec/plan",
          { path, body, ...options });
      }}>
      <ClientChoice path={path} db={db} apps={apps} />
      <TextField label={ko ? "기존 논리 DB 이름" : "Existing database"} name="database" required
        pattern="[a-z][a-z0-9_]{0,62}" maxLength={63} defaultValue="postgres" autoCapitalize="none" spellCheck={false} />
    </PlanDialog>
  );
}

function Detach({ path, link }: Scope & { link: Link }) {
  const ko = useI18n().locale === "ko";
  return (
    <PlanDialog title={ko ? "앱 연결 해제" : "Disconnect app"} icon={Unplug} destructive
      target={link.app.metadata.uid + ":" + link.app.metadata.generation}
      description={<div className="grid gap-2">
        <p>{link.app.metadata.name} · {ko ? "앱에서 전용망 설정과 비밀번호 파일 참조를 제거합니다. 서버 고정과 DB 데이터는 유지됩니다." :
          "Remove the private network settings and password file reference from this client. The server pin and database contents are preserved."}</p>
        <RedeployHint />
      </div>}
      create={async (client, _, options) => {
        const body = await prepareConnection(client, path, link.app, link.id, options.signal);
        options.signal.throwIfAborted();
        return client.post("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/spec/plan",
          { path, body, ...options });
      }} />
  );
}

function AppName({ path, app }: Scope & { app: Application }) {
  return <TextLink to={{ name: "app", params: { org: path.orgId, project: path.projectId, env: path.environmentId,
    app: app.metadata.uid } }}>{app.metadata.name}</TextLink>;
}

export function DatabaseConnections({ path, apps, complete }: Scope & { apps: readonly Application[]; complete: boolean }) {
  const ko = useI18n().locale === "ko";
  const databases = apps.flatMap((app) => databaseProfile(app, path) ?? []);
  const clients = apps.flatMap((app) => currentLink(path, app) ?? []);
  const ids = new Set(databases.map((db) => db.app.metadata.uid));
  const byDatabase = new Map(clients.map((link) => [link.id, link]));
  if (!databases.length && !clients.length) return null;
  return (
    <div className="grid min-w-0 gap-2 text-sm">
      <h3 className="font-medium">{ko ? "PostgreSQL 전용 연결" : "Private PostgreSQL connections"}</h3>
      {!complete ? <p role="status">{ko ? "앱 목록이 불완전합니다. 전체 목록을 새로 불러온 후 연결하세요." :
        "The app list is incomplete. Refresh the entire list before connecting."}</p> : null}
      {databases.map((db) => {
        const link = byDatabase.get(db.app.metadata.uid);
        return (
          <div key={db.app.metadata.uid} className="grid min-w-0 justify-items-start gap-2 rounded-lg border p-3">
            <strong className="break-all"><AppName path={path} app={db.app} /> · PostgreSQL 18</strong>
            <span className="text-muted-foreground">{ko ? "배포 후 전용망에서 사용하는 접속 정보" : "Private connection settings after deployment"}</span>
            <div className="flex min-w-0 max-w-full flex-wrap items-center gap-1">
              <code className="break-all">PGHOST={db.host}</code>
              <CopyButton text={db.host} label={ko ? "호스트 복사" : "Copy host"} />
            </div>
            <code className="break-all">PGPORT=5432 · PGUSER=postgres · PGDATABASE={link?.database ?? "postgres"}</code>
            <code className="break-all">/run/secrets/POSTGRES_PASSWORD</code>
            {link ? (
              <div className="flex flex-wrap items-center gap-2">
                <span>{ko ? "연결 설정된 앱" : "Configured client"} · <AppName path={path} app={link.app} /></span>
                <Detach path={path} link={link} />
              </div>
            ) : complete ? <Attach path={path} db={db} apps={apps} /> : null}
          </div>
        );
      })}
      {complete ? clients.filter((link) => !ids.has(link.id)).map((link) => (
        <div key={link.app.metadata.uid} className="grid justify-items-start gap-2 rounded-lg border p-3">
          <span><AppName path={path} app={link.app} /> · {ko ? "DB 구성을 확인할 수 없습니다." : "Database configuration unavailable."}</span>
          <code className="break-all">db-{link.id}</code>
          <Detach path={path} link={link} />
        </div>
      )) : null}
      <RedeployHint />
    </div>
  );
}
