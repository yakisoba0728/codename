import { useState } from "react";
import { useAppContext } from "@/app/AppContext";
import { PartialNote } from "@/components/PartialNote";
import { ProblemCard } from "@/components/ProblemCard";
import { Input } from "@/components/ui/input";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { appChangeCommand, routeScope } from "@/lib/cli";
import { loadRegistries, registryPath } from "../sc02-projects/launch";
import type { AppDetail } from "./app";
import { ApplicationPlanForm, fieldClass, fieldRow, type PlanControls } from "./ApplicationPlanForm";
import { useAppLabels } from "./labels";
import { usePlanLabels } from "./planLabels";
import { selectClass } from "./ResultList";
import { declaredImage, validCommit, validDigest } from "./versions";

/** Registration is a separate review. Never send the credentials, repository
 * URL or signature material used to approve an image in CI. */
export function ArtifactForm({ detail, ...controls }: PlanControls & { detail: AppDetail }) {
  const { t } = useI18n();
  const labels = useAppLabels();
  const copy = usePlanLabels();
  const { client } = useAppContext();
  const { app, versions } = detail;
  const { uid: appId, generation: baseGeneration, org } = app.metadata;
  const image = declaredImage(app.spec.source?.image);
  const accounts = useApi((signal) => loadRegistries(client, org, signal), [client, org]);
  const [registry, setRegistry] = useState("");
  const [digest, setDigest] = useState(image?.pin ?? "");
  const [commit, setCommit] = useState("");
  const choices = accounts.status === "ready" ? accounts.data.items.filter((account) =>
    image ? registryPath(account) === image.repository : app.spec.source?.git && app.spec.build?.registryRef === account.uid,
  ) : [];
  const selected = choices.length === 1 ? choices[0] : choices.find((account) => account.uid === registry);
  const reason = accounts.status === "loading" ? t("app.loading")
    : !choices.length ? copy.registryMissing
    : !selected ? t("environment.launch.problem.registry")
    : !validDigest(digest) ? t("planBox.digestHint")
    : commit && !validCommit(commit) ? labels.invalidCommit
    : [...versions.artifacts.values()].some((row) => row.spec.digest === digest) ? copy.duplicateArtifact : undefined;
  const body = !reason && selected ? {
    baseGeneration, registryRef: selected.uid, digest, ...(commit ? { sourceSha: commit } : {}),
  } : undefined;
  return (
    <ApplicationPlanForm {...controls} title={copy.artifact} reason={reason}
      request={body ? { kind: "artifact", appId, body } : undefined}
      command={body && appChangeCommand(routeScope(controls.scope), appId, baseGeneration,
        { kind: "artifact", registry: body.registryRef, digest, commit: body.sourceSha })}>
      <p className="text-sm text-muted-foreground">{copy.artifactHint}</p>
      {accounts.status === "error" ? (
        <ProblemCard error={accounts.error} onRetry={accounts.reload} headingLevel={3} />
      ) : accounts.status === "ready" && !accounts.data.complete ? <PartialNote>{copy.registryPartial}</PartialNote> : null}
      <label className={fieldClass}>{t("environment.launch.registry")}
        <select className={selectClass} value={selected?.uid ?? ""} disabled={choices.length < 2}
          onChange={(event) => setRegistry(event.currentTarget.value)}>
          {choices.length !== 1 ? <option value="">{t("planBox.choose")}</option> : null}
          {choices.map((row) => <option key={row.uid} value={row.uid}>{row.name} · {registryPath(row)} · {row.uid}</option>)}
        </select>
      </label>
      <div className={fieldRow}>
        <label className={fieldClass}>{t("planBox.digest")}
          <Input className="font-mono" value={digest} placeholder="sha256:…" spellCheck={false}
            onChange={(event) => setDigest(event.currentTarget.value.trim())} />
        </label>
        <label className={fieldClass}>{copy.optionalSha}
          <Input className="font-mono" value={commit} placeholder={t("planBox.commitHint")} spellCheck={false}
            onChange={(event) => setCommit(event.currentTarget.value.trim())} />
        </label>
      </div>
      {image?.pin && digest !== image.pin ? <PartialNote>{copy.differentPin}</PartialNote> : null}
    </ApplicationPlanForm>
  );
}
