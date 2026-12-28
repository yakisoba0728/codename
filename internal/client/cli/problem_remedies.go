package cli

import "github.com/codename-dev/codename/internal/platform/errcode"

// problemRemedies holds one next step per code, following the 「조치」 column
// of docs/problems.md.
var problemRemedies = map[errcode.Code]translation{
	errcode.REQ001:      {"Check the IDs in the request path, the required headers and arguments, and the JSON syntax", "요청 경로의 ID, 필수 헤더와 인자, JSON 문법을 확인하세요"},
	errcode.REQ002:      {"Request the first page without a token, then continue with the same account and filters", "토큰 없이 첫 페이지를 받고 같은 계정과 조건으로 이어서 조회하세요"},
	errcode.REQ003:      {"Remove unneeded data; keep JSON bodies within 1 MiB", "불필요한 데이터를 빼고 JSON 본문을 1 MiB 이내로 줄이세요"},
	errcode.REQ004:      {"Send JSON with a single Content-Type: application/json and no compression or Content-Encoding", "Content-Type: application/json을 한 번만 지정하고 압축과 Content-Encoding을 빼세요"},
	errcode.REQ005:      {"Ask for application/json, or application/x-ndjson for streams", "일반 조회는 application/json, 스트림은 application/x-ndjson으로 요청하세요"},
	errcode.REQ006:      {"Fix the field named in the error path first, then check the target state and allowed fields", "오류에 표시된 필드부터 고치고 대상 상태와 허용 필드를 확인하세요"},
	errcode.AUTH001:     {"Run codename login for a human session, or replace the token with a valid one issued for this server", "사람은 codename login으로 다시 로그인하고, 자동화는 이 서버에 발급된 유효한 토큰으로 교체하세요"},
	errcode.AUTH002:     {"Compare the organization, project, and environment with the action, and ask an administrator for the minimum role needed", "조직·프로젝트·환경과 요청 동작을 대조하고 필요한 최소 권한을 관리자에게 요청하세요"},
	errcode.AUTH003:     {"Have the person who reviewed the target and plan run a fresh action-specific MFA (codename auth reauth)", "대상과 계획을 확인한 사람이 동작별 MFA를 새로 수행하세요 (codename auth reauth)"},
	errcode.AUTH004:     {"Lower the number of parallel requests and retry with a longer interval after Retry-After", "병렬 요청 수를 줄이고 Retry-After가 지난 뒤 간격을 늘려 다시 요청하세요"},
	errcode.AUTH005:     {"Check the file the credential was first saved to and codename token list; if the value is lost, revoke that token and issue a new one", "처음 저장한 파일과 codename token list를 확인하세요. 값을 잃었다면 해당 토큰을 회수하고 새로 발급하세요"},
	errcode.RES001:      {"Confirm the ID in the selected environment's list; if it is not there, ask the owner to check the target and read access", "선택한 환경의 목록에서 ID를 확인하세요. 없으면 소유자에게 대상과 조회 권한을 확인하세요"},
	errcode.RES002:      {"Find the blocking operation or route in operationRef or remedies, resolve the conflict, then plan again from the latest state", "operationRef나 remedies에서 선행 작업·라우트를 확인하고 충돌을 해소한 뒤 최신 상태로 다시 계획하세요"},
	errcode.PLAN001:     {"Review the target and diff again with codename plan show and use only the status.digest of the plan you approved", "codename plan show로 대상과 차이를 다시 검토하고 동의한 계획의 status.digest만 사용하세요"},
	errcode.PLAN002:     {"Create a new plan and finish review and approvals before expiresAt", "새 계획을 만들고 expiresAt 안에 검토와 필요한 승인을 마치세요"},
	errcode.PLAN003:     {"Re-create the plan from the latest target and policy, then review it with codename plan show", "최신 대상과 정책으로 계획을 다시 만들고 codename plan show로 검토하세요"},
	errcode.PLAN004:     {"Compare the original request's target and body; use a new idempotency key only for a genuinely different change", "원래 요청의 대상과 본문을 대조하고, 별개 변경일 때만 새 멱등 키를 쓰세요"},
	errcode.PLAN005:     {"Follow the existing operation in the plan's status.operationRef with codename operation show", "계획의 status.operationRef로 codename operation show를 실행해 기존 작업을 추적하세요"},
	errcode.PLAN006:     {"Pass the reviewed digest with --plan-digest or the strong ETag with --if-match", "검토한 다이제스트를 --plan-digest로 전달하거나 강한 ETag를 --if-match로 전달하세요"},
	errcode.PLAN007:     {"Check the approver and reason, revise the change, and have a new plan reviewed", "승인자와 거부 사유를 확인하고 변경을 수정한 뒤 새 계획을 검토받으세요"},
	errcode.APPROVAL001: {"Check status.requiredApprovals; once the required people approve the same plan, resume applying before it expires", "status.requiredApprovals를 확인하세요. 필요한 사람이 같은 계획을 승인하면 기한 내에 적용을 재개하세요"},
	errcode.APPROVAL002: {"Compare the actual change list and count, then obtain the confirmation or human approval the current plan requires", "실제 변경 목록과 건수를 대조하고 현재 계획이 요구하는 확인 또는 사람 승인을 받으세요"},
	errcode.APPROVAL003: {"Look up the result of the earlier apply first; confirm any further change separately", "앞선 적용 결과부터 조회하세요. 추가 변경이 필요하면 별도로 확인받으세요"},
	errcode.AI001:       {"Stop write automation and ask an organization administrator about the policy and the changes a person must make", "쓰기 자동화를 멈추고 조직 관리자에게 정책과 사람이 처리할 변경을 확인하세요"},
	errcode.AI002:       {"State the target scope explicitly and check that the tool that created the plan is allowed on both the token and the session", "대상 범위를 명시하고 계획을 만든 도구가 토큰과 세션 양쪽에 허용되는지 확인하세요"},
	errcode.AI003:       {"Make fewer calls and wait for running operations to finish or the limit to recover", "호출을 줄이고 기존 작업이 끝나거나 한도가 회복될 때까지 기다리세요"},
	errcode.MCP001:      {"Check the registered tools and their inputSchema, and drop human-only headers and unsupported arguments", "등록된 도구와 inputSchema를 확인하고 사람 전용 헤더와 미지원 인자를 빼세요"},
	errcode.MCP002:      {"Check the management address, CA, and stdio in the MCP run settings; narrow the query if the response is large", "MCP 실행 설정에서 관리 주소·CA와 표준 입출력을 점검하세요. 응답이 크면 조회 범위를 줄이세요"},
	errcode.WORK001:     {"Stop duplicate submissions and compare the operation ID, step, and original plan with the operator", "중복 제출을 멈추고 작업 ID와 단계, 원래 계획을 운영자와 대조하세요"},
	errcode.WORK002:     {"Check status.phase and status.reason with codename operation show; if the reason is result-unknown, reconnect the node and wait for its report", "codename operation show로 status.phase와 status.reason을 확인하세요. result-unknown이면 노드를 재연결하고 결과 보고를 기다리세요"},
	errcode.WORK003:     {"Check the cancellation reason, what was already applied, and current authority, then plan only the remaining changes", "취소 사유와 이미 적용된 범위, 현재 권한을 확인하고 남은 변경만 계획하세요"},
	errcode.AGENT001:    {"Compare the target and the full fingerprint as in the node enrollment procedure; stop approving on any mismatch", "노드 등록 절차에 따라 대상과 지문 전체를 대조하세요. 불일치하면 승인을 중단하세요"},
	errcode.AGENT002:    {"Synchronize the node clock and check that the agent version and roles support the required capability", "노드 시간을 동기화하고 에이전트 버전과 역할이 필요한 기능을 지원하는지 확인하세요"},
	errcode.AGENT003:    {"Stop resending the earlier work, keep local records, and compare trust generation and latest checkpoint with the operator", "이전 작업의 재전송을 멈추고 로컬 기록을 보존한 채 운영자와 신뢰 세대·최신 체크포인트를 대조하세요"},
	errcode.RUN001:      {"Check the runtime and supported features of the placement target, then change the target or app settings", "배치 대상의 런타임과 지원 기능을 확인하고 대상이나 앱 설정을 바꾸세요"},
	errcode.BUILD001:    {"Check the source revision and build command of the failed step, and compare the expected image with the actual output", "실패한 단계의 소스 리비전과 빌드 명령을 확인하고 예상한 이미지와 실제 결과물을 대조하세요"},
	errcode.BUILD002:    {"Remove unneeded build steps and temporary files from the final image; reduce build parallelism if memory ran out", "불필요한 빌드 단계와 최종 이미지의 임시 파일을 없애세요. 메모리가 부족하면 빌드 병렬 작업 수를 줄이세요"},
	errcode.RUN002:      {"Check the state with codename app status, then the readiness path, port, and isolation settings", "codename app status로 상태를 확인하고 준비 검사 경로와 포트, 격리 설정을 점검하세요"},
	errcode.ROUTE001:    {"Compare the management address with codename route list and choose another available hostname", "관리 주소와 codename route list를 대조하고 사용 가능한 별도 호스트를 선택하세요"},
	errcode.ROUTE002:    {"Check the DNS target, backend readiness, and certificate hostname and expiry, then verify with codename route verify", "DNS 대상, 백엔드 준비 상태, 인증서의 호스트 이름과 만료일을 점검한 뒤 codename route verify로 검증하세요"},
	errcode.DNS001:      {"Compare the authoritative DNS marker and value with the plan, and keep the existing record until its owner is confirmed", "권위 DNS의 표식과 값을 계획과 비교하고 소유자가 확인될 때까지 기존 레코드를 보존하세요"},
	errcode.DNS002:      {"Compare authoritative and public resolver answers and check the remaining records after the TTL passes", "권위 서버와 공용 리졸버의 응답을 비교하고 TTL이 지난 뒤 남은 레코드를 확인하세요"},
	errcode.TUN001:      {"Check status with codename tunnel show: connector connection, rotation progress, and the public path", "codename tunnel show로 커넥터 연결과 교체 진행 상황, 공개 경로를 확인하세요"},
	errcode.PROVIDER001: {"Fix the target account and permission scope, then verify with codename provider-account verify", "대상 계정과 권한 범위를 바로잡은 뒤 codename provider-account verify로 검증하세요"},
	errcode.PROVIDER002: {"Check the provider status and the actual resources to see whether the change landed; stop duplicate changes if unclear", "공급자 상태와 실제 자원을 조회해 변경이 반영됐는지 확인하세요. 불명확하면 중복 변경을 멈추세요"},
	errcode.SECRET001:   {"Without printing the value, check the reference ID, current version, allowed purpose, and target; run the required action-specific MFA", "값을 출력하지 말고 참조 ID와 유효 버전, 허용 용도와 대상을 확인하세요. 필요한 동작별 MFA를 수행하세요"},
	errcode.BACKUP001:   {"Stop the restore, compare the source installation and signed manifest, and choose an integrity-verified backup", "복원을 중단하고 원본 설치와 서명된 매니페스트를 대조해 무결성을 검증한 백업을 선택하세요"},
	errcode.BACKUP002:   {"Configure a destination separate from the database backup and verify it with codename-server checkpoint destination verify", "DB 백업과 분리된 위치를 설정하고 codename-server checkpoint destination verify로 검증하세요"},
	errcode.RECOVERY001: {"Pause the recovery cutover, verify the latest checkpoint, and confirm the previous host can no longer write", "복구 전환을 멈추고 최신 체크포인트를 검증하며 이전 호스트가 더 이상 쓸 수 없는지 확인하세요"},
	errcode.RECOVERY002: {"Give the two destinations independent credentials and verify access and separation again", "두 저장 위치에 서로 독립된 자격을 지정하고 접근 권한과 분리 여부를 다시 검증하세요"},
	errcode.STREAM001:   {"Note the possible gap, keep the original filters, and pass firstAvailableCursor as --cursor to read the remaining records", "누락 가능 구간을 기록하고, 원래 조건을 유지한 채 firstAvailableCursor를 --cursor에 넣어 남은 기록부터 읽으세요"},
	errcode.STREAM002:   {"Stop automatic reconnects, check read access to the target, and reconnect once access is restored", "자동 재연결을 멈추고 대상의 조회 권한을 확인한 뒤 권한이 회복되면 새로 연결하세요"},
	errcode.PLATFORM001: {"Check the operation state first and give the request ID and time to the operator", "작업 상태를 먼저 조회하고 요청 ID와 발생 시각을 운영자에게 전달하세요"},
	errcode.PLATFORM002: {"Wait, then check whether the change was accepted; resume logs from the cursor of the last fully read record", "잠시 기다린 뒤 변경 접수 여부를 확인하세요. 앱 로그는 마지막으로 온전히 읽은 레코드의 커서부터 이어 읽으세요"},
	errcode.CLI001:      {"Compare with --help and docs/cli.md connection settings; for destructive changes, type the exact target name in --confirm", "--help와 연결 설정 문서를 대조하세요. 파괴적 변경은 대상 이름을 검토한 뒤 --confirm에 정확히 입력하세요"},
	errcode.CLI002:      {"The remote operation may still be running; resume waiting with codename operation wait <operation-id>", "원격 작업은 계속될 수 있습니다. codename operation wait <operation-id>로 대기만 재개하세요"},
}

// remedyFor prefers the remedy of the failing case, then the one of its code.
func (s *session) remedyFor(problem *failure) string {
	if problem.remedy != "" {
		return s.formatted(problem.remedy, problem.args)
	}
	if text, ok := problemRemedies[problem.code]; ok {
		return s.message(text.en, text.ko)
	}
	return s.t("problem.remedy-value")
}
