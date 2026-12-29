import { Users } from "lucide-react";
import { PageHeader } from "@/components/PageHeader";
import { TextLink } from "@/components/TextLink";
import { UntrustedText } from "@/components/UntrustedText";
import { useI18n } from "@/i18n/I18nProvider";
import { AcceptInvitationPanel, MembersPanel, ReaderPanel } from "@/pages/settings-members";
import { useAppContext } from "../AppContext";
import type { PageProps } from "../page";

function SharedOrganizationLinks({ selected }: { selected?: string | undefined }) {
  const { t } = useI18n();
  const { sharedOrgs = [] } = useAppContext();
  if (!sharedOrgs.length) return null;
  return (
    <nav aria-label={t("screen.sharedProjects")} className="space-y-2 rounded-xl border bg-card p-4">
      <h2 className="font-semibold">{t("screen.sharedProjects")}</h2>
      <ul className="flex flex-wrap gap-x-5 gap-y-2 text-sm">
        {sharedOrgs.map(({ metadata: { name, uid } }) => {
          const label = <UntrustedText text={name} source="organization" />;
          return (
            <li key={uid} className="min-w-0">
              {uid === selected ? <strong aria-current="page">{label}</strong> :
                <TextLink to={{ name: "projects", params: { org: uid } }}>{label}</TextLink>}
            </li>
          );
        })}
      </ul>
    </nav>
  );
}

export function MembersPage({ params }: PageProps<"members">) {
  const { t } = useI18n();
  const { currentOrg } = useAppContext();
  return (
    <>
      <PageHeader title={t("screen.members")} icon={Users} screen="SC-07" />
      {currentOrg?.metadata.uid === params.org ? <MembersPanel orgId={params.org} /> : null}
      <SharedOrganizationLinks />
      <AcceptInvitationPanel />
    </>
  );
}

export function SharedProjects({ orgId }: { orgId: string | undefined }) {
  const { t, locale } = useI18n();
  const { sharedOrgs = [], orgsComplete } = useAppContext();
  const selected = orgId ? sharedOrgs.find((org) => org.metadata.uid === orgId) : sharedOrgs[0];
  return (
    <>
      <PageHeader title={t("screen.sharedProjects")} icon={Users} />
      {!orgsComplete ? (
        <p role="status">{locale === "ko" ? "조직 목록의 일부만 불러왔습니다." : "Only part of the organization list was loaded."}</p>
      ) : null}
      {sharedOrgs.length > 1 || !selected ? <SharedOrganizationLinks selected={selected?.metadata.uid} /> : null}
      {selected ? (
        <ReaderPanel key={selected.metadata.uid} orgId={selected.metadata.uid} />
      ) : (
        <p role="status" className="text-sm text-muted-foreground">
          {locale === "ko" ? "이 계정으로 열 수 있는 프로젝트를 선택하거나 초대를 수락하세요." :
            "Select an available project or accept an invitation to get access."}
        </p>
      )}
      <AcceptInvitationPanel />
    </>
  );
}
