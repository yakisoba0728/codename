import type { ReactNode } from "react";
import { Icon, type IconName } from "./Icon";

interface Props {
  title: string;
  /** Screen ID from final/05 §9 (SC-01, ...), shown so reports can name the screen. */
  screen?: string | undefined;
  /** One line under the title: what the screen is for. */
  description?: ReactNode;
  icon?: IconName;
  /** Buttons such as refresh, placed at the end of the header. */
  actions?: ReactNode;
}

/** The page's single h1. The shell moves focus here after each navigation. */
export function PageHeader({ title, screen, description, icon, actions }: Props) {
  return (
    <header className="page-header">
      {icon ? (
        <span className="page-header__icon">
          <Icon name={icon} size={20} />
        </span>
      ) : null}
      <div className="page-header__text">
        <div className="page-header__title">
          <h1 tabIndex={-1}>{title}</h1>
          {screen ? <span className="page-header__screen">{screen}</span> : null}
        </div>
        {description ? <p className="page-header__description">{description}</p> : null}
      </div>
      {actions ? <div className="page-header__actions">{actions}</div> : null}
    </header>
  );
}
