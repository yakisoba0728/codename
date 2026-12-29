import { ArrowRight, TriangleAlert } from "lucide-react";
import { useEffect, useId, type ReactNode } from "react";
import { ApiError } from "@/api/errors";
import { useAppContext } from "@/app/AppContext";
import { Command } from "@/components/Command";
import { CommandExample, type CommandExampleFile } from "@/components/CommandExample";
import { ImeSafeForm } from "@/components/ImeSafeForm";
import { ProblemCard } from "@/components/ProblemCard";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { usePlanAction } from "@/hooks/usePlanAction";
import { useI18n } from "@/i18n/I18nProvider";
import type { EnvScope } from "./app";
import { createApplicationPlan, planIdentity, type ApplicationPlan } from "./plan";

export const fieldClass = "flex min-w-0 flex-col gap-1.5 text-sm font-medium";
export const fieldRow = "grid min-w-0 items-end gap-3 md:grid-cols-2";

export interface PlanControls {
  scope: EnvScope;
  /** An action switch also discards the previous form and aborts its reads. */
  actions?: ReactNode;
  onCancel: () => void;
  reload: () => void;
}

interface Props extends PlanControls {
  request?: ApplicationPlan;
  title: string;
  children: ReactNode;
  reason?: string;
  danger?: boolean;
  command?: string;
  example?: CommandExampleFile;
  alternative?: ReactNode;
}

export function PlanWarning({ children }: { children: ReactNode }) {
  return (
    <div role="note" className="flex min-w-0 gap-2 rounded-md border border-warning/40 bg-warning/5 p-3 text-sm">
      <TriangleAlert aria-hidden className="mt-0.5 size-4 shrink-0 text-warning" />
      <div className="min-w-0 [overflow-wrap:anywhere]">{children}</div>
    </div>
  );
}

/** All app actions create exactly one reviewable plan. No execution or
 * confirmation credentials belong on an app or environment screen. */
export function ApplicationPlanForm({
  scope, actions, title, children, request, reason, danger, command, example, alternative, onCancel, reload,
}: Props) {
  const { t } = useI18n();
  const { client } = useAppContext();
  const plan = usePlanAction();
  const hintId = useId();
  const identity = request && planIdentity(scope, request);
  const { reset } = plan;
  useEffect(() => reset(), [reset, identity]);
  const error = plan.error;
  const retry = !!error && (!(error instanceof ApiError) || error.retryable);
  const allowed = !!request && !reason && !plan.pending && (!error || retry);

  function submit() {
    if (!allowed || !request || !identity) return;
    void plan.submit(identity, (options) => createApplicationPlan(client, scope, request, options));
  }

  return (
    <div className="flex min-w-0 flex-col gap-3">
      <ImeSafeForm aria-label={title} aria-busy={plan.pending} noValidate autoComplete="off"
        className="flex min-w-0 flex-col gap-4" onSubmit={(event) => { event.preventDefault(); submit(); }}>
        <fieldset disabled={plan.pending} className="flex min-w-0 flex-col gap-4">
          {actions}
          {children}
        </fieldset>
        <p id={hintId} role="status" className="text-sm text-muted-foreground">
          {plan.pending ? t("planBox.pending") : reason ?? t("planBox.reviewHint")}
        </p>
        <div className="flex flex-wrap items-center gap-2">
          <Button type="submit" variant={danger ? "destructive" : "default"} disabled={!allowed} aria-describedby={hintId}>
            {plan.pending ? <Spinner /> : <ArrowRight aria-hidden />}
            {retry ? t("app.retry") : t("planBox.submit")}
          </Button>
          <Button type="button" variant="outline" onClick={onCancel}>
            {plan.pending ? t("planBox.stopWaiting") : t("planBox.cancel")}
          </Button>
        </div>
      </ImeSafeForm>
      {error ? <ProblemCard error={error} headingLevel={3} onRetry={retry ? undefined : reload} /> : null}
      {command || alternative ? (
        <details className="min-w-0 text-sm">
          <summary className="cursor-pointer rounded-sm font-medium text-muted-foreground">{t("planBox.cli")}</summary>
          <div className="mt-3 flex min-w-0 flex-col gap-2">
            {command ? <Command className="w-full justify-between">{command}</Command> : null}
            {example ? <CommandExample {...example} /> : null}
            {alternative ?? <p className="text-xs text-muted-foreground">{t("planBox.review")}</p>}
          </div>
        </details>
      ) : null}
    </div>
  );
}
