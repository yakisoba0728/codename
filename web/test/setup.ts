import { afterEach } from "vitest";
import { assertAccessible } from "./a11y";

// React's act() expects the environment to declare that it supports it.
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

afterEach(() => {
  try {
    assertAccessible(document.body);
  } finally {
    document.body.replaceChildren();
    window.location.hash = "";
  }
});
