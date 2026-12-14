import { useEffect, useState } from "react";

/**
 * Writes text to the clipboard and reports `copied` for a moment afterwards.
 * Uses the async Clipboard API only, so it needs no CSP exception; a refused
 * write (no permission, insecure context) leaves `copied` false.
 */
export function useCopy(): { copied: boolean; copy: (text: string) => void } {
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const timer = setTimeout(() => setCopied(false), 1500);
    return () => clearTimeout(timer);
  }, [copied]);
  const copy = (text: string) => {
    navigator.clipboard?.writeText(text).then(
      () => setCopied(true),
      () => undefined,
    );
  };
  return { copied, copy };
}
