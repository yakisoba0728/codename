import { Eye, EyeOff, MailPlus, TicketCheck } from "lucide-react";
import { useEffect, useState } from "react";
import { assertResponse, validId, writesLocked } from "@/api/changes";
import type { Project } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import { CheckField, SelectField, TextField, TotpField } from "@/components/ActionFields";
import { AsyncContent } from "@/components/AsyncContent";
import { ImeSafeForm } from "@/components/ImeSafeForm";
import { Section, SectionNote } from "@/components/Section";
import { Time } from "@/components/Time";
import { Button } from "@/components/ui/button";
import { useApi } from "@/hooks/useApi";
import { useExpiryClock } from "@/hooks/useExpiryClock";
import { acceptInvitation, issueInvitation, validCode, validGeneration, type IssuedInvitation } from "./actions";
import { IdLine, Pager, PrivateFailure, Reload, useKorean, usePager, usePrivateSubmission } from "./Shared";

const uuid = (value: string) => value.trim().toLowerCase();
const validTotp = (value: string) => /^[0-9]{6}$/.test(value);
const idHint = (value: string, ko: boolean) => value && !validId(value) ?
  (ko ? "올바른 UUID를 입력하세요." : "Enter a valid UUID.") : undefined;

export function AcceptInvitationPanel() {
  const { session } = useAppContext();
  return <AcceptanceForm key={session.subjectRef} />;
}

function AcceptanceForm() {
  const ko = useKorean();
  const { client, session, signOut, access } = useAppContext();
  const [orgId, setOrgId] = useState("");
  const [project, setProject] = useState("");
  const [invitation, setInvitation] = useState("");
  const [token, setToken] = useState("");
  const [edit, setEdit] = useState(0);
  const [totp, setTotp] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const [accepted, setAccepted] = useState(false);
  const action = usePrivateSubmission<void>(() => { setAccepted(true); signOut(); });
  const title = ko ? "초대 수락" : "Accept invitation";
  const locked = writesLocked(access) || !session.mfaVerified;
  const enabled = !locked && !action.pending && !accepted && validId(orgId) && validId(project) && validId(invitation) &&
    validCode(token) && validTotp(totp) && confirmed && validId(session.subjectRef);
  const change = (set: (value: string) => void, value: string) => {
    set(uuid(value)); setConfirmed(false); setTotp(""); action.reset();
  };
  return <Section icon={TicketCheck} title={title} description={ko ?
    "이 계정에 발급된 10분짜리 초대만 수락할 수 있습니다. 관리자에게 아래 계정 ID를 전달하세요." :
    "Use a 10-minute invitation issued for this account. Give your administrator the account ID below."}>
    <IdLine label={ko ? "내 계정 ID" : "My account ID"} value={session.subjectRef} />
    {accepted ? <p role="status" className="mt-4 text-sm">
      {ko ? "수락했습니다. 다시 로그인하면 프로젝트가 표시됩니다." : "Invitation accepted. Sign in again to see the project."}
    </p> : <ImeSafeForm aria-label={title} className="mt-4 grid gap-4" aria-busy={action.pending} onSubmit={(e) => {
      e.preventDefault();
      if (!enabled) return;
      const input = { orgId, invitationId: invitation, projectRef: project, userRef: session.subjectRef, token };
      setToken(""); setTotp(""); setConfirmed(false);
      void action.submit([orgId, project, invitation, edit].join("/"), (options) => acceptInvitation(client, input, totp, options));
    }}>
      <fieldset className="grid min-w-0 gap-4 sm:grid-cols-2" disabled={locked || action.pending}>
        <TextField required label={ko ? "조직 ID" : "Organization ID"} value={orgId} hint={idHint(orgId, ko)}
          onChange={(e) => change(setOrgId, e.target.value)} spellCheck={false} />
        <TextField required label={ko ? "프로젝트 ID" : "Project ID"} value={project} hint={idHint(project, ko)}
          onChange={(e) => change(setProject, e.target.value)} spellCheck={false} />
        <TextField required label={ko ? "초대 ID" : "Invitation ID"} value={invitation} hint={idHint(invitation, ko)}
          onChange={(e) => change(setInvitation, e.target.value)} spellCheck={false} />
        <TextField required data-private label={ko ? "일회용 초대 코드" : "One-time invitation code"} type="password"
          hint={token && !validCode(token) ? (ko ? "초대 코드 전체를 붙여넣으세요." : "Paste the complete invitation code.") : undefined}
          value={token} autoComplete="off" spellCheck={false} onChange={(e) => {
            setToken(e.target.value.trim()); setEdit((n) => n + 1); setConfirmed(false); setTotp(""); action.reset();
          }} />
        <TotpField value={totp} onChange={setTotp} />
        <CheckField required checked={confirmed} onChange={(e) => setConfirmed(e.target.checked)} label={ko ?
          "이 프로젝트를 읽기 전용으로 사용하며 수락하면 내 모든 세션이 종료되는 것을 확인했습니다." :
          "I accept read-only access to this project and understand that all my sessions will end."} />
      </fieldset>
      {locked && <SectionNote>{ko ? "현재 세션에서는 초대를 수락할 수 없습니다." : "This session cannot accept invitations right now."}</SectionNote>}
      <PrivateFailure error={action.error} />
      <Button type="submit" disabled={!enabled} className="justify-self-start">{title}</Button>
    </ImeSafeForm>}
  </Section>;
}

