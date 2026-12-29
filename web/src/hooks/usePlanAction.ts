import { useCallback, useLayoutEffect, useRef, useState } from "react";
import { ApiError } from "@/api/errors";
import type { ChangePlan } from "@/api/types";
import { isUuid } from "@/lib/cli";
import { navigate } from "@/router/navigation";

export interface WriteOptions {
  headers: Record<string, string>;
  signal: AbortSignal;
}

type Request<T> = (options: WriteOptions) => Promise<T>;

/**
 * One explicit operator action at a time. Reuse the key after an ambiguous
 * response only for the exact same intent. Only the form owns credentials:
 * the identity here must contain public fields or an opaque edit counter.
 */
export function useSubmission<T>(onSuccess: (result: T) => void) {
  const active = useRef<AbortController | undefined>(undefined);
  const attempt = useRef<{ identity: string; key: string } | undefined>(undefined);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<unknown>(undefined);

  const dispose = useCallback(() => {
    active.current?.abort();
    active.current = undefined;
    attempt.current = undefined;
  }, []);
  useLayoutEffect(() => dispose, [dispose]);

  const reset = useCallback(() => {
    if (active.current) return;
    attempt.current = undefined;
    setError(undefined);
  }, []);

  const submit = useCallback(async (identity: string, request: Request<T>) => {
    if (active.current) return;
    const controller = new AbortController();
    const origin = window.location.hash;
    active.current = controller;
    setPending(true);
    setError(undefined);
    try {
      if (attempt.current?.identity !== identity) {
        attempt.current = { identity, key: crypto.randomUUID() };
      }
      const result = await request({
        signal: controller.signal,
        headers: { "Idempotency-Key": attempt.current.key },
      });
      if (controller.signal.aborted || window.location.hash !== origin) return;
      onSuccess(result);
      attempt.current = undefined;
    } catch (cause) {
      if (!controller.signal.aborted && window.location.hash === origin) setError(cause);
    } finally {
      if (active.current === controller) {
        active.current = undefined;
        setPending(false);
      }
    }
  }, [onSuccess]);

  return { pending, error, reset, submit };
}

function review(plan: ChangePlan) {
  if (plan?.kind !== "ChangePlan" || !isUuid(plan.metadata?.uid) || plan.metadata.uid === "00000000-0000-0000-0000-000000000000") {
    throw new ApiError("protocol", 0, "Expected a change plan identifier");
  }
  navigate({ name: "changePlan", params: { plan: plan.metadata.uid } });
}

/** Creating a plan never applies it. The review route fetches it afresh. */
export function usePlanAction(onReview?: () => void) {
  return useSubmission<ChangePlan>((plan) => {
    review(plan);
    onReview?.();
  });
}
