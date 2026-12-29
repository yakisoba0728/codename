import { BellPlus, Send, Settings2 } from "lucide-react";
import { validId } from "@/api/changes";
import type { NotificationSummary } from "@/api/types";
import { CheckField } from "@/components/ActionFields";
import { NameField, PlanDialog } from "@/components/PlanDialog";
import { useI18n } from "@/i18n/I18nProvider";
import { deliveryInProgress, isEnabled, uncertainTest } from "./notifications";
import { readReceiver, ReceiverFields } from "./ReceiverFields";

const families = [["deployment", "배포", "Deployments"], ["backup", "백업", "Backups"],
  ["route", "경로", "Routes"], ["operation", "모든 작업", "All operations"]] as const;
const phases = [["failed", "실패", "Failed"], ["recovered", "복구", "Recovered"], ["succeeded", "성공", "Succeeded"],
  ["held", "보류", "Held"], ["cancelled", "취소", "Cancelled"], ["queued", "대기", "Queued"]] as const;
const prefix = "example.codename.";
const defaultEvents = ["deployment.failed", "deployment.recovered", "backup.failed", "route.failed"].map((e) => prefix + e);
const known = new Set(families.flatMap(([family]) => phases.flatMap(([phase]) =>
  family === "operation" && phase === "recovered" ? [] : [prefix + family + "." + phase])));

function Subscriptions({ selected }: { selected: string[] }) {
  const ko = useI18n().locale === "ko";
  const groups = families.map(([family, korean, english]) => (
    <fieldset className="grid grid-cols-2 gap-2 rounded-md border p-3 sm:grid-cols-3" key={family}>
      <legend className="px-1 text-sm font-medium">{ko ? korean : english}</legend>
      {phases.map(([phase, k, e]) => {
        if (phase === "recovered" && family === "operation") return null;
        const event = prefix + family + "." + phase;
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
  if (channel && (!validId(channel.uid) || !channel.generation || !Number.isSafeInteger(channel.generation) || channel.generation < 1)) return null;
  return (
    <PlanDialog title={channel ? (ko ? "채널 편집" : "Edit channel") : (ko ? "알림 채널 추가" : "Add channel")}
      primary={!channel} sensitive target={channel ? channel.uid + ":" + channel.generation : orgId} icon={channel ? Settings2 : BellPlus}
      description={channel ? (ko ? channel.name + " 채널의 전송 방식과 대상, 인증 정보를 다시 지정하세요. 적용하면 기존 설정을 교체합니다." :
        "Choose the delivery method, destination and credential again for " + channel.name + ". Applying replaces the existing settings.") :
        (ko ? "HTTPS 웹훅 또는 Discord 봇으로 받을 사건을 선택하세요." : "Choose which events to deliver by HTTPS webhook or Discord bot.")}
      validate={(input) => {
        const receiver = readReceiver(input, ko);
        if (receiver.error) return receiver.error;
        const events = input.all("events");
        if (events.length < 1 || events.length > 32) {
          return ko ? "사건을 1개 이상 32개 이하로 선택해야 합니다." : "Select between 1 and 32 events.";
        }
        if (input.get("receiver") === "discord" && events.some((name) => !known.has(name))) {
          return ko ? "Discord에서는 아래 네 그룹의 사건만 선택하세요. 기존 사용자 지정 사건을 해제하세요." :
            "Discord supports only the four event groups below. Deselect any custom events.";
        }
        return undefined;
      }}
      create={(client, input, options) => {
        const receiver = readReceiver(input, ko);
        if (!receiver.endpoint) throw new Error(receiver.error);
        return client.post("/api/v1/organizations/{orgId}/notifications/plan", {
          path: { orgId }, body: {
            name: channel?.name ?? input.get("name"), baseGeneration: channel?.generation ?? 0,
            endpoint: receiver.endpoint, credentialRef: receiver.credentialRef,
            eventTypes: input.all("events"), enabled: input.checked("enabled"),
          }, ...options,
        });
      }}>
      {!channel ? <NameField placeholder="on-call" /> : null}
      <ReceiverFields orgId={orgId} editing={Boolean(channel)} />
      <CheckField name="enabled" label={ko ? "알림 전송 활성화" : "Enable delivery"} defaultChecked={channel?.enabled ?? true} />
      <p className="text-xs text-muted-foreground">{ko ? "활성화한 계획을 적용하면 이후 구독 사건이 전송됩니다. 시험 전송은 별도 계획입니다." :
        "Applying an enabled channel starts delivery of future subscribed events. Testing requires a separate plan."}</p>
      <Subscriptions selected={channel?.eventTypes ?? defaultEvents} />
    </PlanDialog>
  );
}

export function ChannelActions({ orgId, channel }: { orgId: string; channel: NotificationSummary }) {
  const ko = useI18n().locale === "ko";
  const { uid, generation } = channel;
  if (!validId(uid) || !generation || !Number.isSafeInteger(generation) || generation < 1) return null;
  const latest = channel.recentDeliveries?.[0];
  const previousUncertain = latest && uncertainTest(latest);
  return (
    <div className="mt-2 flex flex-wrap gap-1.5">
      <ChannelPlan orgId={orgId} channel={channel} />
      <PlanDialog title={ko ? "시험 전송" : "Send test"} icon={Send} target={uid + ":" + generation + ":" + (latest?.eventId ?? "")}
        sensitive disabled={!isEnabled(channel) || deliveryInProgress(channel)}
        description={ko ? "계획을 적용하면 " + channel.name + " 채널에 시험 알림 한 건을 보냅니다." :
          "Applying sends one test notification to " + channel.name + "."}
        create={(client, _, options) => client.post("/api/v1/organizations/{orgId}/notifications/{notificationId}/test/plan", {
          path: { orgId, notificationId: uid }, body: { baseGeneration: generation }, ...options,
        })}>
        {previousUncertain ? <CheckField name="checkedReceipt" required
          label={<span className="[overflow-wrap:anywhere]">
            {ko ? "수신 채널에서 이전 시험의 사건 ID를 확인했습니다." : "I checked the receiving channel for the previous test event ID."}
            {validId(latest.eventId) ? <code className="mt-1 block text-xs">{latest.eventId}</code> : null}
          </span>} /> : null}
      </PlanDialog>
    </div>
  );
}
