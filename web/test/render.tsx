// Rendering helpers. Pages render inside the same providers the app uses;
// `settle` lets pending fetches and effects finish inside act().
import { vi } from "vitest";
import { act, type ReactNode } from "react";
import { createRoot, type Root } from "react-dom/client";
import { App } from "../src/app/App";
import { AppContext, type AppContextValue } from "../src/app/AppContext";
import { createClient } from "../src/api/client";
import { I18nProvider } from "../src/i18n/I18nProvider";
import type { Session } from "../src/session/types";
import { createDevBearerSession } from "../src/session/dev-bearer";
import { assertAccessible } from "./a11y";
import { fakeFetch, type Reply } from "./fake-fetch";
import { track, unmountAll } from "./roots";
import { access, org, ORG_ID, sessionStatus } from "./fixtures";

export async function settle(rounds = 5): Promise<void> {
  for (let i = 0; i < rounds; i++) {
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
  }
}

export interface Rendered {
  container: HTMLElement;
  root: Root;
  text: () => string;
}

async function mount(ui: ReactNode): Promise<Rendered> {
  // A test may mount several pages; check and drop the earlier one so the document keeps one page (one h1).
  // Unmount it too: a root whose container left the document keeps running effects and scheduler tasks.
  assertAccessible(document.body);
  await unmountAll();
  document.body.replaceChildren();
  const container = document.createElement("div");
  document.body.append(container);
  const root = track(createRoot(container));
  await act(async () => root.render(ui));
  await settle();
  return { container, root, text: () => container.textContent ?? "" };
}

/** Renders one signed-in page with a fake API behind useAppContext().client. */
export async function renderPage(
  page: ReactNode,
  options: { routes: Record<string, Reply>; context?: Partial<AppContextValue> },
) {
  const fake = fakeFetch(options.routes);
  const client = createClient({ session: createDevBearerSession(), fetch: fake.fetch, language: () => "ko" });
  const orgs = [org(ORG_ID, "acme")];
  const value: AppContextValue = {
    client,
    session: sessionStatus(),
    access: access(),
    orgs,
    orgsComplete: true,
    currentOrg: orgs[0],
    signOut: () => undefined,
    sessionInvalidated: () => undefined,
    ...options.context,
  };
  const rendered = await mount(
    <I18nProvider locale="ko">
      <AppContext.Provider value={value}>{page}</AppContext.Provider>
    </I18nProvider>,
  );
  return { ...rendered, calls: fake.calls };
}

/** Renders the whole app at a hash with a fake API. */
export async function renderApp(options: { routes: Record<string, Reply>; hash?: string; session?: Session }) {
  window.location.hash = options.hash ?? "#/";
  const fake = fakeFetch(options.routes);
  const session = options.session ?? createDevBearerSession();
  const rendered = await mount(<App session={session} fetch={fake.fetch} locale="ko" />);
  // Wait for a requested route group without preloading unrelated screens.
  await act(async () => { await vi.dynamicImportSettled(); });
  await settle(1);
  return { ...rendered, calls: fake.calls, session };
}

/** Sets an input's value the way React's onChange sees it, then dispatches input. */
export async function typeInto(input: HTMLInputElement, value: string): Promise<void> {
  const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")?.set;
  await act(async () => {
    setter?.call(input, value);
    input.dispatchEvent(new Event("input", { bubbles: true }));
  });
}

export async function click(element: Element): Promise<void> {
  await act(async () => {
    (element as HTMLElement).click();
  });
  await settle();
}

export async function submit(form: HTMLFormElement): Promise<void> {
  await act(async () => {
    form.requestSubmit();
  });
  await settle();
}
