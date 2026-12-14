// Tracks every React root a test mounts so the shared afterEach can unmount
// them before happy-dom tears the window down. Removing the container from
// the document is not enough: the root stays alive, and its scheduler task
// (setImmediate) can fire after teardown and throw "window is not defined".
import { act } from "react";
import type { Root } from "react-dom/client";

const roots = new Set<Root>();

export function track(root: Root): Root {
  roots.add(root);
  return root;
}

export function untrack(root: Root): void {
  roots.delete(root);
}

/** Unmounts every tracked root inside act() and drains the work that unmounting schedules. */
export async function unmountAll(): Promise<void> {
  const pending = [...roots];
  roots.clear();
  if (pending.length === 0) return;
  await act(async () => {
    for (const root of pending) root.unmount();
  });
  // Let cleanup effects, aborted fetches and the scheduler's setImmediate run while the window still exists.
  for (let i = 0; i < 2; i++) {
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
  }
}
