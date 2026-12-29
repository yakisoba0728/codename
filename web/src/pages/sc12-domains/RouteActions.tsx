import { Globe, Pencil, Trash2 } from "lucide-react";
import { useState } from "react";
import { validId } from "@/api/changes";
import type { Application, Route } from "@/api/types";
import { CheckField, SelectField, TextField } from "@/components/ActionFields";
import { NAME_PATTERN, NameField, PlanDialog } from "@/components/PlanDialog";
import { ResourceField } from "@/components/ResourceFields";
import { VerificationAction } from "@/components/VerificationAction";
import { useI18n } from "@/i18n/I18nProvider";
import type { EnvParams } from "./domains";
import { ProviderField } from "./ProviderActions";

type Props = { params: EnvParams; route?: Route };

function pathOf({ org, project, env }: EnvParams) {
  return { orgId: org, projectId: project, environmentId: env };
}

function matches(params: EnvParams, route: Route) {
  const m = route.metadata;
  return route.kind === "Route" && validId(m.uid) && m.org === params.org && m.project === params.project &&
    m.environment === params.env && Number.isSafeInteger(m.generation) && m.generation > 0;
}

function webServices(app: Application) {
  return Object.entries(app.spec.services).filter(([name, spec]) =>
    spec.type === "web" && spec.ports?.some((port) => port.protocol === "http") &&
    app.spec.placements.some((p) => p.service === name && validId(p.groupRef)));
}

function RouteTarget({ app, existing }: { app: Application; existing?: Route["spec"] }) {
  const ko = useI18n().locale === "ko";
  const available = webServices(app);
  const [service, setService] = useState(existing?.service ?? (available.length === 1 ? available[0]?.[0] : "") ?? "");
  const ports = available.find(([name]) => name === service)?.[1].ports?.filter((port) => port.protocol === "http") ?? [];
  const original = existing?.service === service ? existing : undefined;
  return (
    <>
      <SelectField name="service" label={ko ? "서비스" : "Service"} value={service} required onChange={(e) => setService(e.target.value)}>
        <option value="">{ko ? "서비스 선택" : "Select service"}</option>
        {available.map(([name]) => <option key={name} value={name}>{name}</option>)}
      </SelectField>
      {ports.length ? (
        <SelectField name="port" label={ko ? "HTTP 포트" : "HTTP port"} key={service} required
          defaultValue={original?.port ?? (ports.length === 1 ? ports[0]?.name : "")}>
          <option value="">{ko ? "포트 선택" : "Select port"}</option>
          {ports.map((port) => <option key={port.name} value={port.name}>{port.name} · {port.port}</option>)}
        </SelectField>
      ) : null}
      {ports.length ? <Exposure key={"exposure-" + service} app={app} service={service} existing={original} /> : null}
    </>
  );
}

function Exposure({ app, service, existing }: { app: Application; service: string; existing?: Route["spec"] }) {
  const ko = useI18n().locale === "ko";
  const orgId = app.metadata.org;
  const placements = app.spec.placements.filter((item) => item.service === service && validId(item.groupRef));
  const groups = [...new Set(placements.map((item) => item.groupRef))];
  const [tunnel, setTunnel] = useState(existing?.exposure.mode === "tunnel");
  const [managed, setManaged] = useState(existing?.dns.mode === "managed");
  const allowManaged = tunnel || Boolean(existing);
  return (
    <>
      <SelectField name="exposure" label={ko ? "공개 방식" : "Exposure"} value={tunnel ? "tunnel" : "edge"}
        onChange={(e) => {
          const useTunnel = e.target.value === "tunnel";
          setTunnel(useTunnel);
          if (!existing && !useTunnel) setManaged(false);
        }}>
        <option value="edge">{ko ? "엣지" : "Edge"}</option>
        <option value="tunnel">{ko ? "Cloudflare 터널" : "Cloudflare Tunnel"}</option>
      </SelectField>
      {tunnel ? (
        <ResourceField name="tunnel" label={ko ? "연결된 터널" : "Connected tunnel"} scope={orgId + app.metadata.uid + service}
          initial={existing?.exposure.tunnelRef}
          load={(client, pageToken, signal) => client.get("/api/v1/organizations/{orgId}/tunnels", {
            path: { orgId }, query: { pageSize: 100, pageToken }, signal,
          })}
          accepts={(item) => item.kind === "Tunnel" && item.metadata.org === orgId && item.status.phase === "Connected" &&
            !item.status.deleteOperationRef && validId(item.spec.providerAccountRef) && groups.includes(item.spec.groupRef) &&
            placements.every((p) => p.groupRef !== item.spec.groupRef || p.replicas <= 1)}>
          {(item) => <>
            <input type="hidden" name="group" value={item.spec.groupRef} />
            <input type="hidden" name="account" value={item.spec.providerAccountRef} />
          </>}
        </ResourceField>
      ) : (
        <fieldset className="grid min-w-0 gap-2">
          <legend className="mb-2 text-sm font-medium">{ko ? "트래픽을 받을 배치 그룹" : "Placement groups for traffic"}</legend>
          {groups.map((id) => (
            <CheckField key={id} name="group" value={id} defaultChecked={existing ? existing.routing.groupRefs.includes(id) : groups.length === 1}
              label={placements.filter((p) => p.groupRef === id).map((p) => p.name).join(", ") + " · " + id.slice(-8)} />
          ))}
        </fieldset>
      )}
      <SelectField name="dns" label="DNS" value={managed ? "managed" : "manual"} onChange={(e) => setManaged(e.target.value === "managed")}
        hint={!allowManaged ? (ko ? "새 엣지 도메인은 수동 DNS와 TXT 소유권 확인으로 시작합니다." :
          "New edge routes start with manual DNS and TXT ownership verification.") : undefined}>
        <option value="manual">{ko ? "수동 DNS" : "Manual DNS"}</option>
        {allowManaged ? <option value="managed">{ko ? "Cloudflare 관리" : "Cloudflare managed"}</option> : null}
      </SelectField>
      {managed && !tunnel ? <ProviderField name="account" type="cloudflare" orgId={orgId} initial={existing?.dns.providerAccountRef} /> : null}
    </>
  );
}

