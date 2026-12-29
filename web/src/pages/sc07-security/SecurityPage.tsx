// SC-07 security and access. The console never requests token values.
import { KeyRound, ScrollText, ShieldAlert, ShieldCheck } from "lucide-react";
import type { AccessStatus } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { CopyButton } from "@/components/CopyButton";
import { DataTable } from "@/components/DataTable";
import { EmptyState } from "@/components/EmptyState";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
import { NextStep, NextSteps } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { PartialNote } from "@/components/PartialNote";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionBody, SectionNote } from "@/components/Section";
import { HeaderLink, TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { ToneBadge } from "@/components/PhaseBadge";
import { Code, Dash, YesNo } from "@/components/Values";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cn } from "@/lib/utils";
import { loadTokens, sortTokens, tokenState, type TokenState } from "./security";
import type { TokenMetadata } from "@/api/types";
import { isUuid, securityCli } from "@/lib/cli";
import { OrganizationAI, RevokeToken } from "./SecurityActions";
import { PasskeysSection } from "./PasskeysSection";
import { OIDCSection } from "./OIDCSection";
import { useExpiryClock } from "@/hooks/useExpiryClock";

export function SecurityPage({ params }: PageProps<"security">) {
  const { client } = useAppContext();
  const { t, formatNumber } = useI18n();
  const org = params.org;
  const access = useApi((signal) => client.get("/api/v1/access", { signal }), [client]);
  const organization = useApi((signal) => client.get("/api/v1/organizations/{orgId}", {
    path: { orgId: org }, signal,
  }), [client, org]);
  const tokens = useApi((signal) => loadTokens(client, org, signal), [client, org]);
  const reload = () => {
    access.reload();
    organization.reload();
    tokens.reload();
  };

  return (
    <>
      <PageHeader
        title={t("screen.security")}
        screen="SC-07"
        icon={ShieldCheck}
        description={t("security.description")}
        actions={
          <>
            <HeaderLink to={{ name: "audit", params: { org } }} icon={ScrollText}>
              {t("security.openAudit")}
            </HeaderLink>
            <RefreshButton onClick={reload} />
          </>
        }
      />
      <AsyncContent state={access}>{(data) => (
        <>
          <AccessSection access={data} />
          <PasskeysSection access={data} />
          <OIDCSection access={data} />
        </>
      )}</AsyncContent>
      <AsyncContent state={organization}>{(data) =>
        <OrganizationAI org={org} organization={data} reload={organization.reload} />}
      </AsyncContent>
      <AsyncContent
        state={tokens}
        isEmpty={(data) => data.complete && data.items.length === 0}
        empty={
          <Section icon={KeyRound} title={t("security.tokensTitle")} description={t("security.tokensHint")}>
            <EmptyState compact icon={KeyRound} command={securityCli.tokenCreate(org, "ai")}>
              {t("security.tokensEmpty")}
            </EmptyState>
          </Section>
        }
      >
        {(data) => (
          <>
            {data.complete ? null : (
              <PartialNote>{t("security.tokensPartial", { count: formatNumber(data.items.length) })}</PartialNote>
            )}
            {data.items.length ? <TokensTable org={org} tokens={data.items} reload={tokens.reload} /> : null}
          </>
        )}
      </AsyncContent>
      <ManageSection org={org} />
    </>
  );
}

