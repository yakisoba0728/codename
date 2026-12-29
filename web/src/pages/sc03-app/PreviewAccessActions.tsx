import { ExternalLink, LockKeyhole, RefreshCw } from "lucide-react";
import { useEffect, useState } from "react";
import { writesLocked } from "@/api/changes";
import { ApiError } from "@/api/errors";
import { validFactor, type ActionFactor } from "@/api/passkeys";
import { useAppContext } from "@/app/AppContext";
import { ActionFactorField } from "@/components/ActionFactorField";
import { CheckField, SelectField } from "@/components/ActionFields";
import { CopyButton } from "@/components/CopyButton";
import { ImeSafeForm } from "@/components/ImeSafeForm";
import { Time } from "@/components/Time";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { useApi } from "@/hooks/useApi";
import { useExpiryClock } from "@/hooks/useExpiryClock";
import { useSubmission } from "@/hooks/usePlanAction";
import { useI18n } from "@/i18n/I18nProvider";
import {
  changePreviewAccess, eligiblePreview, loadPreviewAccess, trustedManagement,
  type AccessTarget, type IssuedLink, type LinkInfo, type PreviewProps, type PreviewReceipt, type PreviewRequest,
} from "./previewAccess";

export function PreviewAccessActions(props: PreviewProps) {
  const { scope, candidate, groupId } = props;
  const now = useExpiryClock(candidate.expiresAt ? [candidate.expiresAt] : [], false);
  if (!eligiblePreview(props, now)) return null;
  const key = [props.reader, scope.org, scope.project, scope.env, scope.app, groupId, candidate.number, candidate.generation,
    candidate.headSha, candidate.applicationRef, candidate.environmentRef, candidate.expiresAt].join("/");
  return <PreviewDialog key={key} {...props} />;
}

function PreviewDialog(props: PreviewProps) {
  const ko = useI18n().locale === "ko";
  const [open, setOpen] = useState(false);
  const { access } = useAppContext();
  const { candidate } = props;
  const title = ko ? `PR #${candidate.number} 미리보기 접속` : `Preview access for PR #${candidate.number}`;
  useEffect(() => {
    const hide = () => setOpen(false);
    window.addEventListener("pagehide", hide);
    return () => window.removeEventListener("pagehide", hide);
  }, []);
  return <Dialog open={open} onOpenChange={setOpen}>
    <DialogTrigger asChild>
      <Button type="button" variant="outline" size="sm" aria-label={title}>
        <LockKeyhole aria-hidden />{props.reader ? title : ko ? "접속 및 공유" : "Access and sharing"}
      </Button>
    </DialogTrigger>
    {open && <DialogContent className="max-h-[90dvh] overflow-y-auto">
      <DialogHeader>
        <DialogTitle>{title}</DialogTitle>
        <DialogDescription>
          {ko ? `${candidate.generation}세대 · ` : `Generation ${candidate.generation} · `}
          <code className="break-all">{candidate.headSha}</code>
        </DialogDescription>
      </DialogHeader>
      {trustedManagement(access.managementOrigin, window.location.origin) ?
        <AccessPanel {...props} /> :
        <p role="alert" className="text-sm">{ko ? "설치 시 등록한 HTTPS 관리 주소에서 다시 여세요." :
          "Open this page at the configured HTTPS management origin."}</p>}
      <PreviewCommands {...props} />
      <Button type="button" variant="outline" onClick={() => setOpen(false)}>{ko ? "닫기" : "Close"}</Button>
    </DialogContent>}
  </Dialog>;
}

function AccessPanel(props: PreviewProps) {
  const ko = useI18n().locale === "ko";
  const { client, access } = useAppContext();
  const state = useApi((signal) => loadPreviewAccess(client, props, access.managementOrigin, signal), [client, access.managementOrigin]);
  const [link, setLink] = useState<IssuedLink>();
  const [revoked, setRevoked] = useState(false);
  const issued = (result: PreviewReceipt) => {
    if (result.kind === "open") {
      window.location.assign(result.url);
      return;
    }
    setRevoked(result.kind === "revoke");
    setLink(result.kind === "share" ? result.link : undefined);
    state.reload();
  };
  return <div className="grid min-w-0 gap-3 text-sm">
    {link && <LinkReceipt link={link} hide={() => setLink(undefined)} />}
    {revoked && <p role="status" className="text-success">{ko ?
      "공유 링크를 회수했습니다. 해당 링크로 연 세션과 연결은 60초 안에 종료됩니다." :
      "Link revoked. Its active sessions and connections end within 60 seconds."}</p>}
    {state.status === "loading" && <p role="status">{ko ? "현재 배포와 접속 권한 확인 중…" : "Checking deployment and access…"}</p>}
    {state.status === "error" && <>
      <p role="alert">{ko ?
        "이 세대의 접속을 확인하지 못했습니다. 프로젝트 권한, 전용 에지 설정과 배포 상태를 확인하세요." :
        "Access is unavailable for this generation. Check your project access, dedicated edge configuration and deployment."}</p>
      <Button type="button" size="sm" variant="outline" onClick={state.reload}><RefreshCw aria-hidden />{ko ? "다시 확인" : "Retry"}</Button>
    </>}
    {state.status === "ready" && !link && <AccessControls {...props} target={state.data} done={issued} reload={state.reload} />}
  </div>;
}

