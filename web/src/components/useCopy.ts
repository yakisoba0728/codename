import { useEffect, useRef, useState } from "react";

type CopyStatus = "idle" | "pending" | "copied" | "failed";

/**
 * Clipboard permissions can take longer than a second click or a change to
 * the command. Only the most recent attempt for the current text counts.
 */
export function useCopy(text: string) {
  const [status, setStatus] = useState<CopyStatus>("idle");
  const attempt = useRef(0);
  const timer = useRef<number | undefined>(undefined);

  useEffect(() => {
    setStatus("idle");
    return () => {
      attempt.current++;
      window.clearTimeout(timer.current);
    };
  }, [text]);

  const copy = async () => {
    const id = ++attempt.current;
    window.clearTimeout(timer.current);
    setStatus("pending");
    try {
      // An insecure context may have no Clipboard API at all.
      await navigator.clipboard.writeText(text);
    } catch {
      if (id === attempt.current) setStatus("failed");
      return;
    }
    if (id !== attempt.current) return;
    setStatus("copied");
    timer.current = window.setTimeout(() => setStatus("idle"), 2000);
  };
  return { status, copy };
}
