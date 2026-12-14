import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { App } from "./app/App";
import { createSession } from "./session";
import "./styles/base.css";

// Created outside the React tree so that a development hot update, which
// re-renders a fresh App below, keeps the in-memory sign-in.
const session = createSession();

const container = document.getElementById("root");
if (container === null) throw new Error("index.html has no #root");
const root = createRoot(container);
root.render(
  <StrictMode>
    <App session={session} />
  </StrictMode>,
);

// Development only (import.meta.hot is undefined in builds): without a React
// Fast Refresh plugin, accept updates below App here and re-render, instead of
// reloading the page and losing the session.
if (import.meta.hot) {
  import.meta.hot.accept("./app/App", (next) => {
    const NextApp = (next as { App?: typeof App } | undefined)?.App;
    if (NextApp) {
      root.render(
        <StrictMode>
          <NextApp session={session} />
        </StrictMode>,
      );
    }
  });
}
