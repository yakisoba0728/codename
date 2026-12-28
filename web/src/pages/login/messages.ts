const ko = {
  account: "계정은 앞뒤 공백을 제외하고 1~254자로 입력합니다.",
  password: "비밀번호는 1~1,024자로 입력합니다.",
  both: "코드가 두 개 입력됐습니다. 사용할 코드 하나만 남기고 다른 칸을 비웁니다.",
  missing: "인증 앱의 6자리 코드 또는 복구 코드를 입력합니다.",
  totp: "인증 앱에 표시된 숫자 6자리를 입력합니다. 앞자리 0도 포함합니다.",
  recovery: "복구 코드 한 개를 처음부터 끝까지 입력합니다(16~128자).",
  recoveryHint: "복구 코드는 한 번만 쓸 수 있습니다. 사용하면 이 계정의 기존 세션이 종료됩니다.",
  expires: "이번 로그인 요청의 만료 시각",
  clock: "기기 시각과 로그인 요청의 만료 시각이 맞지 않습니다. 기기의 자동 시간 설정을 확인합니다.",
  expired: "로그인 요청이 만료됐습니다. 비밀번호를 다시 입력해 새 요청을 시작합니다.",
  rejected: "로그인 요청을 확인할 수 없습니다. 비밀번호를 다시 입력해 새 요청을 시작합니다.",
  origin: "설치할 때 설정한 관리 주소와 현재 주소의 프로토콜, 호스트, 포트가 같은지 확인합니다.",
  retryTotp: "인증 앱의 시각을 확인하고 새 코드가 표시되면 다시 입력합니다.",
  retryRecovery: "아직 사용하지 않은 복구 코드인지 확인합니다.",
  uncertain: "로그인 결과를 확인하지 못했습니다. 복구 코드가 이미 사용됐을 수 있습니다. 다른 코드를 쓰기 전에 로그인 상태를 확인합니다.",
  limited: "요청이 너무 많습니다. 잠시 기다린 뒤 다시 시도합니다.",
};

const en: Record<keyof typeof ko, string> = {
  account: "Enter an account name of 1 to 254 characters, excluding leading and trailing spaces.",
  password: "Enter a password of 1 to 1,024 characters.",
  both: "Both codes are filled in. Clear the field you don’t want to use.",
  missing: "Enter a six-digit authenticator code or a recovery code.",
  totp: "Enter all six digits from your authenticator, including any leading zeros.",
  recovery: "Enter one complete recovery code (16 to 128 characters).",
  recoveryHint: "Each recovery code works once. Using one signs this account out of its existing sessions.",
  expires: "This sign-in request expires at",
  clock: "The expiry time looks out of sync with this device. Check the automatic time settings.",
  expired: "This sign-in request expired. Enter your password again to start a new one.",
  rejected: "This sign-in request could not be verified. Enter your password again to start a new one.",
  origin: "Check that the protocol, host and port match the management address configured during installation.",
  retryTotp: "Check your authenticator’s clock and try again when a new code appears.",
  retryRecovery: "Check that the recovery code has not already been used.",
  uncertain: "The sign-in result is unknown. The recovery code may have been used. Check your sign-in status before using another code.",
  limited: "Too many requests. Wait a while before trying again.",
};

export type LoginMessage = keyof typeof ko;
export const loginMessages = { ko, en };
