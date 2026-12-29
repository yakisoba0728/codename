import { useState } from "react";
import { RefreshCw } from "lucide-react";
import { validId } from "@/api/changes";
import { collectPages } from "@/api/paging";
import type { Schemas, SecretRef } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import { SelectField } from "@/components/ActionFields";
import { IdField } from "@/components/PlanDialog";
import { Button } from "@/components/ui/button";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";

type Purpose = NonNullable<SecretRef["status"]["purpose"]>;
type Choice = { id: string; key: string; version: number; purpose: Purpose };
type Field = {
  name: string;
  label: string;
  purpose: Schemas["ScopedSecretValuePlan"]["purpose"];
  optional?: boolean;
};

/** Integration APIs expect a version UUID, not the key UUID or its ordinal. */
export function credentialChoices(items: SecretRef[], orgId: string): Choice[] {
  return items.flatMap(({ metadata, spec, status, kind }) => {
    const { versionRef, version, purpose } = status;
    if (kind !== "SecretRef" || metadata.org !== orgId || metadata.project || metadata.environment ||
      status.phase !== "Ready" || status.needsReview || status.platformGenerated || !purpose ||
      !validId(versionRef) || !version || !Number.isSafeInteger(version) || version < 1 ||
      !/^[A-Z_][A-Z0-9_]{0,63}$/.test(spec.key)) return [];
    return [{ id: versionRef, key: spec.key, version, purpose }];
  });
}

export function CredentialFields({ orgId, fields, editing }: { orgId: string; fields: Field[]; editing?: boolean }) {
  const ko = useI18n().locale === "ko";
  const { client } = useAppContext();
  const loaded = useApi((signal) => collectPages(async (pageToken) => {
    const page = await client.get("/api/v1/organizations/{orgId}/secret-refs", {
      path: { orgId }, query: { pageSize: 100, pageToken }, signal,
    });
    return { items: credentialChoices(page.items, orgId), nextPageToken: page.nextPageToken };
  }), [client, orgId]);
  return (
    <>
      {loaded.status === "error" ?
        <Button type="button" size="sm" variant="outline" onClick={loaded.reload}>
          <RefreshCw aria-hidden />{ko ? "시크릿 목록 다시 불러오기" : "Reload secrets"}
        </Button> : null}
      {loaded.status === "ready" && !loaded.data.complete ?
        <p className="text-sm">{ko ? "일부만 조회했습니다. 나머지는 버전 ID로 지정합니다." : "Partial list. Use a version ID for other entries."}</p> : null}
      {fields.map((field) => (
        <CredentialChoice key={orgId + field.name} field={field} editing={editing}
          loading={loaded.status === "loading"}
          choices={loaded.status === "ready" ? loaded.data.items.filter((item) => item.purpose === field.purpose) : []} />
      ))}
    </>
  );
}

function CredentialChoice({ field, choices, loading, editing }: {
  field: Field; choices: Choice[]; loading: boolean; editing?: boolean;
}) {
  const ko = useI18n().locale === "ko";
  const [id, setId] = useState(field.optional && !editing ? "none" : "");
  const manual = id === "manual";
  const current = choices.some((item) => item.id === id);
  return (
    <>
      <SelectField label={field.label} name={field.name + "-choice"} value={manual || id === "none" || current ? id : ""}
        required onChange={(e) => setId(e.target.value)}
        hint={(ko ? "조직 시크릿 용도 · " : "Organization secret purpose · ") + field.purpose}>
        <option value="">{loading ? (ko ? "불러오는 중…" : "Loading…") : (ko ? "버전 선택" : "Select version")}</option>
        {field.optional ? <option value="none">{ko ? "인증 정보 없음" : "No credential"}</option> : null}
        {choices.map((item) => <option key={item.id} value={item.id}>{item.key} · v{item.version} · {item.id.slice(-8)}</option>)}
        <option value="manual">{ko ? "버전 ID 직접 입력" : "Enter version ID"}</option>
      </SelectField>
      {manual ? <IdField name={field.name} label={field.label + (ko ? " 버전 ID" : " version ID")} /> : null}
      {current ? <input type="hidden" name={field.name} value={id} /> : null}
    </>
  );
}
