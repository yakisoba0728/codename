import { BellPlus, Send, Settings2 } from "lucide-react";
import { validId } from "@/api/changes";
import type { NotificationSummary } from "@/api/types";
import { CheckField, TextField } from "@/components/ActionFields";
import { CredentialFields } from "@/components/CredentialFields";
import { NameField, PlanDialog } from "@/components/PlanDialog";
import { useI18n } from "@/i18n/I18nProvider";
import { validDestination } from "@/lib/destination";

const families = [["deployment", "배포", "Deployments"], ["backup", "백업", "Backups"],
  ["route", "경로", "Routes"], ["operation", "모든 작업", "All operations"]] as const;
const phases = [["failed", "실패", "Failed"], ["recovered", "복구", "Recovered"], ["succeeded", "성공", "Succeeded"],
  ["cancelled", "취소", "Cancelled"], ["queued", "대기", "Queued"]] as const;
const prefix = "example.codename.";
const defaultEvents = ["deployment.failed", "deployment.recovered", "backup.failed", "route.failed"].map((e) => prefix + e);

function Subscriptions({ selected }: { selected: string[] }) {
  const ko = useI18n().locale === "ko";
  const known = new Set<string>();
  const groups = families.map(([family, korean, english]) => (
    <fieldset className="grid grid-cols-2 gap-2 rounded-md border p-3 sm:grid-cols-3" key={family}>
      <legend className="px-1 text-sm font-medium">{ko ? korean : english}</legend>
      {phases.map(([phase, k, e]) => {
        if (phase === "recovered" && family === "operation") return null;
        const event = prefix + family + "." + phase;
        known.add(event);
        return <CheckField key={event} name="events" value={event} label={ko ? k : e} defaultChecked={selected.includes(event)} />;
      })}
    </fieldset>
  ));
  return (
    <div className="grid gap-2">
      {groups}
      {selected.filter((name) => !known.has(name)).map((name) =>
        <CheckField key={name} name="events" value={name} label={name} defaultChecked />)}
    </div>
  );
}

export function ChannelPlan({ orgId, channel }: { orgId: string; channel?: NotificationSummary }) {
  const ko = useI18n().locale === "ko";
  if (channel && (!validId(channel.uid) || !channel.generation || channel.generation < 1)) return null;
  return (
    <PlanDialog title={channel ? (ko ? "채널 편집" : "Edit channel") : (ko ? "알림 채널 추가" : "Add channel")}
      primary={!channel} sensitive target={channel ? channel.uid + ":" + channel.generation : orgId} icon={channel ? Settings2 : BellPlus}
      description={channel ? (ko ? channel.name + " 채널의 주소와 인증 정보를 다시 지정합니다. 적용하면 기존 설정을 교체합니다." :
        "Re-enter the endpoint and credential for " + channel.name + ". Applying replaces the existing settings.") :
        (ko ? "수신할 사건을 선택하고 HTTPS 수신 주소를 지정합니다." : "Choose events and provide an HTTPS receiver.")}
      validate={(input) => {
        if (!validDestination(input.raw("endpoint"))) return ko ? "계정·쿼리·프래그먼트가 없는 HTTPS 주소가 필요합니다." :
          "Use an HTTPS URL without credentials, a query or a fragment.";
        if (input.all("events").length < 1 || input.all("events").length > 32) {
          return ko ? "사건을 1개 이상 32개 이하로 선택해야 합니다." : "Select between 1 and 32 events.";
        }
        return undefined;
      }}
      create={(client, input, options) => client.post("/api/v1/organizations/{orgId}/notifications/plan", {
        path: { orgId }, body: {
          name: channel?.name ?? input.get("name"), baseGeneration: channel?.generation ?? 0,
          endpoint: input.raw("endpoint"), credentialRef: input.get("credential") || undefined,
          eventTypes: input.all("events"), enabled: input.checked("enabled"),
        }, ...options,
      })}>
      {!channel ? <NameField placeholder="on-call" /> : null}
      <TextField label={ko ? "HTTPS 수신 주소" : "HTTPS receiver"} name="endpoint" type="password" autoComplete="new-password"
        placeholder="https://hooks.example.org/alerts" inputMode="url" maxLength={2048} data-private required spellCheck={false} />
      <CredentialFields orgId={orgId} editing={Boolean(channel)}
        fields={[{ label: ko ? "알림 인증 정보" : "Notification credential", purpose: "notification", name: "credential", optional: true }]} />
      <CheckField name="enabled" label={ko ? "알림 전송 활성화" : "Enable delivery"} defaultChecked={channel?.enabled ?? true} />
      <Subscriptions selected={channel?.eventTypes ?? defaultEvents} />
    </PlanDialog>
  );
}

export function ChannelActions({ orgId, channel }: { orgId: string; channel: NotificationSummary }) {
  const ko = useI18n().locale === "ko";
  const { uid, generation } = channel;
  if (!validId(uid) || !generation || !Number.isSafeInteger(generation) || generation < 1) return null;
  return (
    <div className="mt-2 flex flex-wrap gap-1.5">
      <ChannelPlan orgId={orgId} channel={channel} />
      <PlanDialog title={ko ? "시험 전송" : "Send test"} icon={Send} target={uid + ":" + generation}
        description={ko ? "계획을 적용하면 " + channel.name + " 채널에 시험 알림 한 건을 보냅니다." :
          "Applying sends one test notification to " + channel.name + "."}
        create={(client, _, options) => client.post("/api/v1/organizations/{orgId}/notifications/{notificationId}/test/plan", {
          path: { orgId, notificationId: uid }, body: { baseGeneration: generation }, ...options,
        })} />
    </div>
  );
}
