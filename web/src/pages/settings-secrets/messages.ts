const ko = {
  inspect: "ID·세대와 변경 방법",
  generation: "시크릿 세대",
  usage: "사용처는 등록된 연결 기준입니다. 회수 전에는 앱 선언에 직접 적은 참조와 외부 연동도 확인합니다.",
  check: "변경 직전에 범위, 사용처, metadata.generation을 다시 확인합니다.",
  runtime: "기존 용도가 runtime일 때 쓰는 예시입니다. 원래 용도와 범위를 유지하고 CLI의 프로젝트·환경 기본값을 확인합니다.",
  blocked: "검토가 끝날 때까지 값 입력과 연결이 보류됩니다. 현재 세대와 영향 범위를 확인한 뒤 회수 계획을 만듭니다.",
  changed: "E-PLAN-003이 나오면 시크릿을 다시 조회하고 최신 세대로 계획을 새로 만듭니다.",
  newKey: "아래 예시는 새 runtime 키용입니다. 세대 0은 새 키에만 사용합니다. 기존 키는 해당 행에서 범위와 현재 세대를 확인합니다.",
  stdin: "표준 입력의 마지막 줄바꿈도 값에 포함됩니다. secret.txt는 본인만 읽을 수 있게 보호하고 사용 후 삭제합니다.",
  bind: "baseGeneration에는 대상 앱의 세대를, version에는 사용할 시크릿 버전 번호를 적습니다. 고정한 버전을 바꾸면 연결을 다시 적용하고 새 리비전을 배포합니다.",
  revoke: "회수는 모든 버전에 적용됩니다. 실행 중인 컨테이너에 이미 전달한 값은 남습니다. 적용 전에 status.subjectName이 시크릿 ID와 같은지 확인합니다.",
  review: "계획 ID와 digest, 대상, 변경 내용, 만료 시각을 대조합니다. AwaitingApproval이면 먼저 사람의 승인을 받습니다.",
  apply: "Ready 상태에서 원래 요청자가 적용합니다. 승인받은 계획에는 --approval-ref를 추가합니다. 사람이 값을 설정할 때는 새 MFA가 필요합니다.",
  partial: "나머지 참조는 CLI에서 조회합니다.",
};

const en: Record<keyof typeof ko, string> = {
  inspect: "ID, generation and changes",
  generation: "Secret generation",
  usage: "Usage lists registered bindings. Also check direct references in app declarations and external integrations before revoking.",
  check: "Recheck the scope, users and metadata.generation immediately before making a change.",
  runtime: "Use this example only for an existing runtime secret. Keep the original purpose and scope, and check the CLI’s project and environment defaults.",
  blocked: "New values and bindings are on hold. Check the current generation and affected services before planning revocation.",
  changed: "For E-PLAN-003, read the secret metadata again and create a new plan with the latest generation.",
  newKey: "This example creates a runtime key. Generation 0 is for new keys only. For an existing key, check its row for the scope and current generation.",
  stdin: "Standard input includes any trailing newline. Restrict secret.txt to your account and delete it after use.",
  bind: "Use the target app’s generation for baseGeneration and the secret’s version number for version. After changing a pinned version, apply the new binding and deploy a new revision.",
  revoke: "Revocation affects every version. Running containers retain values already delivered. Before applying, match status.subjectName to the secret ID.",
  review: "Check the plan ID, digest, target, changes and expiry. A plan in AwaitingApproval needs human approval first.",
  apply: "The original requester applies a Ready plan. Add --approval-ref for an approved plan. Setting a value as a person requires fresh MFA.",
  partial: "List the remaining references in the CLI.",
};

export const secretMessages = { ko, en };
