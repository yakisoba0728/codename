import { ClipboardList, type LucideIcon } from "lucide-react";
import { useRef, useState, type ComponentProps, type ReactNode } from "react";
import type { ApiClient } from "@/api/client";
import { ApiError, STABLE_CODE } from "@/api/errors";
import type { ChangePlan } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import { TextField } from "@/components/ActionFields";
import { ImeSafeForm } from "@/components/ImeSafeForm";
import { ProblemCard } from "@/components/ProblemCard";
import { Button } from "@/components/ui/button";
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { usePlanAction, type WriteOptions } from "@/hooks/usePlanAction";
import { useI18n } from "@/i18n/I18nProvider";

export const NAME_PATTERN = "[a-z0-9](?:[a-z0-9\\-]{0,61}[a-z0-9])?";
export const UID_PATTERN = "(?!00000000-0000-0000-0000-000000000000)[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}";

export function NameField({ label, ...props }: Partial<ComponentProps<typeof TextField>>) {
  const ko = useI18n().locale === "ko";
  return (
    <TextField label={label ?? (ko ? "이름" : "Name")} name="name" maxLength={63} pattern={NAME_PATTERN}
      required spellCheck={false} autoCapitalize="none"
      hint={ko ? "영문 소문자와 숫자를 사용하고 중간에 하이픈을 넣을 수 있습니다." : "Use lowercase letters and digits, with optional hyphens between them."}
      {...props} />
  );
}

export function IdField(props: ComponentProps<typeof TextField>) {
  return <TextField required spellCheck={false} autoCapitalize="none" placeholder="xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
    pattern={UID_PATTERN} maxLength={36} {...props} />;
}

export function fields(data: FormData) {
  const get = (name: string) => String(data.get(name) ?? "").trim();
  return {
    get,
    raw: (name: string) => String(data.get(name) ?? ""),
    file: (name: string) => {
      const value = data.get(name);
      return value && typeof value !== "string" ? value : undefined;
    },
    number: (name: string) => Number(get(name)),
    checked: (name: string) => data.has(name),
    all: (name: string) => data.getAll(name).map(String),
  };
}

export type Fields = ReturnType<typeof fields>;

type PlanDialogProps = {
  title: string;
  description: ReactNode;
  children?: ReactNode;
  icon?: LucideIcon;
  target?: string;
  disabled?: boolean;
  destructive?: boolean;
  primary?: boolean;
  sensitive?: boolean;
  validate?: (input: Fields) => string | undefined;
  create: (client: ApiClient, input: Fields, options: WriteOptions) => Promise<ChangePlan>;
};

/** Keep fields and errors scoped to one resource, even when a live list updates. */
export function PlanDialog(props: PlanDialogProps) {
  const { access } = useAppContext();
  const locked = access.writeLockReason || access.restoreLocked || access.upgradeFailureLocked;
  if (locked) return null;
  return <Editor key={props.target ?? props.title} {...props} />;
}

function Editor({ title, description, icon: Icon, disabled, destructive, primary, children, ...props }: PlanDialogProps) {
  const [open, setOpen] = useState(false);
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button type="button" variant={primary ? "default" : "outline"} disabled={disabled} size="sm"
          className={destructive ? "text-destructive" : undefined}>
          {Icon ? <Icon aria-hidden /> : null}{title}
        </Button>
      </DialogTrigger>
      {open ? (
        <DialogContent className="max-h-[90dvh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>{title}</DialogTitle>
            <DialogDescription asChild><div>{description}</div></DialogDescription>
          </DialogHeader>
          <PlanForm {...props} title={title} destructive={destructive} close={() => setOpen(false)}>{children}</PlanForm>
        </DialogContent>
      ) : null}
    </Dialog>
  );
}

function PlanForm({ title, children, create, validate, destructive, sensitive, close }:
  Omit<PlanDialogProps, "description"> & { close: () => void }) {
  const { client } = useAppContext();
  const ko = useI18n().locale === "ko";
  const action = usePlanAction(close);
  const revision = useRef(0);
  const [message, setMessage] = useState<string>();
  return (
    <ImeSafeForm aria-label={title} className="grid min-w-0 gap-4" aria-busy={action.pending}
      onChange={() => {
        revision.current++;
        action.reset();
        setMessage(undefined);
      }}
      onSubmit={(event) => {
        event.preventDefault();
        const form = event.currentTarget;
        if (action.pending || !form.reportValidity()) return;
        const input = fields(new FormData(form));
        const detail = validate?.(input);
        if (detail) {
          setMessage(detail);
          return;
        }
        // Use an edit counter, never the serialized form, as the retry identity.
        void action.submit(String(revision.current), async (options) => {
          try {
            return await create(client, input, options);
          } catch (error) {
            if (!sensitive) throw error;
            // A gateway may echo submitted fields in free-form problem details.
            // Do not keep that response in component state or put it back on screen.
            throw new Error(error instanceof ApiError && error.code && STABLE_CODE.test(error.code) ? error.code : "");
          }
        });
        if (sensitive) {
          for (const field of form.querySelectorAll<HTMLInputElement | HTMLTextAreaElement>("[data-private]")) field.value = "";
        }
      }}>
      <fieldset className="grid min-w-0 gap-4" disabled={action.pending}>{children}</fieldset>
      {message ? <p role="alert" className="text-sm text-destructive">{message}</p> : null}
      {action.error ? sensitive ? (
        <p role="alert" className="text-sm text-destructive">
          {action.error instanceof Error && STABLE_CODE.test(action.error.message) ? action.error.message + " " : ""}
          {ko ? "입력과 현재 상태를 확인하고 값을 다시 입력하세요." : "Check the input and current state, then enter the value again."}
        </p>
      ) : <ProblemCard error={action.error} headingLevel={3} /> : null}
      <p className="text-xs text-muted-foreground">
        {ko ? "검토용 계획만 만듭니다. 대상과 차이를 확인한 후 별도로 적용하세요." :
          "This creates a plan for review. Check the target and differences before applying it separately."}
      </p>
      <DialogFooter>
        <DialogClose asChild><Button type="button" variant="outline">{ko ? "닫기" : "Close"}</Button></DialogClose>
        <Button type="submit" disabled={action.pending} variant={destructive ? "destructive" : "default"}>
          <ClipboardList aria-hidden />
          {action.pending ? (ko ? "계획 생성 중…" : "Creating plan…") : (ko ? "계획 만들기" : "Create plan")}
        </Button>
      </DialogFooter>
    </ImeSafeForm>
  );
}
