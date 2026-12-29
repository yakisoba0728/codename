import { Ban, Clock3, Users } from "lucide-react";
import { useState } from "react";
import { assertResponse, validId, writesLocked } from "@/api/changes";
import { useAppContext } from "@/app/AppContext";
import { CheckField, TotpField } from "@/components/ActionFields";
import { AsyncContent } from "@/components/AsyncContent";
import { ImeSafeForm } from "@/components/ImeSafeForm";
import { Section, SectionNote } from "@/components/Section";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useApi } from "@/hooks/useApi";
import { useExpiryClock } from "@/hooks/useExpiryClock";
import { withdraw, type Invitation, type IssuedInvitation, type Withdrawal } from "./actions";
import { InvitationForm, InvitationReceipt } from "./Invitations";
import { CurrentRole, IdLine, Pager, Reload, PrivateFailure, useKorean, usePager, usePrivateSubmission } from "./Shared";

export function MembersPanel({ orgId }: { orgId: string }) {
  return <CurrentRole orgId={orgId} role="admin">
    {(org) => <Directory orgId={orgId} name={org.metadata.name} />}
  </CurrentRole>;
}

function Directory({ orgId, name }: { orgId: string; name: string }) {
  const ko = useKorean();
  const [issued, setIssued] = useState<IssuedInvitation>();
  const [version, setVersion] = useState(0);
  const [notice, setNotice] = useState("");
  const refresh = () => setVersion((n) => n + 1);
  const done = (change: Withdrawal) => {
    if (change.kind === "invitation" && issued?.invitation.id === change.invitation.id) setIssued(undefined);
    setNotice(change.kind === "invitation" ? (ko ? "초대를 취소했습니다." : "Invitation canceled.") :
      (ko ? "프로젝트 접근을 회수하고 세션을 종료했습니다." : "Project access revoked and sessions ended."));
    refresh();
  };
  return <div className="grid min-w-0 gap-5">
    <div className="flex flex-wrap items-center gap-2 text-sm">
      <Badge variant="outline">{ko ? "조직 관리자" : "Organization administrator"}</Badge>
      <UntrustedText text={name} source="organization" />
      <IdLine label={ko ? "조직 ID" : "Organization ID"} value={orgId} />
    </div>
    {issued ? <InvitationReceipt orgId={orgId} issued={issued} dismiss={() => setIssued(undefined)} /> :
      <InvitationForm orgId={orgId} onIssued={(value) => { setIssued(value); setNotice(""); refresh(); }} />}
    {notice && <p role="status" className="text-sm">{notice}</p>}
    <MemberRows key={"members:" + version} orgId={orgId} done={done} />
    <InvitationRows key={"invitations:" + version} orgId={orgId} done={done} />
  </div>;
}

interface ListProps {
  orgId: string;
  done: (change: Withdrawal) => void;
}

function MemberRows({ orgId, done }: ListProps) {
  const { client, session } = useAppContext();
  const ko = useKorean();
  const pager = usePager();
  const title = ko ? "구성원과 권한" : "Members and access";
  const state = useApi(async (signal) => {
    const page = await client.get("/api/v1/organizations/{orgId}/members", { path: { orgId }, query: pager.query, signal });
    assertResponse(Array.isArray(page?.items) && page.items.every((row) => validId(row.userRef) &&
      (row.role === "admin" || (row.role === "member" && validId(row.projectRef) && row.access === "read"))));
    return page;
  }, [client, orgId, pager.cursor]);
  return <Section title={title} icon={Users} aside={<Reload onClick={() => { pager.reset(); state.reload(); }} />}>
    <AsyncContent state={state}>{(page) => <>
      {!page.items.length && <SectionNote>{ko ? "구성원이 없습니다." : "No members found."}</SectionNote>}
      <ul className="divide-y">
        {page.items.map((row) => <li key={row.userRef} className="grid min-w-0 gap-2 py-3 first:pt-0">
          <div className="flex flex-wrap items-center gap-2">
            <Badge variant={row.role === "admin" ? "default" : "outline"}>
              {row.role === "admin" ? (ko ? "관리자" : "Administrator") : (ko ? "프로젝트 읽기" : "Project reader")}
            </Badge>
            {row.userRef === session.subjectRef && <span className="text-sm">{ko ? "내 계정" : "You"}</span>}
            {row.revokedAt && <span className="text-sm text-muted-foreground">
              {ko ? "회수됨 " : "Revoked "}<Time value={row.revokedAt} /></span>}
          </div>
          <IdLine label={ko ? "계정 ID" : "Account ID"} value={row.userRef} />
          {row.projectRef && <IdLine label={ko ? "프로젝트 ID" : "Project ID"} value={row.projectRef} />}
          {row.role === "member" && row.userRef !== session.subjectRef && !row.revokedAt && row.generation === 1 &&
            <WithdrawalForm orgId={orgId} choice={{ kind: "membership", member: row }} done={done} />}
        </li>)}
      </ul>
      <Pager pager={pager} next={page.nextPageToken} label={title} />
    </>}</AsyncContent>
  </Section>;
}

