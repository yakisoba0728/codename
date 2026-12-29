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
    <Button type="button" variant="ghost" size="icon-sm" className="max-md:size-10 max-[23rem]:size-9" onClick={toggle} title={label}>
      {theme === "dark" ? <Sun /> : <Moon />}
      <span className="sr-only">{label}</span>
    </Button>
  );
}

/** Switches between Korean and English; the label is in the other language. */
export function LanguageToggle({ onToggle }: { onToggle: () => void }) {
  const { t, locale } = useI18n();
  return (
    <Button
      type="button"
      variant="ghost"
      size="sm"
      className="max-md:h-10 max-[26rem]:size-10 max-[26rem]:has-[>svg]:px-0 max-[23rem]:size-9"
      lang={locale === "ko" ? "en" : "ko"}
      title={t("app.switchLanguage")}
      onClick={onToggle}
    >
      <Languages />
      <span className="max-[26rem]:sr-only">{t("app.switchLanguage")}</span>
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
