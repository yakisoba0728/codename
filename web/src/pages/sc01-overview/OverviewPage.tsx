// SC-01 overview and inventory (docs/design/05-ux.md §9): connected servers
// and clusters, how many workload servers are Ready, the last observation,
// what needs attention and the next step. This is the reference screen: copy
// its shape (useApi → <AsyncContent> → small presentational parts, a pure
// summarizer, a test next to it) for the other screens.
import { useId, type ReactNode } from "react";
import { useAppContext } from "../../app/AppContext";
import type { PageProps } from "../../app/page";
import type { AccessStatus } from "../../api/types";
import { AsyncContent } from "../../components/AsyncContent";
import { EmptyState } from "../../components/EmptyState";
import { Facts } from "../../components/Facts";
import { Icon, type IconName } from "../../components/Icon";
import { Ident } from "../../components/Ident";
import { PageHeader } from "../../components/PageHeader";
import { PhaseBadge } from "../../components/PhaseBadge";
import { Time } from "../../components/Time";
import { useApi } from "../../hooks/useApi";
import { useI18n } from "../../i18n/I18nProvider";
import { Link } from "../../router/Link";
import { loadInventory, summarize, type AttentionItem, type OrgInventory } from "./inventory";
import styles from "./OverviewPage.module.css";

export function OverviewPage(_props: PageProps<"overview">) {
  const { client, orgs, access } = useAppContext();
  const { t } = useI18n();
  const inventory = useApi((signal) => loadInventory(client, orgs, signal), [client, orgs]);

  return (
    <>
      <PageHeader
        title={t("screen.overview")}
        screen="SC-01"
        icon="home"
        description={t("app.readOnlyNote")}
        actions={
          <button type="button" className="secondary" onClick={inventory.reload}>
            <Icon name="refresh" />
            {t("app.refresh")}
          </button>
        }
      />
      <AccessSummary access={access} />
      <AsyncContent
        state={inventory}
        isEmpty={(data) => data.length === 0}
        empty={<EmptyState>{t("overview.emptyOrgs")}</EmptyState>}
      >
        {(data) => data.map((item) => <OrgSection key={item.org.metadata.uid} inventory={item} />)}
      </AsyncContent>
    </>
  );
}

function AccessSummary({ access }: { access: AccessStatus }) {
  const { t } = useI18n();
  const id = useId();
  return (
    <section className="card" aria-labelledby={id}>
      <div className="card__header">
        <div className="section__header">
          <Icon name="shield" />
          <h2 id={id}>{t("access.title")}</h2>
        </div>
      </div>
      <Facts
        items={[
          [t("access.profile"), <code>{access.accessProfile}</code>],
          [t("access.origin"), <Ident value={access.managementOrigin} />],
          [t("access.tls"), <code>{access.managementTlsTermination}</code>],
          [t("access.adminMfa"), access.adminMfaConfigured ? t("app.yes") : t("app.no")],
          [t("access.rateLimit"), access.loginRateLimitEnabled ? t("app.yes") : t("app.no")],
          [t("access.isolation"), <code>{access.isolationProfile}</code>],
        ]}
      />
    </section>
  );
}

