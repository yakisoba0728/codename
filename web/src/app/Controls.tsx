import { Languages, Moon, Sun } from "lucide-react";
import type { RefObject } from "react";
import { Button } from "@/components/ui/button";
import { useI18n } from "@/i18n/I18nProvider";
import { useTheme } from "./theme";

/** Light/dark switch for the top bar. The choice lives in memory only (theme.ts). */
export function ThemeToggle() {
  const { t } = useI18n();
  const { theme, toggle } = useTheme();
  const label = theme === "dark" ? t("app.themeLight") : t("app.themeDark");
  return (
    <Button type="button" variant="ghost" size="icon-sm" onClick={toggle} title={label}>
      {theme === "dark" ? <Sun /> : <Moon />}
      <span className="sr-only">{label}</span>
    </Button>
  );
}

/** Switches between Korean and English; the label is in the other language. */
export function LanguageToggle({ onToggle }: { onToggle: () => void }) {
  const { t, locale } = useI18n();
  return (
    <Button type="button" variant="ghost" size="sm" lang={locale === "ko" ? "en" : "ko"} onClick={onToggle}>
      <Languages />
      {t("app.switchLanguage")}
    </Button>
  );
}

/**
 * The first focusable element: jumps to the page's <main>. It is a button, not
 * a "#main" link, because the hash router would read the fragment as a route.
 */
export function SkipLink({ target }: { target: RefObject<HTMLElement | null> }) {
  const { t } = useI18n();
  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      onClick={() => target.current?.focus()}
      className="sr-only focus:not-sr-only focus:fixed focus:top-3 focus:left-3 focus:z-50"
    >
      {t("app.skipToContent")}
    </Button>
  );
}