function LinkReceipt({ link, hide }: { link: IssuedLink; hide: () => void }) {
  const ko = useI18n().locale === "ko";
  const now = useExpiryClock([link.expiresAt], false);
  const expired = now >= Date.parse(link.expiresAt);
  useEffect(() => { if (expired) hide(); }, [expired, hide]);
  if (expired) return null;
  return <div className="grid min-w-0 gap-2 rounded-md border p-3">
    <p role="status" className="font-medium">{ko ? "공유 링크를 발급했습니다. 지금만 복사할 수 있습니다." :
      "Link created. This is the only time you can copy it."}</p>
    <p>{ko ? "만료 " : "Expires "}<Time value={link.expiresAt} /> · <code className="break-all">{link.id}</code></p>
    <CopyButton text={link.url} showLabel label={ko ? "공유 링크 복사" : "Copy share link"} />
    <Button type="button" variant="outline" size="sm" onClick={hide}>{ko ? "링크 숨기고 목록 보기" : "Hide link and view access"}</Button>
  </div>;
}

interface Controls extends PreviewProps {
  target: AccessTarget;
  done: (result: PreviewReceipt) => void;
  reload: () => void;
}

function AccessControls({ target, done, reload, ...props }: Controls) {
  const { client, access } = useAppContext();
  const ko = useI18n().locale === "ko";
  const locked = writesLocked(access);
  const [change, setChange] = useState<"share" | LinkInfo>();
  const action = useSubmission<PreviewReceipt>(done);
  const now = useExpiryClock(target.links.map((row) => row.expiresAt), false);
  const links = target.links.filter((row) => Date.parse(row.expiresAt) > now);
  const send = (request: PreviewRequest) => {
    const identity = request.kind === "share" ? "share/" + request.ttlSeconds :
      request.kind === "revoke" ? "revoke/" + request.id : "open";
    void action.submit(identity, async (options) => {
      try {
        return await changePreviewAccess(client, props, target, request, options);
      } catch (error) {
        throw new Error(error instanceof ApiError && /^E-[A-Z]+-[0-9]{3}$/.test(error.code ?? "") ? error.code : "");
      }
    });
  };
  return <>
    <div className="grid min-w-0 gap-1 rounded-md bg-muted/50 p-3">
      <code className="break-all text-sm">{target.host}</code>
      <p className="text-xs text-muted-foreground">{ko ? "미리보기 만료 " : "Preview expires "}<Time value={target.expiresAt} /></p>
    </div>
    {!change ? <>
      <p>{ko ? "이 탭에서 1회용 코드로 엽니다. 멤버 세션은 최대 12시간이며 미리보기가 끝나면 함께 종료됩니다." :
        "Open in this tab with a one-use code. Your session lasts up to 12 hours and ends when the preview expires."}</p>
      <div className="flex flex-wrap gap-2">
        <Button type="button" size="sm" disabled={locked || action.pending} onClick={() => send({ kind: "open" })}>
          <ExternalLink aria-hidden />{ko ? "미리보기 열기" : "Open preview"}
        </Button>
        {target.canShare && <Button type="button" size="sm" variant="outline" disabled={locked || action.pending}
          onClick={() => { action.reset(); setChange("share"); }}>{ko ? "공유 링크 만들기" : "Create share link"}</Button>}
      </div>
      {target.canShare && <>
        <h3 className="font-medium">{ko ? "유효한 공유 링크" : "Active share links"} ({links.length})</h3>
        {links.length > 0 && <ul className="divide-y">
          {links.map((row) => <li key={row.id} className="flex flex-wrap items-center justify-between gap-2 py-2">
            <div className="grid min-w-0 gap-1"><code className="break-all text-xs">{row.id}</code>
              <span className="text-xs">{ko ? "만료 " : "Expires "}<Time value={row.expiresAt} /></span></div>
            <Button type="button" variant="outline" className="text-destructive" size="sm" disabled={action.pending}
              aria-label={(ko ? "공유 링크 회수 " : "Revoke share link ") + row.id}
              onClick={() => { action.reset(); setChange(row); }}>{ko ? "회수" : "Revoke"}</Button>
          </li>)}
        </ul>}
      </>}
    </> : <ShareChange change={change} send={send} pending={action.pending} now={now} locked={locked}
      cancel={() => { action.reset(); setChange(undefined); }} />}
    {locked && <p role="status">{ko ? "쓰기 잠금 중에는 새 접속을 발급할 수 없습니다." :
      "New access cannot be issued during a write lock."}</p>}
    {action.pending && <p role="status">{ko ? "접속 권한 확인 중…" : "Checking access…"}</p>}
    {!!action.error && <p role="alert" className="text-destructive">{action.error instanceof Error && action.error.message === "E-AUTH-005" ?
      (ko ? "이미 발급한 코드는 다시 표시할 수 없습니다. 목록을 새로 고치고 잃어버린 공유 링크를 회수하세요." :
        "Issued codes cannot be shown again. Refresh the list and revoke any lost share link.") :
      (ko ? "요청을 완료하지 못했습니다. 배포, 에지 서명 상태와 인증을 확인하고 목록을 새로 고치세요." :
        "Request failed. Check deployment, signed edge status and authentication, then refresh.")}</p>}
    {!action.pending && (!change || !!action.error) && <Button type="button" size="sm" variant="ghost" onClick={reload}>
      <RefreshCw aria-hidden />{ko ? "접속 목록 새로 고침" : "Refresh access"}
    </Button>}
  </>;
}