export function InvitationForm({ orgId, onIssued }: { orgId: string; onIssued: (issued: IssuedInvitation) => void }) {
  const { client, session, access } = useAppContext();
  const ko = useKorean();
  const pager = usePager();
  const [user, setUser] = useState("");
  const [projectId, setProjectId] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const [totp, setTotp] = useState("");
  const action = usePrivateSubmission<IssuedInvitation>(onIssued);
  const projects = useApi(async (signal) => {
    const page = await client.get("/api/v1/organizations/{orgId}/projects", { path: { orgId }, query: pager.query, signal });
    assertResponse(Array.isArray(page?.items) && page.items.every((p) => p.kind === "Project" && p.metadata.org === orgId &&
      validId(p.metadata.uid) && validGeneration(p.metadata.generation)));
    return page;
  }, [client, orgId, pager.cursor]);
  const title = ko ? "읽기 전용으로 초대" : "Invite a project reader";
  const blocked = writesLocked(access) || !session.mfaVerified;
  const select = (id: string) => { setProjectId(id); setConfirmed(false); setTotp(""); action.reset(); };
  const submit = (project: Project) => {
    setTotp(""); setConfirmed(false);
    void action.submit([orgId, user, projectId, project.metadata.generation].join("/"),
      (options) => issueInvitation(client, orgId, project, user, totp, options));
  };
  return <Section icon={MailPlus} title={title} description={ko ?
    "등록된 계정에 한 프로젝트와 그 안의 환경·앱 조회만 허용합니다. 이메일은 발송되지 않습니다." :
    "Give an existing account read access to one project, its environments and apps. No email is sent."}>
    <AsyncContent state={projects}>{(page) => {
      const selected = page.items.find((p) => p.metadata.uid === projectId);
      const enabled = !blocked && !action.pending && selected && validId(user) && user !== session.subjectRef && confirmed && validTotp(totp);
      return <ImeSafeForm aria-label={title} aria-busy={action.pending} className="grid gap-4" onSubmit={(e) => {
        e.preventDefault(); if (enabled && selected) submit(selected);
      }}>
        <fieldset disabled={blocked || action.pending} className="grid min-w-0 gap-4">
          <div className="grid gap-4 md:grid-cols-2">
            <TextField required label={ko ? "초대할 계정 ID" : "Recipient account ID"} spellCheck={false} value={user}
              hint={idHint(user, ko) ?? (user === session.subjectRef ?
                (ko ? "자신을 초대할 수 없습니다." : "You cannot invite yourself.") :
                (ko ? "초대받는 사람의 계정 UUID를 확인하세요." : "Confirm the account UUID with the recipient."))}
              onChange={(e) => { setUser(uuid(e.target.value)); setConfirmed(false); setTotp(""); action.reset(); }} />
            <SelectField required label={ko ? "프로젝트" : "Project"} value={projectId} onChange={(e) => select(e.target.value)}>
              <option value="">{ko ? "프로젝트 선택" : "Choose a project"}</option>
              {page.items.map(({ metadata }) => <option key={metadata.uid} value={metadata.uid}>{metadata.name}</option>)}
            </SelectField>
          </div>
          {!page.items.length && <SectionNote>{ko ? "초대할 프로젝트가 없습니다." : "No project is available."}</SectionNote>}
          <div className="flex flex-wrap items-center gap-2">
            <Reload onClick={() => { select(""); projects.reload(); }} />
            <Pager label={ko ? "프로젝트 페이지" : "Project pages"} pager={pager} next={page.nextPageToken} onMove={() => select("")} />
          </div>
          {selected && <IdLine label={(ko ? "프로젝트 · 세대 " : "Project · generation ") + selected.metadata.generation} value={projectId} />}
          <CheckField required checked={confirmed} onChange={(e) => setConfirmed(e.target.checked)}
            label={ko ? "대상 계정과 프로젝트, 읽기 전용 범위를 확인했습니다." : "I verified the recipient, project and read-only access."} />
          <TotpField value={totp} onChange={setTotp} />
        </fieldset>
        {blocked && <SectionNote>{ko ? "지금은 초대를 발급할 수 없습니다." : "Invitations are currently unavailable."}</SectionNote>}
        <PrivateFailure error={action.error} />
        <Button type="submit" disabled={!enabled} className="justify-self-start">{ko ? "초대 코드 발급" : "Issue invitation"}</Button>
      </ImeSafeForm>;
    }}</AsyncContent>
  </Section>;
}

