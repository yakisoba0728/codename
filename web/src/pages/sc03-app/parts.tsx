// Small presentational parts only SC-03 uses.
import { Ident } from "@/components/Ident";
import { UntrustedText } from "@/components/UntrustedText";
import { Time } from "@/components/Time";
import type { Condition } from "@/api/types";
import { PhaseBadge } from "@/components/PhaseBadge";
import { useI18n } from "@/i18n/I18nProvider";

/** A name or value an app, a user or the runtime controls: always a text node, never markup or a link. */
export function Untrusted({ text, source, mono = false }: { text: string; source: string; mono?: boolean }) {
  // UntrustedText is monospace; names and messages read better (and keep Korean glyphs) in the UI font.
  return (
    <span className={mono ? undefined : "[&>span]:font-sans"}>
      <UntrustedText block={{ untrusted: true, source, text, truncated: false }} />
    </span>
  );
}

/** A revision by name when the list resolved it, else by UID. */
export function RevisionRef({ uid, names }: { uid: string | undefined; names: ReadonlyMap<string, string> }) {
  if (uid === undefined) return <span className="text-muted-foreground">—</span>;
  const name = names.get(uid);
  return name === undefined ? <Ident value={uid} /> : <Untrusted text={name} source="revision" />;
}

/** Conditions as a list; the message is runtime- or app-controlled text. */
export function ConditionList({ conditions }: { conditions: readonly Condition[] }) {
  const { t } = useI18n();
  return (
    <ul className="flex flex-col gap-3">
      {conditions.map((c) => (
        <li key={c.type} className="flex flex-col gap-1 text-sm">
          <div className="flex flex-wrap items-center gap-2">
            <code className="font-mono text-xs">{c.type}</code>
            <PhaseBadge phase={c.status} />
            <code className="font-mono text-xs text-muted-foreground">{c.reason}</code>
            <span className="text-xs text-muted-foreground">
              {t("appDetail.since")} <Time value={c.lastTransitionTime} />
            </span>
          </div>
          {c.message ? <Untrusted text={c.message} source="condition" /> : null}
        </li>
      ))}
    </ul>
  );
}