export function RoutePlan({ params, route }: Props) {
  const ko = useI18n().locale === "ko";
  const path = pathOf(params);
  if (route && (!matches(params, route) || route.status.pendingChange || route.status.pendingOperationRef)) return null;
  return (
    <PlanDialog icon={route ? Pencil : Globe} primary={!route} title={route ? (ko ? "경로 편집" : "Edit route") : (ko ? "도메인 연결" : "Connect domain")}
      target={route ? route.metadata.uid + ":" + route.metadata.generation : params.env}
      description={ko ? "HTTP 서비스와 배치 그룹을 선택합니다. 소유권 확인이 필요하면 검토 화면에 TXT 레코드가 표시됩니다." :
        "Select an HTTP service and placement groups. The review shows any required ownership TXT record."}
      validate={(input) => {
        const labels = input.get("host").split(".");
        const label = new RegExp("^" + NAME_PATTERN + "$");
        if (labels.length < 2 || labels.some((item) => !label.test(item))) return ko ? "소문자로 된 전체 도메인 이름을 입력합니다." : "Enter a full lowercase domain name.";
        const groups = input.all("group");
        if (!input.get("port") || !groups.length || groups.length > 20 || !groups.every(validId)) {
          return ko ? "HTTP 포트와 배치 그룹 1~20개를 선택합니다." : "Select an HTTP port and 1–20 groups.";
        }
        return undefined;
      }}
      create={(client, input, options) => {
        const tunnel = input.get("exposure") === "tunnel";
        const managed = input.get("dns") === "managed";
        const groupRefs = input.all("group");
        return client.post("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/routes/plan", {
          path, body: {
            name: route?.metadata.name ?? input.get("name"), baseGeneration: route?.metadata.generation ?? 0,
            spec: {
              host: route?.spec.host ?? input.get("host"), applicationRef: input.get("application"),
              service: input.get("service"), port: input.get("port"),
              routing: { mode: groupRefs.length > 1 || (route?.spec.routing.mode === "manual" && !tunnel) ? "manual" : "single", groupRefs },
              exposure: tunnel ? { mode: "tunnel", tunnelRef: input.get("tunnel") } : { mode: "edge" },
              dns: managed ? { mode: "managed", providerAccountRef: input.get("account") } : { mode: "manual" },
            },
          }, ...options,
        });
      }}>
      <NameField readOnly={Boolean(route)} defaultValue={route?.metadata.name} placeholder="storefront" />
      <TextField name="host" label={ko ? "도메인" : "Hostname"} readOnly={Boolean(route)} defaultValue={route?.spec.host}
        placeholder="store.example.org" autoCapitalize="none" spellCheck={false} maxLength={253} required />
      <ResourceField name="application" label={ko ? "앱" : "Application"} initial={route?.spec.applicationRef} scope={params.env}
        load={(client, pageToken, signal) => client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications",
          { path, query: { pageSize: 100, pageToken }, signal })}
        accepts={(app) => app.kind === "Application" && app.metadata.org === params.org && app.metadata.project === params.project &&
          app.metadata.environment === params.env && webServices(app).length > 0}>
        {(app) => <RouteTarget app={app} existing={route?.spec.applicationRef === app.metadata.uid ? route.spec : undefined} />}
      </ResourceField>
    </PlanDialog>
  );
}

export function RouteActions({ params, route }: Required<Props>) {
  const ko = useI18n().locale === "ko";
  if (!matches(params, route)) return null;
  const path = { ...pathOf(params), routeId: route.metadata.uid };
  const target = path.routeId + ":" + route.metadata.generation;
  return (
    <div className="flex flex-wrap items-start gap-2">
      <VerificationAction label={ko ? "연결 검증" : "Verify route"} target={target}
        check={(api, signal) => api.post("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/routes/{routeId}/verify",
          { path, body: {}, signal })} />
      <RoutePlan params={params} route={route} />
      {route.status.pendingChange || route.status.pendingOperationRef ? null : (
        <PlanDialog title={ko ? "경로 삭제" : "Delete route"} icon={Trash2} destructive target={target}
          description={<>{route.spec.host} · {ko ? "이 도메인을 통한 서비스 연결이 중단됩니다." : "Traffic through this hostname will stop."}</>}
          create={(api, _, options) => api.post("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/routes/{routeId}/delete/plan",
            { path, body: { baseGeneration: route.metadata.generation }, ...options })} />
      )}
    </div>
  );
}
