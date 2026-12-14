import { createContext, useContext, useEffect, useMemo, type ReactNode } from "react";
import { MESSAGES, type Locale, type MessageKey } from "./messages";

export type Translate = (key: MessageKey, values?: Readonly<Record<string, string | number>>) => string;

export interface I18n {
  locale: Locale;
  t: Translate;
  /** Absolute time with its zone, for <Time>. */
  formatTime: (iso: string) => string;
  formatNumber: (value: number) => string;
}

const I18nContext = createContext<I18n | null>(null);

/** Picks Korean when the browser prefers it, English otherwise. Nothing is stored. */
export function preferredLocale(languages: readonly string[] = navigator.languages): Locale {
  return languages.some((language) => language.toLowerCase().startsWith("ko")) ? "ko" : "en";
}

export function createI18n(locale: Locale): I18n {
  const table = MESSAGES[locale];
  const tag = locale === "ko" ? "ko-KR" : "en-US";
  const time = new Intl.DateTimeFormat(tag, {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hour12: false,
    timeZoneName: "short",
  });
  const number = new Intl.NumberFormat(tag);
  return {
    locale,
    t: (key, values) =>
      values === undefined ? table[key] : table[key].replace(/\{(\w+)\}/g, (match, name: string) => String(values[name] ?? match)),
    formatTime: (iso) => {
      const date = new Date(iso);
      return Number.isNaN(date.getTime()) ? iso : time.format(date);
    },
    formatNumber: (value) => number.format(value),
  };
}

export function I18nProvider({ locale, children }: { locale: Locale; children: ReactNode }) {
  const value = useMemo(() => createI18n(locale), [locale]);
  useEffect(() => {
    document.documentElement.lang = locale;
  }, [locale]);
  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n(): I18n {
  const value = useContext(I18nContext);
  if (value === null) throw new Error("useI18n outside <I18nProvider>");
  return value;
}