export function InvitationReceipt({ orgId, issued, dismiss }: {
  orgId: string; issued: IssuedInvitation; dismiss: () => void;
}) {
  const { invitation, token } = issued;
  const ko = useKorean();
  const [show, setShow] = useState(false);
  const expired = useExpiryClock([invitation.expiresAt], false) >= Date.parse(invitation.expiresAt);
  useEffect(() => {
    const hide = () => { if (document.hidden) setShow(false); };
    document.addEventListener("visibilitychange", hide);
    return () => document.removeEventListener("visibilitychange", hide);
  }, []);
  useEffect(() => { if (expired) dismiss(); }, [dismiss, expired]);
  if (expired) return null;
  return <Section icon={MailPlus} title={ko ? "초대 코드가 발급됐습니다" : "Invitation issued"}
    description={ko ? "아래 세 ID와 코드를 수신자에게 비공개로 전달하세요. 닫으면 코드는 다시 볼 수 없습니다." :
      "Privately share the three IDs and code below with the recipient. Closing this view discards the code."}>
    <div className="grid gap-3">
      <IdLine label={ko ? "조직 ID" : "Organization ID"} value={orgId} />
      <IdLine label={ko ? "프로젝트 ID" : "Project ID"} value={invitation.projectRef} />
      <IdLine label={ko ? "초대 ID" : "Invitation ID"} value={invitation.id} />
      <p className="text-sm">{ko ? "만료 " : "Expires "}<Time value={invitation.expiresAt} /></p>
      <TextField label={ko ? "일회용 초대 코드" : "One-time invitation code"} type={show ? "text" : "password"}
        readOnly data-private value={token} spellCheck={false} onFocus={(e) => e.target.select()} className="font-mono" />
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="outline" onClick={() => setShow(!show)}>
          {show ? <EyeOff aria-hidden /> : <Eye aria-hidden />}{show ? (ko ? "코드 숨기기" : "Hide code") : (ko ? "코드 보기" : "Show code")}
        </Button>
        <Button type="button" onClick={dismiss}>{ko ? "전달 후 닫기" : "Done sharing"}</Button>
      </div>
    </div>
  </Section>;
}