function ShareChange({ change, send, pending, cancel, now, locked }: {
  change: "share" | LinkInfo; send: (request: PreviewRequest) => void;
  pending: boolean; cancel: () => void; now: number; locked: boolean;
}) {
  const ko = useI18n().locale === "ko";
  const [ttl, setTtl] = useState("3600");
  const [checked, setChecked] = useState(false);
  const [factor, setFactor] = useState<ActionFactor>("");
  const share = change === "share";
  const valid = checked && validFactor(factor) && !pending && (share ? !locked : Date.parse(change.expiresAt) > now);
  return <ImeSafeForm onSubmit={(event) => {
    event.preventDefault();
    if (!valid) return;
    send(share ? { kind: "share", ttlSeconds: Number(ttl), factor } : { kind: "revoke", id: change.id, factor });
    setFactor("");
  }}>
    <fieldset className="grid min-w-0 gap-3" disabled={pending}>
      {share ? <SelectField label={ko ? "공유 시간" : "Link lifetime"} value={ttl} onChange={(e) => setTtl(e.target.value)}
        hint={ko ? "미리보기가 먼저 끝나면 링크도 만료됩니다." : "The link expires earlier if the preview ends."}>
        <option value="900">{ko ? "15분" : "15 minutes"}</option>
        <option value="3600">{ko ? "1시간" : "1 hour"}</option>
        <option value="86400">{ko ? "하루" : "1 day"}</option>
        <option value="604800">{ko ? "7일" : "7 days"}</option>
      </SelectField> : <code className="break-all">{change.id}</code>}
      <CheckField checked={checked} onChange={(e) => setChecked(e.target.checked)}
        label={share ? (ko ? "링크를 가진 사람은 로그인 없이 이 세대에 접속할 수 있음을 확인합니다." :
          "Anyone with this link can access this generation without signing in.") :
          (ko ? "이 링크를 회수하고 60초 안에 기존 연결도 종료합니다." : "Revoke this link and end existing connections within 60 seconds.")} />
      <ActionFactorField value={factor} onChange={setFactor} />
      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={!valid} size="sm" variant={share ? "default" : "destructive"}>
          {share ? (ko ? "링크 발급" : "Issue link") : (ko ? "링크 회수" : "Confirm revocation")}
        </Button>
        <Button type="button" variant="outline" size="sm" onClick={cancel}>{ko ? "취소" : "Cancel"}</Button>
      </div>
    </fieldset>
  </ImeSafeForm>;
}

function PreviewCommands({ scope, groupId, candidate }: PreviewProps) {
  const ko = useI18n().locale === "ko";
  const args = `--org-id ${scope.org} --project-id ${scope.project} --preview-group-id ${groupId}`;
  const status = `codename preview status ${args}`;
  const open = `codename preview open ${args} --number ${candidate.number} --generation ${candidate.generation} --head-sha ${candidate.headSha} --link-file preview.url`;
  return <details className="min-w-0 text-xs">
    <summary className="cursor-pointer text-muted-foreground">{ko ? "CLI로 접속" : "Access with the CLI"}</summary>
    <p className="mt-2">{ko ? "새 보호 파일의 URL은 60초 안에 한 번만 열 수 있습니다." :
      "The URL in the new private file can be used once within 60 seconds."}</p>
    {[status, open].map((command) => <div key={command} className="mt-2 flex min-w-0 items-start gap-1">
      <code className="min-w-0 flex-1 break-all">{command}</code>
      <CopyButton text={command} label={ko ? "CLI 명령 복사" : "Copy CLI command"} />
    </div>)}
  </details>;
}
