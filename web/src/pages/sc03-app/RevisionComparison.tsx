import { useState } from "react";
import { ToneBadge } from "@/components/PhaseBadge";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code, NotObserved } from "@/components/Values";
import { useI18n } from "@/i18n/I18nProvider";
import { useAppLabels } from "./labels";
import { selectClass } from "./ResultList";
import { imageChange, imageDigests, type Versions } from "./versions";

function RevisionDetails({ uid, versions, title }: { uid: string; versions: Versions; title: string }) {
  const { t } = useI18n();
  const labels = useAppLabels();
  const revision = versions.revisions.get(uid);
  const digests = imageDigests(versions, uid);
  return (
    <div className="flex min-w-0 flex-col gap-1 text-xs [overflow-wrap:anywhere]">
      <span className="font-medium text-muted-foreground">{title}</span>
      {revision && revision.metadata.name !== uid ? (
        <UntrustedText text={revision.metadata.name} source="revision" className="text-sm font-medium" />
      ) : null}
      <Code>{uid}</Code>
      {revision ? (
        <>
          <Time value={revision.metadata.createdAt} className="text-muted-foreground" />
          <span className="mt-1 text-muted-foreground">{t("planBox.digest")}</span>
          {digests ? digests.map((digest) => <Code key={digest} className="select-all">{digest}</Code>) : <NotObserved />}
          {revision.spec.sourceSha ? (
            <span><span className="text-muted-foreground">{t("release.sourceSha")} </span><Code>{revision.spec.sourceSha}</Code></span>
          ) : null}
          <span><span className="text-muted-foreground">{t("release.specDigest")} </span><Code>{revision.spec.specDigest}</Code></span>
        </>
      ) : <span className="text-muted-foreground">{labels.missingRevision}</span>}
    </div>
  );
}

/** A deploy can span mixed active versions. A rollback compares only the selected placement. */
export function RevisionComparison({
  versions, active, destination, title,
}: {
  versions: Versions;
  active: readonly string[];
  destination: string;
  title: string;
}) {
  const { t } = useI18n();
  const labels = useAppLabels();
  const [baseline, setBaseline] = useState("");
  const before = active.includes(baseline) ? baseline : active[0];
  const image = imageChange(versions, before, destination);
  const fromSpec = before && versions.revisions.get(before)?.spec.specDigest;
  const toSpec = versions.revisions.get(destination)?.spec.specDigest;
  return (
    <div className="flex min-w-0 flex-col gap-3 rounded-lg border bg-muted/20 p-3">
      {active.length > 1 ? (
        <label className="flex min-w-0 flex-col gap-1 text-sm">
          {labels.baseline}
          <select className={selectClass} value={before} onChange={(e) => setBaseline(e.currentTarget.value)}>
            {active.map((uid) => {
              const name = versions.names.get(uid);
              return <option key={uid} value={uid}>{name && name !== uid ? `${name} · ${uid}` : uid}</option>;
            })}
          </select>
        </label>
      ) : null}
      <div className="grid min-w-0 gap-4 md:grid-cols-2">
        {before ? <RevisionDetails title={t("release.colActive")} uid={before} versions={versions} /> : (
          <span className="text-sm text-muted-foreground">{t("release.colActive")} · <NotObserved /></span>
        )}
        <RevisionDetails title={title} uid={destination} versions={versions} />
      </div>
      <div className="flex flex-wrap gap-2">
        <ToneBadge tone={image === "changed" ? "progress" : "neutral"}>
          {image === "changed" ? labels.imageChanged : image === "same" ? labels.imageSame : labels.imageUnknown}
        </ToneBadge>
        {fromSpec && toSpec ? (
          <ToneBadge tone={fromSpec === toSpec ? "neutral" : "warn"}>
            {fromSpec === toSpec ? labels.specSame : labels.specChanged}
          </ToneBadge>
        ) : null}
      </div>
    </div>
  );
}
