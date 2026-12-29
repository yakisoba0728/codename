import { useId, type ComponentProps, type ReactNode } from "react";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useI18n } from "@/i18n/I18nProvider";
import { cn } from "@/lib/utils";

type Description = { label: string; hint?: ReactNode };

export function TextField({ label, hint, ...props }: Description & ComponentProps<"input">) {
  const id = useId();
  return (
    <div className="grid min-w-0 content-start gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      <Input autoComplete="off" {...props} id={id} aria-describedby={hint ? id + "-hint" : undefined} />
      {hint ? <div id={id + "-hint"} className="text-xs text-muted-foreground [overflow-wrap:anywhere]">{hint}</div> : null}
    </div>
  );
}

export function SelectField({ label, hint, className, ...props }: Description & ComponentProps<"select">) {
  const id = useId();
  return (
    <div className="grid min-w-0 content-start gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      <select
        {...props}
        id={id}
        aria-describedby={hint ? id + "-hint" : undefined}
        className={cn("h-9 w-full min-w-0 truncate rounded-md border border-input bg-background px-2 text-sm shadow-xs focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50", className)}
      />
      {hint ? <div id={id + "-hint"} className="text-xs text-muted-foreground">{hint}</div> : null}
    </div>
  );
}

export function CheckField({ label, ...props }: { label: ReactNode } & Omit<ComponentProps<"input">, "type">) {
  const id = useId();
  return (
    <div className="flex items-start gap-2">
      <input {...props} id={id} type="checkbox" className="mt-0.5 size-4 shrink-0 accent-primary" />
      <Label htmlFor={id} className="leading-5">{label}</Label>
    </div>
  );
}

export function TotpField({ value, onChange }: { value: string; onChange: (value: string) => void }) {
  const { locale } = useI18n();
  return (
    <TextField
      label={locale === "ko" ? "인증 앱 코드" : "Authenticator code"}
      name="totp" type="password" inputMode="numeric" autoComplete="one-time-code"
      required maxLength={6} pattern="[0-9]{6}" placeholder="000000"
      className="max-w-48 font-mono tracking-widest"
      value={value} onChange={(e) => onChange(e.target.value)}
      hint={locale === "ko" ? "이번 작업에 사용할 새 6자리 코드를 입력하세요." : "Enter a fresh six-digit code for this action."}
    />
  );
}
