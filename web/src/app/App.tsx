import { Suspense, useCallback, useEffect, useMemo, useRef, useState, type ComponentType } from "react";
import { createClient } from "../api/client";
import { isAbortError } from "../api/errors";
import { Loading } from "../components/Loading";
import { ProblemCard } from "../components/ProblemCard";
import { I18nProvider, preferredLocale, useI18n } from "../i18n/I18nProvider";
import type { Locale } from "../i18n/messages";
import { LoginPage } from "../pages/login/LoginPage";
import { NotFoundPage } from "../pages/not-found/NotFoundPage";
import { SetupGuidePage } from "../pages/sc11-setup/SetupGuidePage";
import { navigate, useHash } from "../router/navigation";
import { parseRoute, type RouteName } from "../router/routes";
import type { Session } from "../session/types";
import { AppContext, type AppContextValue } from "./AppContext";
import { isUnauthorized, loadSignedIn, signOut, type SignedIn } from "./auth";
import { Frame } from "./Frame";
import { routeOrganization } from "./navigation";
import type { PageProps } from "./page";
import { SCREENS, SharedProjects } from "./screens";
import { SharedFrame } from "./SharedFrame";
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
  | { status: "signed-in"; context: SignedIn; signingOut?: boolean; signOutError?: unknown };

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
  const hash = useHash();
  const route = useMemo(() => parseRoute(hash), [hash]);
  const [auth, setAuth] = useState<Auth>({ status: "unknown" });
  const [lastOrg, setLastOrg] = useState<string | undefined>(undefined);

  const localeRef = useRef(locale);
  useEffect(() => {
    localeRef.current = locale;
  }, [locale]);

  const sessionInvalidated = useCallback(() => {
    session.clear();
    setAuth({ status: "signed-out" });
  }, [session]);
  const client = useMemo(
    () =>
      createClient({
        session,
        ...(fetch ? { fetch } : {}),
        language: () => localeRef.current,
        onUnauthorized: sessionInvalidated,
      }),
    [session, fetch, sessionInvalidated],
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
      (context) => {
        if (!controller.signal.aborted) setAuth({ status: "signed-in", context });
      },
      (error: unknown) => {
        if (controller.signal.aborted || isAbortError(error)) return;
        setAuth(isUnauthorized(error) ? { status: "signed-out" } : { status: "error", error });
      },
    );
    return () => controller.abort();
  }, [auth.status, staticPage, client, session]);

  const signedIn = auth.status === "signed-in";
  const screen = route.name === "notFound" ? null : SCREENS[route.name];
  const routeOrg = routeOrganization(route);
  const visible = auth.status === "signed-in" ? auth.context.orgs.items : undefined;
  const { organizations, sharedOrgs } = useMemo(() => {
    // Older installations only listed administrators' organizations. A
    // project grant is never an admin scope, including on a direct link.
    const all = visible ?? [];
    return {
      organizations: all.filter(({ status }) => status?.membershipRole !== "member" && !status?.readProjectRef),
      sharedOrgs: all.filter(({ status }) => status?.membershipRole === "member" && status.readProjectRef),
    };
  }, [visible]);
  const sharedOnly = signedIn && !staticPage && (organizations.length === 0 ||
    (routeOrg !== undefined && visible?.some((org) => org.metadata.uid === routeOrg) &&
      !organizations.some((org) => org.metadata.uid === routeOrg)));
  const title = t(sharedOnly ? "screen.sharedProjects" : screen?.title ?? "screen.notFound");
  useEffect(() => {
    // Keep the signed-out tab from retaining the last authenticated page's title.
    const page = signedIn || staticPage ? title : auth.status === "signed-out" ? t("screen.login") : undefined;
    document.title = page ? `${page} · ${t("app.name")}` : t("app.name");
  }, [signedIn, staticPage, title, auth.status, t]);

  // Refresh getAccess on every navigation so the exposure indicator never
  // lags the server (SEC-REQ-028). A failed refresh keeps the last value.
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
      (access) => {
        if (controller.signal.aborted) return;
        setAuth((current) =>
          current.status === "signed-in" ? { ...current, context: { ...current.context, access } } : current,
        );
      },
      () => undefined,
    );
    return () => controller.abort();
  }, [signedIn, hash, client]);

  const wanted = routeOrg ?? lastOrg;
  const currentOrg = wanted ? organizations.find((org) => org.metadata.uid === wanted) : organizations[0];
  useEffect(() => {
    // A pasted link may point outside the visible list. Never silently switch
    // the sidebar and search to an unrelated organization for that page.
    if (!signedIn) setLastOrg(undefined);
    else if (routeOrg && currentOrg) setLastOrg(routeOrg);
  }, [signedIn, routeOrg, currentOrg]);

  useEffect(() => {
    if (signedIn && route.name === "login") navigate({ name: "overview" }, { replace: true });
  }, [signedIn, route.name]);

  const signingOut = useRef(false);
  const handleSignOut = useCallback(() => {
    if (signingOut.current) return;
    signingOut.current = true;
    setAuth((current) => (current.status === "signed-in" ? { ...current, signingOut: true, signOutError: undefined } : current));
    // A cookie session that did not end stays signed in, so a shared browser
    // is not left with a live session behind the login form.
    signOut(client, session)
      .then(
        () => setAuth({ status: "signed-out" }),
        (signOutError: unknown) =>
          setAuth((current) => (current.status === "signed-in" ? { ...current, signingOut: false, signOutError } : current)),
      )
      .finally(() => {
        signingOut.current = false;
      });
  }, [client, session]);

  const context = useMemo<AppContextValue | null>(() => {
    if (auth.status !== "signed-in") return null;
    const { session: status, access, orgs } = auth.context;
    return {
      client,
      session: status,
      access,
      orgs: organizations,
      sharedOrgs,
      orgsComplete: orgs.complete,
      currentOrg,
      signOut: handleSignOut,
      sessionInvalidated,
      signingOut: auth.signingOut,
      signOutError: auth.signOutError,
    };
  }, [auth, client, currentOrg, organizations, sharedOrgs, handleSignOut, sessionInvalidated]);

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

  if (sharedOnly) {
    return (
      <AppContext.Provider value={context}>
        <SharedFrame onToggleLocale={onToggleLocale}>
          <Suspense key={hash} fallback={<Loading />}>
            <SharedProjects orgId={routeOrg} />
          </Suspense>
        </SharedFrame>
      </AppContext.Provider>
    );
  }
  if (staticPage && !organizations.length) {
    return <Frame onToggleLocale={onToggleLocale}><SetupGuidePage params={{}} query={route.query} /></Frame>;
  }

  // The route table guarantees each page gets the params of its own pattern.
  const Page = screen?.page as ComponentType<PageProps<RouteName>> | undefined;
  return (
    <AppContext.Provider value={context}>
      <Shell
        route={route}
        location={hash}
        title={title}
        nav={screen?.nav ?? null}
        onToggleLocale={onToggleLocale}
      >
        {/* Keyed by location: a new route starts with fresh page state. */}
        <Suspense key={hash} fallback={<Loading />}>
          {Page ? <Page params={route.params as PageProps<RouteName>["params"]} query={route.query} /> : <NotFoundPage />}
        </Suspense>
      </Shell>
    </AppContext.Provider>
  );
}