function AccessSection({ access }: { access: AccessStatus }) {
  const { t } = useI18n();
  const exposed = access.publicExposure;
  const gap = exposed && (!access.adminMfaConfigured || !access.loginRateLimitEnabled);
  return (
    <>
      {exposed ? (
        <Alert role="note" className="border-warning/40 bg-warning/10 [&>svg]:text-warning">
          <ShieldAlert />
          <AlertTitle>{t("security.publicWarningTitle")}</AlertTitle>
          <AlertDescription>{gap ? t("security.publicGap") : t("security.publicWarning")}</AlertDescription>
        </Alert>
      ) : null}
      <Section icon={ShieldCheck} title={t("security.accessTitle")} description={t("security.accessHint")}>
        <SectionBody>
          <Facts
            label={t("security.accessTitle")}
            items={[
              [t("security.origin"), <Ident key="o" value={access.managementOrigin} className="max-w-[40ch]" />],
              [
                t("security.exposure"),
                // The same text and tone as the shell's indicator (ExposureIndicator).
                <ToneBadge key="e" tone={exposed ? "warn" : "ok"}>
                  {exposed ? t("exposure.public") : t("exposure.private")}
                </ToneBadge>,
              ],
              [t("security.profile"), <Code key="p">{access.accessProfile}</Code>],
              [t("security.listen"), <Code key="l">{access.listenAddresses.join(", ")}</Code>],
              [t("security.ports"), <Code key="po">{access.listenPorts.join(", ")}</Code>],
              [t("security.tls"), <Code key="t">{access.managementTlsTermination}</Code>],
              [
                t("security.mfa"),
                <YesNo key="m" value={access.adminMfaConfigured} yes={t("security.mfaYes")} no={t("security.mfaNo")} />,
              ],
              [
                t("security.rateLimit"),
                <YesNo
                  key="r"
                  value={access.loginRateLimitEnabled}
                  yes={t("security.rateLimitYes")}
                  no={t("security.rateLimitNo")}
                />,
              ],
              [t("security.isolation"), <Code key="i">{access.isolationProfile}</Code>],
              [t("security.openTailnet"), access.openTailnetAccepted === undefined ? <Dash key="ot" /> : <span key="ot">{access.openTailnetAccepted ? t("app.yes") : t("app.no")}</span>],
              [
                t("security.drEvidence"),
                <YesNo
                  key="dr"
                  value={access.drEvidenceConfigured}
                  yes={t("security.drEvidenceYes")}
                  no={t("security.drEvidenceNo")}
                />,
              ],
              [
                t("security.restoreLocked"),
                access.restoreLocked ? <ToneBadge key="rl" tone="warn">{t("security.locked")}</ToneBadge> : undefined,
              ],
              [
                t("security.upgradeLocked"),
                access.upgradeFailureLocked ? (
                  <ToneBadge key="ul" tone="warn">
                    {t("security.locked")}
                  </ToneBadge>
                ) : undefined,
              ],
            ]}
          />
          {access.managementTlsTermination === "edge" ? <SectionNote>{t("security.tlsEdgeNote")}</SectionNote> : null}
          {access.isolationProfile === "evaluation" ? <SectionNote>{t("security.evaluationNote")}</SectionNote> : null}
        </SectionBody>
      </Section>
      <NextStep command={securityCli.status()}>{t("security.nextStatus")}</NextStep>
    </>
  );
}

const STATE_TONE: Readonly<Record<TokenState, "ok" | "warn" | "neutral">> = {
  active: "ok",
  expired: "warn",
  revoked: "neutral",
  unknown: "warn",
};

function TokensTable({ org, tokens, reload }: { org: string; tokens: readonly TokenMetadata[]; reload: () => void }) {
  const { t, locale } = useI18n();
  const now = useExpiryClock(tokens.filter((token) => !token.revokedAt).map((token) => token.expiresAt), false);
  const rows = sortTokens(tokens, now);
  return (
    <Section icon={KeyRound} title={t("security.tokensTitle")} description={t("security.tokensHint")} count={rows.length} flush>
      <DataTable
        caption={t("security.tokensTitle")}
        minWidth="min-w-[56rem]"
        columns={[
          { label: t("security.colToken") },
          { label: t("security.colKind") },
          { label: t("security.colTarget") },
          { label: t("security.colScopes") },
          { label: t("security.colExpires") },
          { label: t("security.colState") },
        ]}
      >
        {rows.map((token) => {
          const state = tokenState(token, now);
          return (
            <TableRow key={token.uid} className={cn(state !== "active" && "opacity-70")}>
              <TableCell>
                <span className="inline-flex items-center gap-1">
                  <Ident value={token.uid} />
                  {isUuid(token.uid) ? <CopyButton text={token.uid} /> : null}
                </span>
              </TableCell>
              <TableCell>
                <Code>{token.kind}</Code>
              </TableCell>
              <TableCell>
                <TokenTarget org={org} token={token} />
              </TableCell>
              <TableCell>
                <ScopeList scopes={token.scopes} />
              </TableCell>
              <TableCell className="text-muted-foreground">
                <Time value={token.expiresAt} />
              </TableCell>
              <TableCell>
                <div className="flex flex-col items-start gap-1">
                  <ToneBadge tone={STATE_TONE[state]}>
                    {state === "active"
                      ? t("security.tokenActive")
                      : state === "expired"
                        ? t("security.tokenExpired")
                        : state === "revoked"
                          ? t("security.tokenRevoked")
                          : locale === "ko" ? "만료 시각 확인 필요" : "Check expiry time"}
                  </ToneBadge>
                  {state === "active" ? <RevokeToken org={org} token={token} reload={reload} /> : null}
                  {token.revokedAt ? (
                    <span className="text-xs text-muted-foreground">
                      {t("security.revokedAt")} <Time value={token.revokedAt} mode="relative" />
                    </span>
                  ) : null}
                </div>
              </TableCell>
            </TableRow>
          );
        })}
      </DataTable>
      <SectionBody>
        <SectionNote className="text-xs">{t("security.tokensMissing")}</SectionNote>
      </SectionBody>
    </Section>
  );
}

