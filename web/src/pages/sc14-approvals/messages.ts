const ko = {
  planExpires: "계획 만료 시각",
  requestExpires: "승인 요청 만료 시각",
  earlier: "계획이 먼저 만료됩니다. 이 시각이 지나면 승인을 사용할 수 없습니다.",
  retryPlan: "계획 조회에 실패했습니다. 새로 고침으로 요청과 계획을 다시 확인합니다.",
  checkRequest: "CLI에서 요청의 현재 상태와 계획 ID, digest를 확인합니다.",
  reviewed: "요청자의 검토 자료와 대조한 뒤 승인·거부 명령 보기",
  pending: "요청과 계획의 상태를 다시 확인합니다. 결정할 수 있는 계획의 상태는 AwaitingApproval입니다.",
  approved: "원래 요청자가 같은 ID와 digest의 계획을 다시 조회합니다. 상태가 Ready이면 새로 고침해 적용 명령을 확인합니다.",
  invalid: "요청 ID, 계획 ID, digest 또는 만료 시각을 확인할 수 없습니다. 새로 고침한 뒤 요청자와 대조합니다.",
  destructive: "적용하기 전에 계획의 status.subjectName과 실제 대상을 대조합니다. CLI에서 대상 이름을 직접 확인해야 합니다.",
};

const en: Record<keyof typeof ko, string> = {
  planExpires: "Plan expires",
  requestExpires: "Approval request expires",
  earlier: "The plan expires first. The approval cannot be used after this time.",
  retryPlan: "Could not load the plan. Refresh to check the request and plan again.",
  checkRequest: "Check the current request state, plan ID and digest in the CLI.",
  reviewed: "Show decision commands after checking the requester’s review materials",
  pending: "Check the request and plan again. The plan must be AwaitingApproval for a decision.",
  approved: "The original requester should check the same plan ID and digest again. Once the plan is Ready, refresh to see the apply command.",
  invalid: "The request ID, plan ID, digest or expiry could not be verified. Refresh and check with the requester.",
  destructive: "Compare status.subjectName with the intended target before applying. The CLI requires confirmation of the target name.",
};

export const approvalMessages = { ko, en };
