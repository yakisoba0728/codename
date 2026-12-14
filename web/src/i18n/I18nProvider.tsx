import { createContext, useContext, useEffect, useMemo, type ReactNode } from "react";
import { MESSAGES, type Locale, type MessageKey } from "./messages";

export type Translate = (key: MessageKey, values?: Readonly<Record<string, string | number>>) => string;

export interface I18n {
  locale: Locale;
  t: Translate;
  /** Absolute time with its zone, for <Time>: `2026-12-15 01:36:37 GMT+9` in both languages (final/05 §10). */
  formatTime: (iso: string) => string;
  /** How long ago or until, e.g. `3분 전` or `in 2 hours`; undefined for an invalid time. */
  formatRelative: (iso: string, now: number) => string | undefined;
  formatNumber: (value: number) => string;
}

const I18nContext = createContext<I18n | null>(null);

/** Picks Korean when the browser prefers it, English otherwise. Nothing is stored. */
export function preferredLocale(languages: readonly string[] = navigator.languages): Locale {
  return languages.some((language) => language.toLowerCase().startsWith("ko")) ? "ko" : "en";
}

const RELATIVE_UNITS: ReadonlyArray<readonly [Intl.RelativeTimeFormatUnit, number]> = [
  ["day", 86_400],
  ["hour", 3600],
  ["minute", 60],
  ["second", 1],
];

export function createI18n(locale: Locale): I18n {
  const table = MESSAGES[locale];
  const tag = locale === "ko" ? "ko-KR" : "en-US";
  // Parts in the browser's zone; the layout is fixed so the value reads the same in both languages.
  const time = new Intl.DateTimeFormat("en-US", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hourCycle: "h23",
    timeZoneName: "short",
  });
  const relative = new Intl.RelativeTimeFormat(tag, { numeric: "auto" });
  const number = new Intl.NumberFormat(tag);
  return {
    locale,
    t: (key, values) =>
      values === undefined ? table[key] : table[key].replace(/\{(\w+)\}/g, (match, name: string) => String(values[name] ?? match)),
    formatTime: (iso) => {
      const date = new Date(iso);
      if (Number.isNaN(date.getTime())) return iso;
      const part = Object.fromEntries(time.formatToParts(date).map((p) => [p.type, p.value]));
      return `${part.year}-${part.month}-${part.day} ${part.hour}:${part.minute}:${part.second} ${part.timeZoneName}`;
    },
    formatRelative: (iso, now) => {
      const at = Date.parse(iso);
      if (Number.isNaN(at)) return undefined;
      const seconds = Math.round((at - now) / 1000);
      for (const [unit, size] of RELATIVE_UNITS) {
        if (Math.abs(seconds) >= size || unit === "second") return relative.format(Math.trunc(seconds / size), unit);
      }
      return undefined;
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
