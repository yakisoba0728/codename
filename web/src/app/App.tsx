import { useCallback, useEffect, useMemo, useRef, useState, type ComponentType } from "react";
import { createClient } from "../api/client";
import { isAbortError } from "../api/errors";
import { Loading } from "../components/Loading";
import { ProblemCard } from "../components/ProblemCard";
import { I18nProvider, preferredLocale, useI18n } from "../i18n/I18nProvider";
import type { Locale } from "../i18n/messages";
import { LoginPage } from "../pages/login/LoginPage";
import { NotFoundPage } from "../pages/not-found/NotFoundPage";
import { SetupGuidePage } from "../pages/sc11-setup/SetupGuidePage";
import { navigate, useHash, useRoute } from "../router/navigation";
import type { RouteName } from "../router/routes";
import type { Session } from "../session/types";
import { AppContext, type AppContextValue } from "./AppContext";
import { isUnauthorized, loadSignedIn, signOut, type SignedIn } from "./auth";
import { Frame } from "./Frame";
import type { PageProps } from "./page";
import { SCREENS } from "./screens";
import { Shell } from "./Shell";

export interface AppProps {
  /** Created once in main.tsx, outside React, so a dev hot update keeps it. */
  session: Session;
  /** Injected in tests. */
  fetch?: typeof fetch;
  locale?: Locale;
}

type Auth =
  | { status: "unknown" }
  | { status: "signed-out" }
  | { status: "error"; error: unknown }
  | { status: "signed-in"; context: SignedIn; signOutError?: unknown };

export function App({ session, fetch, locale: initialLocale }: AppProps) {
  const [locale, setLocale] = useState<Locale>(() => initialLocale ?? preferredLocale());
  const toggleLocale = useCallback(() => setLocale((l) => (l === "ko" ? "en" : "ko")), []);
  return (
    <I18nProvider locale={locale}>
      <Root session={session} fetch={fetch} locale={locale} onToggleLocale={toggleLocale} />
    </I18nProvider>
  );
}

interface RootProps {
  session: Session;
  fetch: typeof fetch | undefined;
  locale: Locale;
  onToggleLocale: () => void;
}

function Root({ session, fetch, locale, onToggleLocale }: RootProps) {
  const { t } = useI18n();
  const route = useRoute();
  const hash = useHash();
  const [auth, setAuth] = useState<Auth>({ status: "unknown" });
  const [lastOrg, setLastOrg] = useState<string | undefined>(undefined);

  const localeRef = useRef(locale);
  useEffect(() => {
    localeRef.current = locale;
  });

  const client = useMemo(
    () =>
      createClient({
        session,
        ...(fetch ? { fetch } : {}),
        language: () => localeRef.current,
        onUnauthorized: () => {
          session.clear();
          setAuth({ status: "signed-out" });
        },
      }),
    [session, fetch],
  );

  // SC-11 is a static guide and must not touch the API (ruling R-3), so the
  // session probe waits until the user leaves it.
  const staticPage = route.name === "setup";

  useEffect(() => {
    if (auth.status !== "unknown" || staticPage) return;
    if (!session.mayHaveSession()) {
      setAuth({ status: "signed-out" });
      return;
    }
    const controller = new AbortController();
    loadSignedIn(client, session, controller.signal).then(
      (context) => setAuth({ status: "signed-in", context }),
      (error: unknown) => {
        if (controller.signal.aborted || isAbortError(error)) return;
        setAuth(isUnauthorized(error) ? { status: "signed-out" } : { status: "error", error });
      },
    );
    return () => controller.abort();
  }, [auth.status, staticPage, client, session]);

  // Refresh getAccess on every navigation so the exposure indicator never
  // lags the server (SEC-REQ-028). A failed refresh keeps the last value.
  const signedIn = auth.status === "signed-in";
  const accessHash = useRef<string | null>(null);
  useEffect(() => {
    if (!signedIn) {
      accessHash.current = null;
      return;
    }
    // loadSignedIn just read getAccess for the location the user signed in at.
    if (accessHash.current === null) accessHash.current = hash;
    if (accessHash.current === hash) return;
    accessHash.current = hash;
    const controller = new AbortController();
    client.get("/api/v1/access", { signal: controller.signal }).then(
      (access) =>
        setAuth((current) =>
          current.status === "signed-in" ? { ...current, context: { ...current.context, access } } : current,
        ),
      () => undefined,
    );
    return () => controller.abort();
  }, [signedIn, hash, client]);

  const routeOrg = (route.params as Partial<Record<string, string>>).org;
  useEffect(() => {
    if (routeOrg) setLastOrg(routeOrg);
  }, [routeOrg]);

  useEffect(() => {
    if (signedIn && route.name === "login") navigate({ name: "overview" }, { replace: true });
  }, [signedIn, route.name]);

  const handleSignOut = useCallback(() => {
    const failed = (signOutError: unknown) =>
      setAuth((current) => (current.status === "signed-in" ? { ...current, signOutError } : current));
    failed(undefined);
    // A cookie session that did not end stays signed in, so a shared browser
    // is not left with a live session behind the login form.
    signOut(client, session).then(() => setAuth({ status: "signed-out" }), failed);
  }, [client, session]);

  const context = useMemo<AppContextValue | null>(() => {
    if (auth.status !== "signed-in") return null;
    const { session: status, access, orgs } = auth.context;
    const wanted = routeOrg ?? lastOrg;
    return {
      client,
      session: status,
      access,
      orgs: orgs.items,
      orgsComplete: orgs.complete,
      currentOrg: orgs.items.find((o) => o.metadata.uid === wanted) ?? orgs.items[0],
      signOut: handleSignOut,
      signOutError: auth.signOutError,
    };
  }, [auth, client, routeOrg, lastOrg, handleSignOut]);

  if (context === null) {
    let body;
    if (staticPage) body = <SetupGuidePage params={{}} query={route.query} />;
    else if (auth.status === "unknown") body = <Loading label={t("app.checkingSession")} />;
    else if (auth.status === "error") {
      body = (
        <div className="w-full max-w-lg">
          <ProblemCard error={auth.error} onRetry={() => setAuth({ status: "unknown" })} />
        </div>
      );
    }
    else body = <LoginPage client={client} session={session} onSignedIn={() => setAuth({ status: "unknown" })} />;
    return <Frame onToggleLocale={onToggleLocale}>{body}</Frame>;
  }

  const screen = route.name === "notFound" ? null : SCREENS[route.name];
  // The route table guarantees each page gets the params of its own pattern.
  const Page = screen?.page as ComponentType<PageProps<RouteName>> | undefined;
  return (
    <AppContext.Provider value={context}>
      <Shell
        route={route}
        location={hash}
        title={t(screen?.title ?? "screen.notFound")}
        nav={screen?.nav ?? null}
        onToggleLocale={onToggleLocale}
      >
        {/* Keyed by location: a new route starts with fresh page state. */}
        {Page ? <Page key={hash} params={route.params as PageProps<RouteName>["params"]} query={route.query} /> : <NotFoundPage />}
      </Shell>
    </AppContext.Provider>
  );
}