function TokenTarget({ org, token }: { org: string; token: TokenMetadata }) {
  const { t } = useI18n();
  if (token.projectRef && token.environmentRef) {
    return (
      <TextLink to={{ name: "environment", params: { org, project: token.projectRef, env: token.environmentRef } }}>
        <Ident value={token.environmentRef} className="max-w-[16ch]" />
      </TextLink>
    );
  }
  if (token.projectRef) {
    return <Ident value={token.projectRef} className="max-w-[16ch]" />;
  }
  if (token.environmentRef) return <Ident value={token.environmentRef} className="max-w-[16ch]" />;
  return <span className="text-muted-foreground">{t("security.wholeOrg")}</span>;
}

const SCOPES_SHOWN = 3;

function ScopeList({ scopes }: { scopes: TokenMetadata["scopes"] }) {
  const { t } = useI18n();
  if (!scopes || scopes.length === 0) return <Dash />;
  const shown = scopes.slice(0, SCOPES_SHOWN);
  const rest = scopes.length - shown.length;
  return (
    <ul className="flex max-w-[22rem] flex-wrap gap-x-2 gap-y-0.5" aria-label={t("security.colScopes")}>
      {shown.map((scope) => (
        <li key={scope}>
          <Code muted>{scope}</Code>
        </li>
      ))}
      {rest > 0 ? (
        <li className="text-xs text-muted-foreground">
          <details>
            <summary className="cursor-pointer rounded-sm underline underline-offset-2">
              {t("security.moreScopes", { count: rest })}
              <span className="sr-only"> {t("security.colScopes")}</span>
            </summary>
            <ul className="mt-1 flex flex-wrap gap-x-2 gap-y-0.5">
              {scopes.slice(SCOPES_SHOWN).map((scope) => (
                <li key={scope}><Code muted>{scope}</Code></li>
              ))}
            </ul>
          </details>
        </li>
      ) : null}
    </ul>
  );
}

function ManageSection({ org }: { org: string }) {
  const { t } = useI18n();
  return (
    <NextSteps label={t("security.manageTitle")}>
      <NextStep command={securityCli.tokenList(org)}>
        {t("security.nextList")}
      </NextStep>
      <NextStep command={securityCli.tokenCreate(org, "ai")}>{t("security.nextCreateAi")}</NextStep>
      <NextStep command={securityCli.tokenCreate(org, "pat")}>{t("security.nextCreatePat")}</NextStep>
      <NextStep command={securityCli.tokenCreate(org, "ci")}>{t("security.nextCreateCi")}</NextStep>
      <NextStep command={securityCli.tokenRevoke(undefined, org)}>{t("security.nextRevoke")}</NextStep>
      <NextStep command={securityCli.aiDisable(org)}>{t("security.nextAiDisable")}</NextStep>
    </NextSteps>
  );
}
