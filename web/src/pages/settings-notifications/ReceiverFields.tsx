import { useState } from "react";
import { validId } from "@/api/changes";
import { SelectField, TextField } from "@/components/ActionFields";
import { CredentialFields } from "@/components/CredentialFields";
import { NextStep } from "@/components/NextStep";
import type { Fields } from "@/components/PlanDialog";
import { TextLink } from "@/components/TextLink";
import { useI18n } from "@/i18n/I18nProvider";
import { discordEndpoint, webhookEndpoint } from "./notifications";

export function DiscordGuide({ orgId }: { orgId: string }) {
  const ko = useI18n().locale === "ko";
  const org = validId(orgId) ? orgId : "<org-id>";
  const command = `codename notification set --dry-run --org-id ${org} --name chat-alerts` +
    " --discord-channel-id <channel-id> --credential-id <secret-version-id> --event-type example.codename.deployment.failed";
  return (
    <details className="rounded-md border px-4 py-3 text-sm">
      <summary className="cursor-pointer font-medium">{ko ? "Discord 봇으로 알림 받기" : "Receive alerts with a Discord bot"}</summary>
      <div className="mt-3 grid min-w-0 gap-3">
        <ul className="ml-5 list-disc space-y-1.5">
          <li>{ko ? "Discord 텍스트 채널에서 봇에 채널 보기와 메시지 보내기 권한을 부여하고 채널 ID를 복사하세요." :
            "Grant the bot View Channel and Send Messages in a Discord text channel, then copy its channel ID."}</li>
          <li>
            <TextLink to={{ name: "secrets", params: { org: orgId } }}>{ko ? "조직 시크릿" : "Organization secrets"}</TextLink>
            {ko ? "에서 notification 용도로 봇 토큰만 저장하세요. Bot 접두어와 줄바꿈은 제외하세요." :
              " · Save the raw bot token with purpose notification, without the Bot prefix or a newline."}
          </li>
          <li>{ko ? "알림 채널 추가에서 Discord 봇을 선택하고 채널 ID와 시크릿 버전을 지정하세요. 활성 채널의 계획을 적용하면 구독 사건이 즉시 전송 대상이 됩니다." :
            "Select Discord bot in Add channel, then enter the channel ID and select the secret version. Applying an enabled channel starts subscribed deliveries immediately."}</li>
          <li>{ko ? "별도로 시험 전송을 계획하고 적용하세요. 전송 이력의 사건 ID를 Discord 메시지와 대조하세요." :
            "Plan and apply a separate test. Match its event ID in Delivery history with the Discord message."}</li>
        </ul>
        <NextStep command={command}>
          {ko ? "CLI로 배포 실패 알림을 계획하려면 채널 ID와 알림용 시크릿 버전 ID를 지정하세요." :
            "To plan deployment failure alerts in the CLI, supply the channel ID and the notification secret version ID."}
        </NextStep>
      </div>
    </details>
  );
}

export function ReceiverFields({ orgId, editing }: { orgId: string; editing: boolean }) {
  const ko = useI18n().locale === "ko";
  const [discord, setDiscord] = useState(false);
  return (
    <>
      <SelectField label={ko ? "전송 방식" : "Delivery method"} name="receiver" value={discord ? "discord" : "webhook"}
        onChange={(event) => setDiscord(event.target.value === "discord")}>
        <option value="webhook">{ko ? "HTTPS 웹훅" : "HTTPS webhook"}</option>
        <option value="discord">{ko ? "Discord 봇" : "Discord bot"}</option>
      </SelectField>
      {discord ? (
        <TextField key="discord" label={ko ? "Discord 채널 ID" : "Discord channel ID"} name="discordChannel"
          inputMode="numeric" pattern="[1-9][0-9]{0,19}" placeholder="1234567890123456789" required spellCheck={false}
          hint={ko ? "숫자 ID만 입력하세요. Discord 웹훅 URL이나 봇 토큰은 입력하지 마세요." :
            "Enter the numeric ID only. Never paste a Discord webhook URL or bot token."} />
      ) : (
        <TextField key="webhook" label={ko ? "HTTPS 수신 주소" : "HTTPS receiver"} name="endpoint" type="password" autoComplete="new-password"
          placeholder="https://hooks.example.org/alerts" inputMode="url" maxLength={2048} data-private required spellCheck={false} />
      )}
      {/* Distinct field names reset a picked version when the method changes,
          while the organization secret list only needs one read. */}
      <CredentialFields orgId={orgId} editing={editing} fields={[discord ?
        { label: ko ? "Discord 봇 시크릿" : "Discord bot secret", purpose: "notification", name: "discordCredential" } :
        { label: ko ? "알림 인증 정보" : "Notification credential", purpose: "notification", name: "credential", optional: true },
      ]} />
      {discord ? (
        <div className="rounded-md bg-muted p-3 text-sm">
          {ko ? "봇은 사건 유형과 시각, 작업 ID, 사건 ID만 전송합니다. 메시지에는 멘션과 로그가 없습니다." :
            "The bot posts only the event type, time, operation ID and event ID. Messages contain no mentions or logs."}
        </div>
      ) : null}
    </>
  );
}

export function readReceiver(input: Fields, ko: boolean) {
  const method = input.get("receiver");
  if (method === "discord") {
    const endpoint = discordEndpoint(input.raw("discordChannel"));
    if (!endpoint) return { error: ko ? "올바른 숫자 채널 ID를 입력하세요." : "Enter a valid numeric channel ID." };
    const credentialRef = input.raw("discordCredential");
    if (!validId(credentialRef)) return { error: ko ? "알림용 조직 시크릿의 버전을 선택하세요." : "Select an organization notification secret version." };
    return { endpoint, credentialRef };
  }
  const endpoint = method === "webhook" && webhookEndpoint(input.raw("endpoint"));
  if (!endpoint) return { error: ko ? "계정·쿼리·프래그먼트가 없는 HTTPS 주소가 필요합니다. Discord는 전송 방식에서 선택하세요." :
    "Use an HTTPS URL without credentials, a query or a fragment. For Discord, select Discord bot." };
  return { endpoint, credentialRef: input.get("credential") || undefined };
}
