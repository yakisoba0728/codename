import { resourceId as validId } from "@/lib/cli";
import type { SecretRef } from "@/api/types";

/** A reference ID and its immutable version ID serve different API contracts. */
export function usableSecretVersion({ metadata, status, kind }: SecretRef) {
  const { versionRef, version, purpose } = status;
  if (kind !== "SecretRef" || !validId(metadata.uid) || !Number.isSafeInteger(metadata.generation) || metadata.generation < 1 ||
    status.phase !== "Ready" || status.needsReview || status.platformGenerated || !purpose ||
    status.observedGeneration !== metadata.generation || !validId(versionRef) || metadata.uid === versionRef ||
    !version || !Number.isSafeInteger(version) || version < 1) return undefined;
  return { id: versionRef, version, purpose };
}
