import type { ReactNode } from "react";
import type { ApiState } from "@/hooks/useApi";
import { Loading } from "./Loading";
import { ProblemCard } from "./ProblemCard";

interface Props<T> {
  state: ApiState<T>;
  /** Decides whether loaded data counts as empty. */
  isEmpty?: (data: T) => boolean;
  /** Rendered instead of children when isEmpty returns true. */
  empty?: ReactNode;
  children: (data: T) => ReactNode;
}

/**
 * Renders the loading, error, empty and ready states of one request in the
 * same way on every screen. The error state offers a retry.
 */
export function AsyncContent<T>({ state, isEmpty, empty, children }: Props<T>) {
  switch (state.status) {
    case "loading":
      return <Loading skeleton />;
    case "error":
      return <ProblemCard error={state.error} onRetry={state.reload} />;
    case "ready":
      return <>{isEmpty?.(state.data) ? empty : children(state.data)}</>;
  }
}
