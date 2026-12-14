import { afterEach } from "vitest";
import { assertAccessible } from "./a11y";
import { unmountAll } from "./roots";

// React's act() expects the environment to declare that it supports it.
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

afterEach(async () => {
  try {
    assertAccessible(document.body);
  } finally {
    // Unmount before the document is emptied and the environment goes away (see roots.ts).
    await unmountAll();
    document.body.replaceChildren();
    window.location.hash = "";
  }
});
