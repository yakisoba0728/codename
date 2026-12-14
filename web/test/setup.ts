import { afterEach } from "vitest";

// React's act() expects the environment to declare that it supports it.
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

afterEach(() => {
  document.body.replaceChildren();
  window.location.hash = "";
});
