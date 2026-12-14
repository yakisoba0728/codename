// Small pieces SC-12's pages share: the derived states of a route as badges.
import { ToneBadge } from "@/components/PhaseBadge";
import { useI18n } from "@/i18n/I18nProvider";
import type { MessageKey } from "@/i18n/messages";
import type { Tone } from "@/lib/phase";
import type { Certificate, CertificateKind, DnsSummary, OwnershipState } from "./domains";

const OWNERSHIP_TONE: Readonly<Record<OwnershipState, Tone>> = { verified: "ok", pending: "progress", failed: "bad", unknown: "warn" };
const OWNERSHIP_TEXT: Readonly<Record<OwnershipState, MessageKey>> = {
  verified: "domains.ownership.verified",
  pending: "domains.ownership.pending",
  failed: "domains.ownership.failed",
  unknown: "domains.ownership.unknown",
};

export function OwnershipBadge({ state }: { state: OwnershipState }) {
  const { t } = useI18n();
  return <ToneBadge tone={OWNERSHIP_TONE[state]}>{t(OWNERSHIP_TEXT[state])}</ToneBadge>;
}

const CERT_TONE: Readonly<Record<CertificateKind, Tone>> = {
  ready: "ok",
  managed: "ok",
  expiring: "warn",
  expired: "bad",
  failed: "bad",
  unknown: "warn",
};
export const CERT_TEXT: Readonly<Record<CertificateKind, MessageKey>> = {
  ready: "domains.cert.ready",
  expiring: "domains.cert.expiring",
  expired: "domains.cert.expired",
  failed: "domains.cert.failed",
  managed: "domains.cert.managed",
  unknown: "domains.cert.unknown",
};

export function CertificateBadge({ certificate }: { certificate: Certificate }) {
  const { t } = useI18n();
  return <ToneBadge tone={CERT_TONE[certificate.kind]}>{t(CERT_TEXT[certificate.kind])}</ToneBadge>;
}

const DNS_TONE: Readonly<Record<DnsSummary, Tone>> = { verified: "ok", pending: "progress", failed: "bad", unknown: "warn" };
const DNS_TEXT: Readonly<Record<DnsSummary, MessageKey>> = {
  verified: "domains.dns.verified",
  pending: "domains.dns.pending",
  failed: "domains.dns.failed",
  unknown: "domains.dns.unknown",
};

export function DnsSummaryBadge({ summary }: { summary: DnsSummary }) {
  const { t } = useI18n();
  return <ToneBadge tone={DNS_TONE[summary]}>{t(DNS_TEXT[summary])}</ToneBadge>;
}

/** A provider account's type as the provider's product name (a brand name, not translated). */
export function providerName(type: "cloudflare" | "tailscale"): string {
  return type === "cloudflare" ? "Cloudflare Tunnel" : "Tailscale";
}