function InvitationRows({ orgId, done }: ListProps) {
  const { client } = useAppContext();
  const ko = useKorean();
  const pager = usePager();
  const title = ko ? "초대 기록" : "Invitation history";
  const state = useApi(async (signal) => {
    const page = await client.get("/api/v1/organizations/{orgId}/member-invitations", { path: { orgId }, query: pager.query, signal });
    assertResponse(Array.isArray(page?.items) && page.items.every((row) =>
      validId(row.id) && validId(row.userRef) && validId(row.projectRef) && row.role === "member" && row.access === "read"));
    return page;
  }, [client, orgId, pager.cursor]);
  const now = useExpiryClock(state.status === "ready" ? state.data.items.map((row) => row.expiresAt) : [], false);
  const phases: Record<Invitation["phase"], string> = ko ?
    { Pending: "수락 대기", Accepted: "수락됨", Revoked: "취소됨", Expired: "만료됨" } :
    { Pending: "Pending", Accepted: "Accepted", Revoked: "Canceled", Expired: "Expired" };
  return <Section icon={Clock3} title={title} aside={<Reload onClick={() => { pager.reset(); state.reload(); }} />}>
    <AsyncContent state={state}>{(page) => <>
      {!page.items.length && <SectionNote>{ko ? "발급한 초대가 없습니다." : "No invitations issued."}</SectionNote>}
      <ul className="divide-y">
        {page.items.map((row) => {
          const phase = row.phase === "Pending" && !(Date.parse(row.expiresAt) > now) ? "Expired" : row.phase;
          return <li key={row.id} className="grid min-w-0 gap-2 py-3 first:pt-0">
            <div className="flex flex-wrap items-center gap-2 text-sm">
              <Badge variant="outline">{phases[phase]}</Badge>
              <span className="text-muted-foreground">{ko ? "발급 " : "Issued "}<Time value={row.createdAt} /></span>
              {phase === "Pending" && <span>{ko ? "만료 " : "Expires "}<Time value={row.expiresAt} /></span>}
            </div>
            <IdLine label={ko ? "초대 ID" : "Invitation ID"} value={row.id} />
            <IdLine label={ko ? "계정 ID" : "Account ID"} value={row.userRef} />
            <IdLine label={ko ? "프로젝트 ID" : "Project ID"} value={row.projectRef} />
            {phase === "Pending" && row.generation === 1 &&
              <WithdrawalForm orgId={orgId} choice={{ kind: "invitation", invitation: row }} done={done} />}
          </li>;
        })}
      </ul>
      <Pager pager={pager} next={page.nextPageToken} label={title} />
    </>}</AsyncContent>
  </Section>;
}

function WithdrawalForm({ orgId, choice, done }: ListProps & { choice: Withdrawal }) {
  const ko = useKorean();
  const { client, access, session } = useAppContext();
  const [open, setOpen] = useState(false);
  const [checked, setChecked] = useState(false);
  const [totp, setTotp] = useState("");
  const action = usePrivateSubmission<void>(() => done(choice));
  const removing = choice.kind === "membership";
  const target = removing ? choice.member.userRef : choice.invitation.id;
  const title = removing ? (ko ? "권한 회수" : "Revoke access") : (ko ? "초대 취소" : "Cancel invitation");
  const warning = removing ? (ko ?
    "프로젝트 접근과 모든 로그인 세션이 종료됩니다. 회수한 계정은 이 조직에 다시 초대할 수 없습니다." :
    "This ends project access and all login sessions. This account cannot be invited back to this organization.") :
    (ko ? "아직 사용하지 않은 초대 코드를 무효화합니다." : "Invalidate the unused invitation code.");
  if (writesLocked(access) || !session.mfaVerified) return null;
  if (!open) return <Button type="button" variant="outline" size="sm" className="justify-self-start" onClick={() => setOpen(true)}>
    <Ban aria-hidden />{title}
  </Button>;
  const enabled = checked && /^[0-9]{6}$/.test(totp) && !action.pending;
  return <ImeSafeForm aria-label={title} aria-busy={action.pending} className="grid gap-3 rounded-md border p-3"
    onSubmit={(e) => {
      e.preventDefault(); if (!enabled) return;
      setTotp("");
      void action.submit([orgId, choice.kind, target].join("/"), (options) => withdraw(client, orgId, choice, totp, options));
    }}>
    <fieldset className="grid gap-3" disabled={action.pending}>
      <CheckField required label={warning} checked={checked} onChange={(e) => setChecked(e.target.checked)} />
      <TotpField value={totp} onChange={setTotp} />
    </fieldset>
    <PrivateFailure error={action.error} />
    <div className="flex flex-wrap gap-2">
      <Button type="submit" size="sm" variant="destructive" disabled={!enabled}>{title}</Button>
      <Button type="button" size="sm" variant="outline" disabled={action.pending} onClick={() => {
        setOpen(false); setTotp(""); setChecked(false); action.reset();
      }}>{ko ? "닫기" : "Close"}</Button>
    </div>
  </ImeSafeForm>;
}
