import { act } from "react";
import { describe, expect, it } from "vitest";
import { json } from "../../test/fake-fetch";
import {
  access,
  APP_ID,
  appWithServices,
  ENV_ID,
  environment,
  org,
  ORG_ID,
  PROJECT_ID,
  project,
  serverWith,
  SERVER_ID,
  sessionStatus,
} from "../../test/fixtures";
import { renderApp, settle } from "../../test/render";
import { createDevBearerSession } from "../session/dev-bearer";

const BASE = `/api/v1/organizations/${ORG_ID}`;
const PROJECT_PATH = `${BASE}/projects/${PROJECT_ID}`;
const ENV_PATH = `${PROJECT_PATH}/environments/${ENV_ID}`;
const APP_PATH = `${ENV_PATH}/applications/${APP_ID}`;
const APP_HASH = `#/orgs/${ORG_ID}/projects/${PROJECT_ID}/envs/${ENV_ID}/apps/${APP_ID}`;

const shell = {
  "GET /api/v1/auth/session": json(sessionStatus()),
  "GET /api/v1/access": json(access()),
  "GET /api/v1/organizations": json({ items: [org(ORG_ID, "acme")] }),
};

function session() {
  const s = createDevBearerSession();
  s.accept({ publicExposure: false, session: sessionStatus(), sessionToken: "tok" });
  return s;
}

const trail = (container: HTMLElement) => container.querySelector('nav[aria-label="현재 위치"]');

describe("breadcrumbs", () => {
  it("names each level, ends with the screen, and reads each name once", async () => {
    const app = await renderApp({
      hash: `${APP_HASH}/logs`,
      session: session(),
      routes: {
        ...shell,
        [`GET ${PROJECT_PATH}`]: json(project(PROJECT_ID, "storefront")),
        [`GET ${ENV_PATH}`]: json(environment(ENV_ID, "production", PROJECT_ID)),
        [`GET ${APP_PATH}`]: json(appWithServices()),
      },
    });
    const nav = trail(app.container);
    expect([...(nav?.querySelectorAll("li") ?? [])].map((li) => li.textContent).filter(Boolean)).toEqual([
      "acme",
      "storefront",
      "production",
      "api",
      "로그",
    ]);

    // The app screen ends the trail with the app itself; the names are not read again.
    await act(async () => {
      window.location.hash = APP_HASH;
    });
    await settle();
    expect(trail(app.container)?.querySelector('[aria-current="page"]')?.textContent).toBe("api");
    expect(app.calls.filter((c) => c.path === PROJECT_PATH)).toHaveLength(1);
    expect(app.calls.filter((c) => c.path === ENV_PATH)).toHaveLength(1);
    app.root.unmount();
  });

  it("shows the ID when a name cannot be read", async () => {
    const app = await renderApp({
      hash: `#/orgs/${ORG_ID}/servers/${SERVER_ID}`,
      session: session(),
      routes: { ...shell, [`GET ${BASE}/clusters`]: json({ items: [] }) },
    });
    const current = trail(app.container)?.querySelector('[aria-current="page"]');
    expect(current?.textContent).toBe(SERVER_ID);
    expect(trail(app.container)?.textContent).toContain("서버·클러스터");
    app.root.unmount();
  });

  it("shows a server's name once it is read", async () => {
    const app = await renderApp({
      hash: `#/orgs/${ORG_ID}/servers/${SERVER_ID}`,
      session: session(),
      routes: {
        ...shell,
        [`GET ${BASE}/servers/${SERVER_ID}`]: json(serverWith(SERVER_ID, "seoul-app-01", "Ready")),
        [`GET ${BASE}/clusters`]: json({ items: [] }),
      },
    });
    expect(trail(app.container)?.querySelector('[aria-current="page"]')?.textContent).toBe("seoul-app-01");
    app.root.unmount();
  });
});
