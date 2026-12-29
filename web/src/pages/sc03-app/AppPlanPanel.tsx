import { ClipboardList } from "lucide-react";
import { useLayoutEffect, useRef, useState } from "react";
import { writesLocked } from "@/api/changes";
import { useAppContext } from "@/app/AppContext";
import { RefreshButton } from "@/components/RefreshButton";
import { Section } from "@/components/Section";
import { Button } from "@/components/ui/button";
import { useI18n } from "@/i18n/I18nProvider";
import type { AppDetail, AppScope } from "./app";
import { PlanWarning, type PlanControls } from "./ApplicationPlanForm";
import { ArtifactForm } from "./ArtifactForm";
import { DeployForm } from "./DeployForm";
import { useAppLabels } from "./labels";
import { applicationIssue, dockerLifecycle, scalableTargets, type PlanPlacement } from "./plan";
import { usePlanLabels } from "./planLabels";
import { RollbackForm } from "./RollbackForm";
import { ArchiveForm, RestartForm, ScaleForm } from "./RuntimeForms";
import { SpecForm } from "./SpecForm";
import { validRef } from "./versions";

type Action = "deploy" | "scale" | "restart" | "rollback" | "artifact" | "edit" | "archive";

interface Props {
  detail: AppDetail;
  params: AppScope;
  placements: readonly PlanPlacement[] | undefined;
  reload: () => void;
}

export function AppPlanPanel({ detail, params, placements, reload }: Props) {
  const { t, formatNumber } = useI18n();
  const { access } = useAppContext();
  const labels = useAppLabels();
  const copy = usePlanLabels();
  const { app, versions } = detail;
  const single = placements?.length === 1 ? placements[0] : undefined;
  const mode = single && dockerLifecycle(detail, single);
  const initial = mode && mode !== "stop" ? "scale" : "deploy";
  const [action, setAction] = useState<Action>(initial);
  const [reset, setReset] = useState(0);
  const selectedButton = useRef<HTMLButtonElement>(null);
  const restoreFocus = useRef(false);
  useLayoutEffect(() => {
    if (restoreFocus.current) selectedButton.current?.focus();
    restoreFocus.current = false;
  }, [action, reset]);

  if (writesLocked(access)) return <PlanWarning>{t("planBox.locked")}</PlanWarning>;
  const issue = applicationIssue(app, params);
  const running = placements?.filter((p) => p.replicas > 0 && validRef(p.state?.activeRevision)) ?? [];
  const destinations = placements?.flatMap(({ ref, state, replicas }) => state?.rollbackRevision && replicas > 0
    ? [{ placement: ref, revision: state.rollbackRevision, active: state.activeRevision }] : []) ?? [];
  const actions: { value: Action; label: string }[] = [
    { value: "deploy", label: t("planBox.deploy") },
    { value: "scale", label: t("planBox.scale") },
  ];
  if (running.length) actions.push({ value: "restart", label: t("planBox.restart") });
  if (destinations.length) actions.push({ value: "rollback", label: t("planBox.rollback") });
  actions.push({ value: "artifact", label: copy.artifact }, { value: "edit", label: copy.edit }, { value: "archive", label: copy.archive });

  const controls: PlanControls = {
    scope: params,
    reload,
    onCancel() {
      restoreFocus.current = true;
      setAction(initial);
      setReset((n) => n + 1);
    },
    actions: (
      <div role="group" aria-label={t("planBox.action")} className="flex flex-wrap gap-1.5">
        {actions.map(({ value, label }) => (
          <Button key={value} ref={value === action ? selectedButton : undefined} size="sm" type="button"
            variant={value === action ? value === "archive" ? "destructive" : "default" : "outline"}
            aria-pressed={value === action} onClick={() => {
              if (value === action) return;
              restoreFocus.current = true;
              setAction(value);
            }}>
            {label}
          </Button>
        ))}
      </div>
    ),
  };
  return (
    <Section icon={ClipboardList} title={t("planBox.title")} description={t("planBox.hint")}
      aside={!issue ? <span className="text-xs text-muted-foreground">{t("planBox.generation", { n: formatNumber(app.metadata.generation) })}</span> : null}>
      {issue || !placements ? (
        <>
          <PlanWarning>{issue ? labels[issue] : labels.invalidPlacements}</PlanWarning>
          <div><RefreshButton onClick={reload} /></div>
        </>
      ) : (
        <div key={reset} className="min-w-0">
          {action === "deploy" ? <DeployForm {...controls} detail={detail} placements={placements} />
            : action === "scale" ? <ScaleForm {...controls} detail={detail} placements={scalableTargets(detail, placements)} />
            : action === "restart" ? <RestartForm {...controls} detail={detail} placements={running} />
            : action === "rollback" ? <RollbackForm {...controls} app={app} versions={versions} destinations={destinations} />
            : action === "artifact" ? <ArtifactForm {...controls} detail={detail} />
            : action === "edit" ? <SpecForm {...controls} detail={detail} placements={placements} />
            : <ArchiveForm {...controls} detail={detail} />}
        </div>
      )}
    </Section>
  );
}
