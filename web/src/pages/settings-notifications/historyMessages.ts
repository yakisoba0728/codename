import type { Locale } from "@/i18n/messages";

const ko = {
  superseded: "이후 시도 있음",
  noRetry: "예정된 자동 재시도 없음",
  retry: "자동 재시도 대기",
  wait: "전송 중이거나 자동 재시도가 남아 있습니다. 이력을 새로 고쳐 결과를 먼저 확인합니다.",
  test: "시험 전송은 새 사건을 만듭니다. 실패한 사건은 다시 보내지 않습니다.",
  credential: "웹훅 자격의 유효 기간과 수신 권한을 확인합니다.",
  rateLimit: "수신 측의 요청 한도와 제한 해제 시각을 확인합니다.",
  confirmReceipt: "수신 기록에서 사건 ID를 찾아 중복 처리를 방지합니다. 연결 상태와 응답 시간도 확인합니다.",
  receiver: "수신 서비스의 상태와 오류 기록을 확인합니다.",
  destination: "채널 설정과 수신 측의 요청 형식을 확인합니다.",
  inspect: "CLI에서 채널과 최근 전송 결과를 확인합니다.",
  active: "실패와 전달 기록 없음은 사용 중인 채널만 집계합니다.",
};

const en: Record<keyof typeof ko, string> = {
  superseded: "Later attempt recorded",
  noRetry: "No automatic retry scheduled",
  retry: "Awaiting automatic retry",
  wait: "A delivery or automatic retry is pending. Refresh the history to check its outcome first.",
  test: "A test sends a new event. It does not replay a failed event.",
  credential: "Check webhook credential validity and receiver permissions.",
  rateLimit: "Check the receiver’s request quota and when the limit resets.",
  confirmReceipt: "Look up the event ID in the receiver’s logs to avoid duplicate processing. Check connectivity and response times.",
  receiver: "Check the receiving service’s health and error logs.",
  destination: "Check the channel settings and the request format the receiver accepts.",
  inspect: "Inspect this channel and its recent attempts in the CLI.",
  active: "Failure and no-delivery counts include enabled channels only.",
};

export const historyMessages = { ko, en } satisfies Record<Locale, typeof ko>;
