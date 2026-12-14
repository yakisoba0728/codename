import { useRef, type ReactNode } from "react";
import { BrandMark } from "@/components/BrandMark";
import { useI18n } from "@/i18n/I18nProvider";
import { Link } from "@/router/Link";
import { LanguageToggle, SkipLink, ThemeToggle } from "./Controls";

interface Props {
  onToggleLocale: () => void;
  children: ReactNode;
}

/**
 * Page frame while signed out: sign-in, the session check, its error, and the
 * static setup guide (shadcn login-block layout). The signed-in layout is Shell.
 */
export function Frame({ onToggleLocale, children }: Props) {
  const { t } = useI18n();
  const main = useRef<HTMLElement>(null);
  return (
    <div className="flex min-h-svh flex-col bg-muted/60 dark:bg-background">
      <SkipLink target={main} />
      <header className="flex h-14 shrink-0 items-center justify-between gap-4 px-4 md:px-6">
        <Link to={{ name: "overview" }} className="flex items-center gap-2 text-sm font-semibold">
          <BrandMark className="size-7 rounded-md" />
          {t("app.name")}
        </Link>
        <div className="flex items-center gap-1">
          <ThemeToggle />
          <LanguageToggle onToggle={onToggleLocale} />
        </div>
      </header>
      <main
        id="main"
        ref={main}
        tabIndex={-1}
        className="flex flex-1 flex-col items-center justify-center px-4 pt-6 pb-16 outline-none md:px-10"
      >
        {children}
      </main>
    </div>
  );
}
