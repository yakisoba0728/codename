import type { ReactNode } from "react";
import { Ident } from "@/components/Ident";
import { TextLink } from "@/components/TextLink";
import { UntrustedText } from "@/components/UntrustedText";
import { useI18n } from "@/i18n/I18nProvider";
import { cn } from "@/lib/utils";
import type { RouteRef } from "@/router/routes";

/**
 * An object the API references only by UID (a server, a placement group, a
 * target): its name when a lookup found one, with the UID under it (whole in
 * the DOM and in the tooltip, so it can be copied). Without a name only the
 * UID is shown. `to` links the name, or the UID when there is no name.
 */
export function NamedRef({
  uid,
  name,
  source,
  to,
  inline = false,
  className,
}: {
  uid: string | undefined;
  name: string | undefined;
  /** What kind of object the name is (server, group, target), for the untrusted-text source. */
  source: string;
  to?: RouteRef | undefined;
  /** Name and UID side by side (wrapping) instead of one above the other, for a row of labelled values. */
  inline?: boolean;
  className?: string;
}) {
  if (uid === undefined) return <span className="text-muted-foreground">—</span>;
  if (name === undefined) {
    return to ? (
      <TextLink to={to}>
        <Ident value={uid} />
      </TextLink>
    ) : (
      <Ident value={uid} />
    );
  }
  const label: ReactNode = <UntrustedText text={name} source={source} />;
  return (
    <span className={cn("flex min-w-0 gap-0.5", inline ? "flex-row flex-wrap items-baseline gap-x-2" : "flex-col", className)}>
      {to ? (
        <TextLink to={to} className="font-medium">
          {label}
        </TextLink>
      ) : (
        <span className="font-medium">{label}</span>
      )}
      <Ident value={uid} className="text-xs text-muted-foreground" />
    </span>
  );
}

/**
 * A placement the API gives only as a UID (ReleaseSpec.placementRefs,
 * AssignmentSpec.placementRef): the contract has no placement name to show,
 * so the label is neutral and the UID is shortened visually (whole in the DOM).
 */
export function PlacementRef({ uid, className }: { uid: string; className?: string }) {
  const { t } = useI18n();
  return (
    <span className={cn("inline-flex items-baseline gap-1.5", className)}>
      <span className="text-sm text-muted-foreground">{t("app.placement")}</span>
      <Ident value={uid} className="max-w-[12ch]" />
    </span>
  );
}
