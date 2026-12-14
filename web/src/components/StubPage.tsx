import { useI18n } from "../i18n/I18nProvider";
import { Icon, type IconName } from "./Icon";
import { PageHeader } from "./PageHeader";

const SCREEN_ICONS: Readonly<Record<string, IconName>> = {
  "SC-02": "folder",
  "SC-03": "layout",
  "SC-04": "server",
  "SC-05": "activity",
  "SC-06": "terminal",
  "SC-08": "check",
};

interface Props {
  title: string;
  screen: string;
  /** Where the screen is specified, e.g. "docs/design/05-ux.md §9 SC-04". */
  spec: string;
  /** operationIds the screen will call. */
  operations: readonly string[];
  icon?: IconName;
}

/**
 * Placeholder for a v0.2 screen that is routed but not built yet. Replace the
 * page that renders it by following src/pages/sc01-overview (README: 화면 추가 규칙).
 */
export function StubPage({ title, screen, spec, operations, icon = SCREEN_ICONS[screen] ?? "layout" }: Props) {
  const { t } = useI18n();
  return (
    <>
      <PageHeader title={title} screen={screen} icon={icon} />
      <section className="stub" aria-label={t("stub.title")}>
        <div className="stub__head">
          <span className="stub__icon">
            <Icon name="layout" size={20} />
          </span>
          <div className="stub__text">
            <h2>{t("stub.title")}</h2>
            <p>{t("stub.notImplemented")}</p>
          </div>
        </div>
        <dl className="facts">
          <div className="facts__row">
            <dt>{t("stub.spec")}</dt>
            <dd>
              <code>{spec}</code>
            </dd>
          </div>
          <div className="facts__row">
            <dt>{t("stub.operations")}</dt>
            <dd>
              <ul className="chips">
                {operations.map((op) => (
                  <li key={op}>{op}</li>
                ))}
              </ul>
            </dd>
          </div>
        </dl>
      </section>
    </>
  );
}
