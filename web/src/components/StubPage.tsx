import { useI18n } from "../i18n/I18nProvider";
import { PageHeader } from "./PageHeader";

interface Props {
  title: string;
  screen: string;
  /** Where the screen is specified, e.g. "docs/design/05-ux.md §9 SC-04". */
  spec: string;
  /** operationIds the screen will call. */
  operations: readonly string[];
}

/**
 * Placeholder for a v0.2 screen that is routed but not built yet. Replace the
 * page that renders it by following src/pages/sc01-overview (README: 화면 추가 규칙).
 */
export function StubPage({ title, screen, spec, operations }: Props) {
  const { t } = useI18n();
  return (
    <>
      <PageHeader title={title} screen={screen} />
      <p className="stub">{t("stub.notImplemented")}</p>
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
            {operations.map((op, i) => (
              <span key={op}>
                {i > 0 ? ", " : null}
                <code>{op}</code>
              </span>
            ))}
          </dd>
        </div>
      </dl>
    </>
  );
}
