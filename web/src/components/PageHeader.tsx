import type { ReactNode } from "react";

interface Props {
  title: string;
  /** Screen ID from final/05 §9 (SC-01, ...), shown so reports can name the screen. */
  screen?: string | undefined;
  /** Buttons such as refresh, placed at the end of the header. */
  actions?: ReactNode;
}

/** The page's single h1. The shell moves focus here after each navigation. */
export function PageHeader({ title, screen, actions }: Props) {
  return (
    <header className="page-header">
      <h1 tabIndex={-1}>{title}</h1>
      {screen ? <span className="page-header__screen">{screen}</span> : null}
      {actions ? <div className="page-header__actions">{actions}</div> : null}
    </header>
  );
}
