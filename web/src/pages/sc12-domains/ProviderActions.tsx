import { Cloud, Pencil, Unplug } from "lucide-react";
import { useState } from "react";
import { validId } from "@/api/changes";
import type { ProviderAccount, Schemas } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import { CheckField, SelectField, TextField } from "@/components/ActionFields";
import { AsyncContent } from "@/components/AsyncContent";
import { CredentialFields } from "@/components/CredentialFields";
import { Ident } from "@/components/Ident";
import { PhaseBadge } from "@/components/PhaseBadge";
import { NameField, PlanDialog } from "@/components/PlanDialog";
import { RefreshButton } from "@/components/RefreshButton";
import { ResourceField } from "@/components/ResourceFields";
import { UntrustedText } from "@/components/UntrustedText";
import { VerificationAction } from "@/components/VerificationAction";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { listProviderAccounts } from "./tunnels";

type Provider = ProviderAccount["spec"]["type"];
const tags: NonNullable<Schemas["ProviderAccountSpec"]["allowedTags"]> = ["tag:codename-server", "tag:codename-cp", "tag:codename-ci"];
const zonesOf = (raw: string) => raw.split(/[,\s]+/).filter(Boolean);

export function ProviderField({ orgId, name, type, initial }: { orgId: string; name: string; type: Provider; initial?: string }) {
  const ko = useI18n().locale === "ko";
  const title = type === "cloudflare" ? "Cloudflare" : "Tailscale";
  return (
    <ResourceField scope={orgId + type} name={name} initial={initial} label={title + (ko ? " 계정" : " account")}
      load={(client, pageToken, signal) => client.get("/api/v1/organizations/{orgId}/provider-accounts", {
        path: { orgId }, query: { pageSize: 100, pageToken }, signal,
      })}
      accepts={(item) => item.kind === "ProviderAccount" && item.metadata.org === orgId && item.spec.type === type}
      describe={(account) => account.metadata.name + " · " + account.status.phase} />
  );
}

function ProviderInputs({ orgId, account }: { orgId: string; account?: ProviderAccount }) {
  const ko = useI18n().locale === "ko";
  const [type, setType] = useState<Provider>(account?.spec.type ?? "cloudflare");
  return (
    <>
      <NameField defaultValue={account?.metadata.name} readOnly={Boolean(account)} />
      <SelectField label={ko ? "공급자" : "Provider"} name="provider" value={type} disabled={Boolean(account)}
        onChange={(event) => setType(event.target.value === "tailscale" ? "tailscale" : "cloudflare")}>
        <option value="cloudflare">Cloudflare</option>
        <option value="tailscale">Tailscale</option>
      </SelectField>
      <TextField key={type} name="external" label={ko ? "공급자 계정 ID" : "Provider account ID"}
        maxLength={128} required defaultValue={account?.spec.accountId} readOnly={Boolean(account)}
        spellCheck={false} placeholder={type === "cloudflare" ? (ko ? "소문자 16진수 32자리" : "32 lowercase hex digits") : "example.org"}
        pattern={type === "cloudflare" ? "[a-f0-9]{32}" : undefined} />
      <CredentialFields key={type + "-credential"} orgId={orgId}
        fields={[{ label: ko ? "공급자 인증 정보" : "Provider credential", name: "credential", purpose: "provider-" + type as "provider-cloudflare" | "provider-tailscale" }]} />
      {type === "cloudflare" ? (
        <TextField name="zones" label={ko ? "허용할 영역 ID (선택)" : "Allowed zone IDs (optional)"} maxLength={8256}
          hint={ko ? "여러 영역은 쉼표로 구분합니다. 최대 64개까지 허용합니다." : "Separate up to 64 zones with commas."}
          defaultValue={account?.spec.zoneRefs?.join(", ")} spellCheck={false} />
      ) : (
        <fieldset className="grid gap-2">
          <legend className="mb-2 text-sm font-medium">{ko ? "허용할 태그" : "Allowed tags"}</legend>
          {tags.map((tag) => <CheckField key={tag} name="tag" value={tag} label={tag}
            defaultChecked={account?.spec.allowedTags?.includes(tag) ?? false} />)}
        </fieldset>
      )}
    </>
  );
}