function OrgSection({ inventory }: { inventory: OrgInventory }) {
  const { t, formatNumber } = useI18n();
  const id = useId();
  const summary = summarize(inventory);
  const orgId = inventory.org.metadata.uid;
  const empty = summary.servers.total === 0 && summary.clusters.total === 0;

  return (
    <section className="section" aria-labelledby={id}>
      <div className="section__header">
        <Icon name="folder" />
        <h2 id={id}>{t("overview.inventoryOf", { name: inventory.org.metadata.name })}</h2>
      </div>
      {empty ? (
        <EmptyState command="codename server add">{t("overview.emptyInventory")}</EmptyState>
      ) : (
        <>
          <ul className={styles.stats}>
            <Stat icon="server" label={t("overview.servers")}>
              <Link to={{ name: "servers", params: { org: orgId } }}>
                {t("overview.readyOfTotal", {
                  ready: formatNumber(summary.servers.ready),
                  total: formatNumber(summary.servers.total),
                })}
              </Link>
              {summary.servers.attention > 0 ? (
                <span className={styles.attention}>
                  {t("overview.attentionCount", { count: formatNumber(summary.servers.attention) })}
                </span>
              ) : null}
            </Stat>
            <Stat icon="cluster" label={t("overview.clusters")}>
              {t("overview.readyOfTotal", {
                ready: formatNumber(summary.clusters.ready),
                total: formatNumber(summary.clusters.total),
              })}
              {summary.clusters.attention > 0 ? (
                <span className={styles.attention}>
                  {t("overview.attentionCount", { count: formatNumber(summary.clusters.attention) })}
                </span>
              ) : null}
            </Stat>
            <Stat icon="check" label={t("overview.workloadReady")}>{formatNumber(summary.servers.workloadReady)}</Stat>
            <Stat icon="activity" label={t("overview.lastSeen")}>
              <Time value={summary.lastSeenAt} />
            </Stat>
          </ul>
          {summary.complete ? null : (
            <p className="note">{t("app.partialCount", { count: formatNumber(summary.counted) })}</p>
          )}
          {summary.servers.workloadReady > 0 ? (
            <EmptyState icon="terminal" command="codename app deploy">
              {t("overview.nextDeploy")}
            </EmptyState>
          ) : (
            <p className="note">{t("overview.noWorkload")}</p>
          )}
          <AttentionTable orgId={orgId} items={summary.attention} />
        </>
      )}
    </section>
  );
}

function Stat({ icon, label, children }: { icon: IconName; label: string; children: ReactNode }) {
  return (
    <li className={styles.stat}>
      <span className={styles.statLabel}>
        {label}
        <Icon name={icon} />
      </span>
      <span className={styles.statValue}>{children}</span>
    </li>
  );
}

function AttentionTable({ orgId, items }: { orgId: string; items: readonly AttentionItem[] }) {
  const { t } = useI18n();
  const id = useId();
  if (items.length === 0) return <p className="note">{t("overview.noAttention")}</p>;
  return (
    <div className="table-wrap" role="region" aria-labelledby={id} tabIndex={0}>
      <table>
        <caption id={id}>{t("overview.attentionTitle")}</caption>
        <thead>
          <tr>
            <th scope="col">{t("overview.colName")}</th>
            <th scope="col">{t("overview.colKind")}</th>
            <th scope="col">{t("overview.colPhase")}</th>
            <th scope="col">{t("overview.colCondition")}</th>
            <th scope="col">{t("overview.colLastSeen")}</th>
            <th scope="col">{t("overview.colNext")}</th>
          </tr>
        </thead>
        <tbody>
          {items.map((item) => (
            <tr key={`${item.kind}:${item.uid}`}>
              <td className={styles.name}>{item.name}</td>
              <td>{item.kind === "server" ? t("overview.kindServer") : t("overview.kindCluster")}</td>
              <td>
                <PhaseBadge phase={item.phase} />
              </td>
              <td>
                {item.condition ? (
                  <span className={styles.condition} title={item.condition.message}>
                    <code>{item.condition.type}</code>
                    <span>{item.condition.message ?? item.condition.reason}</span>
                  </span>
                ) : (
                  "—"
                )}
              </td>
              <td>
                <Time value={item.lastSeenAt} />
              </td>
              <td>
                {item.kind === "server" ? (
                  <Link to={{ name: "server", params: { org: orgId, server: item.uid } }}>
                    {t("overview.openServer")}
                  </Link>
                ) : (
                  <Link to={{ name: "cluster", params: { org: orgId, cluster: item.uid } }}>
                    {t("overview.openCluster")}
                  </Link>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
