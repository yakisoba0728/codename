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
 * A placement given as a UID (ReleaseSpec.placementRefs,
 * AssignmentSpec.placementRef). With its declared name
 * (ApplicationStatus.placements) it reads like any named reference. Without
 * one (the app no longer declares it, or the app could not be read) the label
 * is neutral and the UID is shortened visually (whole in the DOM).
 */
export function PlacementRef({ uid, name, className }: { uid: string; name?: string | undefined; className?: string }) {
  const { t } = useI18n();
  if (name !== undefined) return <NamedRef uid={uid} name={name} source="placement" {...(className ? { className } : {})} />;
  return (
    <span className={cn("inline-flex max-w-full min-w-0 flex-wrap items-baseline gap-x-1.5 gap-y-0.5", className)}>
      <span className="text-sm text-muted-foreground">{t("app.placement")}</span>
      <Ident value={uid} className="max-w-[12ch]" />
    </span>
  );
}
