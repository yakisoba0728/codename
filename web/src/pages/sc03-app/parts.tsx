// Small presentational parts only SC-03 uses.
import { useMemo } from "react";
import { Ident } from "@/components/Ident";
import { PartialNote } from "@/components/PartialNote";
import { UntrustedText } from "@/components/UntrustedText";
import { Dash } from "@/components/Values";
import { useI18n } from "@/i18n/I18nProvider";
import { useAppLabels } from "./labels";
import { selectClass } from "./ResultList";
import { imageDigests, type Versions } from "./versions";

/** A revision by name when the list resolved it, else by UID. */
export function RevisionRef({ uid, names }: { uid: string | undefined; names: ReadonlyMap<string, string> }) {
  if (uid === undefined) return <Dash />;
  const name = names.get(uid);
  return !name || name === uid ? <Ident value={uid} /> : <UntrustedText text={name} source="revision" />;
}

/** Keep the release's requested revision and its actual image on the same line of the table. */
export function VersionStamp({ uid, versions }: { uid: string | undefined; versions: Versions }) {
  const { t } = useI18n();
  if (!uid) return <Dash />;
  const digests = imageDigests(versions, uid);
  return (
    <span className="flex min-w-0 flex-col items-start gap-1">
      <RevisionRef uid={uid} names={versions.names} />
      {digests?.map((digest) => (
        <span key={digest} className="text-xs text-muted-foreground">
          <span className="sr-only">{t("planBox.digest")} </span>
          <Ident value={digest} className="max-w-[22ch] text-xs" />
        </span>
      ))}
    </span>
  );
}

export function VersionNotes({ versions }: { versions: Versions }) {
  const { t } = useI18n();
  const labels = useAppLabels();
  return (
    <>
      {versions.revisionCoverage === "unavailable" ? <PartialNote>{t("appDetail.revisionsUnavailable")}</PartialNote> : null}
      {versions.revisionCoverage === "partial" ? <PartialNote>{labels.partialRevisions}</PartialNote> : null}
      {versions.artifactCoverage === "unavailable" && versions.revisions.size > 0 ? <PartialNote>{labels.missingImages}</PartialNote> : null}
      {versions.artifactCoverage === "partial" ? <PartialNote>{labels.partialImages}</PartialNote> : null}
    </>
  );
}

/** Reuse app-scoped digests for deployment and for pinning a declaration. */
export function ImagePicker({ versions, digest, onChange }: {
  versions: Versions; digest: string; onChange: (value: string) => void;
}) {
  const labels = useAppLabels();
  const images = useMemo(() => new Map([...versions.artifacts.values()].map((image) => [image.spec.digest, image])), [versions]);
  if (!images.size) return null;
  return (
    <label className="flex min-w-0 flex-col gap-1.5 text-sm font-medium">
      {labels.registered}
      <select className={selectClass} value={images.has(digest) ? digest : ""} onChange={(e) => onChange(e.currentTarget.value)}>
        <option value="">{labels.manual}</option>
        {[...images.values()].map(({ spec }) => (
          <option key={spec.digest} value={spec.digest}>{spec.digest} · {spec.platforms.join(", ")}</option>
        ))}
      </select>
    </label>
  );
}
