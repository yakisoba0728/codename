import { Terminal } from "lucide-react";
import { Command } from "@/components/Command";
import { Section } from "@/components/Section";
import { useI18n } from "@/i18n/I18nProvider";

const guide = {
  ko: {
    title: "터미널에서 첫 배포 이어가기",
    description: "Ready와 done을 확인하고 복구 파일을 오프라인에 보관한 뒤 진행하세요.",
    profile: "접속 프로필과 작업 범위",
    login: "설치 호스트에서 키링을 잠금 해제한 일반 사용자로 실행하세요. 계정과 컨텍스트 이름은 환경에 맞게 바꾸고, 프로젝트와 환경을 각각 확인합니다.",
    resume: "이미 로그인했다면 상태부터 조회하세요. 중단된 작업이 있으면 해당 작업의 결과부터 확인합니다.",
    node: "워크로드 노드 연결",
    verify: "새 노드에만 가입 파일을 발급하세요. 신뢰하는 노드 터미널에서 가입 ID와 CSR 지문 전체를 별도로 대조한 뒤 승인합니다.",
    hello: "Hello 첫 배포와 복귀",
    trust: "설치 호스트에서 별도 경로로 신뢰한 설치기를 사용하세요. CI에서 받은 파일 해시와 공개 키 지문을 각각 대조한 뒤 키를 등록합니다.",
    deploy: "노드가 Ready이면 승인 서명이 있는 매니페스트 다이제스트로 Hello를 배포하세요. 복귀할 때는 상태에 표시된 rollbackRevision과 원래 리비전을 대조합니다.",
  },
  en: {
    title: "Continue the first deployment in a terminal",
    description: "Check for Ready and done, then store both recovery files offline before continuing.",
    profile: "Connection profile and scope",
    login: "On the install host use a regular account with an unlocked keyring. Adjust the account and context names. Review the project and environment separately.",
    resume: "Already signed in? Check status first. If a command was interrupted, check the operation result before continuing.",
    node: "Connect a workload node",
    verify: "Issue enrollment files only for a new node. Independently compare the enrollment ID and full CSR fingerprint from a trusted node terminal before approval.",
    hello: "Deploy and restore Hello",
    trust: "On the installation host, use the independently trusted installer. Compare the CI file hash and public key fingerprint separately before registering the key.",
    deploy: "When the node is Ready, deploy Hello using its approved manifest digest. Before restoring, compare rollbackRevision in status with the original revision.",
  },
} as const;

// Only fixed instructions belong here. The terminal owns the session, the
// operator's trust decisions and all changes. Nothing is inferred from setup.
export function FirstDeploymentGuide() {
  const { locale } = useI18n();
  const text = guide[locale];
  return (
    <Section icon={Terminal} title={text.title} description={text.description}>
      <ol className="divide-y text-sm leading-relaxed">
        <li className="flex flex-col gap-2 pb-4">
          <h3 className="font-medium">1. {text.profile}</h3>
          <p>{text.login}</p>
          <Command>codename first-run --local --context team --account owner</Command>
          <p>{text.resume}</p>
          <Command>codename first-run status --context team</Command>
        </li>
        <li className="flex flex-col gap-2 py-4">
          <h3 className="font-medium">2. {text.node}</h3>
          <p>{text.verify}</p>
          <Command>codename first-run join --help</Command>
          <Command>codename first-run approve --help</Command>
        </li>
        <li className="flex flex-col gap-2 pt-4">
          <h3 className="font-medium">3. {text.hello}</h3>
          <p>{text.trust}</p>
          <Command>sudo /usr/bin/python3 -I /root/install.py trust --help</Command>
          <p>{text.deploy}</p>
          <Command>codename first-run hello --help</Command>
        </li>
      </ol>
    </Section>
  );
}