export function ConnectProvider({ orgId, account }: { orgId: string; account?: ProviderAccount }) {
  const ko = useI18n().locale === "ko";
  return (
    <PlanDialog title={account ? (ko ? "연동 편집" : "Edit connection") : (ko ? "계정 연결" : "Connect account")}
      icon={account ? Pencil : Cloud} target={account ? account.metadata.uid + ":" + account.metadata.generation : orgId}
      description={ko ? "조직에 등록된 공급자용 시크릿 버전을 선택합니다. 적용 후 필요한 권한을 검증합니다." :
        "Choose a provider credential version from the organization. Verify access after applying."}
      validate={(input) => {
        const zones = zonesOf(input.get("zones"));
        if (new Set(zones).size !== zones.length || zones.length > 64 || zones.some((item) => item.length > 128)) {
          return ko ? "중복 없이 유효한 영역 ID를 최대 64개 입력합니다." : "Use up to 64 distinct zone IDs of at most 128 characters.";
        }
        if (!input.get("external")) return ko ? "계정 ID가 필요합니다." : "Enter the account ID.";
        return undefined;
      }}
      create={(client, input, options) => {
        const type = account?.spec.type ?? (input.get("provider") === "tailscale" ? "tailscale" : "cloudflare");
        const spec: ProviderAccount["spec"] = {
          type, credentialRef: input.get("credential"), accountId: account?.spec.accountId ?? input.get("external"),
          ...(type === "cloudflare" ? { zoneRefs: zonesOf(input.get("zones")) } : { allowedTags: tags.filter((tag) => input.all("tag").includes(tag)) }),
        };
        return client.post("/api/v1/organizations/{orgId}/provider-accounts/connect/plan", {
          path: { orgId }, body: { name: account?.metadata.name ?? input.get("name"), spec, baseGeneration: account?.metadata.generation ?? 0 }, ...options,
        });
      }}>
      <ProviderInputs orgId={orgId} account={account} />
    </PlanDialog>
  );
}

function Providers({ orgId }: { orgId: string }) {
  const { client } = useAppContext();
  const ko = useI18n().locale === "ko";
  const data = useApi((signal) => listProviderAccounts(client, orgId, signal), [client, orgId]);
  return (
    <div className="grid min-w-0 gap-3 border-t p-4">
      <div className="flex flex-wrap gap-2">
        <ConnectProvider orgId={orgId} />
        <RefreshButton onClick={data.reload} />
      </div>
      <AsyncContent state={data}>{({ items, complete }) => (
        <>
          {complete ? null : <p className="text-sm">{ko ? "첫 목록만 표시합니다." : "Partial list."}</p>}
          {items.length ? null : <p className="text-sm text-muted-foreground">{ko ? "연결된 계정이 없습니다." : "No linked accounts."}</p>}
          {items.map((item) => {
            const { uid: providerAccountId, org, generation } = item.metadata;
            if (item.kind !== "ProviderAccount" || !validId(providerAccountId) || org !== orgId || generation < 1) return null;
            const target = providerAccountId + ":" + generation;
            return (
              <div className="grid gap-2 border-t pt-3" key={providerAccountId}>
                <div className="flex flex-wrap items-center gap-2 text-sm">
                  <UntrustedText text={item.metadata.name} source="provider" className="font-medium" />
                  {item.spec.type} <PhaseBadge phase={item.status.phase} />
                  <Ident value={providerAccountId} />
                </div>
                <div className="flex flex-wrap items-start gap-2">
                  <VerificationAction target={target} label={ko ? "권한 검증" : "Verify access"}
                    check={(api, signal) => api.post("/api/v1/organizations/{orgId}/provider-accounts/{providerAccountId}/verify", {
                      path: { orgId, providerAccountId }, body: {}, signal,
                    })} />
                  <ConnectProvider orgId={orgId} account={item} />
                  <PlanDialog title={ko ? "연동 회수" : "Revoke connection"} icon={Unplug} destructive target={target}
                    description={<>{item.metadata.name} · {providerAccountId} — {ko ? "연동에 의존하는 DNS, 터널과 가입 요청을 확인합니다. 이 연결은 회수 후 다시 사용할 수 없습니다." :
                      "Check dependent DNS, tunnels and enrollments. This connection cannot be reused after revocation."}</>}
                    validate={(input) => input.get("reason") ? undefined : (ko ? "회수 사유를 입력합니다." : "Enter a reason.")}
                    create={(api, input, options) => api.post("/api/v1/organizations/{orgId}/provider-accounts/{providerAccountId}/revoke/plan", {
                      path: { orgId, providerAccountId }, body: { reason: input.get("reason") }, ...options,
                    })}>
                    <TextField name="reason" label={ko ? "회수 사유" : "Reason for revocation"} maxLength={512} required />
                  </PlanDialog>
                </div>
              </div>
            );
          })}
        </>
      )}</AsyncContent>
    </div>
  );
}

export function ProviderPanel({ orgId }: { orgId: string }) {
  const ko = useI18n().locale === "ko";
  const [open, setOpen] = useState(false);
  return (
    <details className="min-w-0 rounded-xl border bg-card" onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary className="cursor-pointer px-4 py-3 text-sm font-medium">
        {ko ? "공급자 계정 · Cloudflare와 Tailscale" : "Provider accounts · Cloudflare and Tailscale"}
      </summary>
      {open ? <Providers orgId={orgId} /> : null}
    </details>
  );
}
