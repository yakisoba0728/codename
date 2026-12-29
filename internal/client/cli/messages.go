package cli

import (
	"fmt"
	"strings"
)

type translation struct{ en, ko string }

var messages = map[string]translation{
	"template.catalog":                {"The bundled development catalog is invalid or expired. Check the clock and obtain a current CLI build.", "내장 개발용 카탈로그를 확인할 수 없거나 만료되었습니다. 시계와 CLI 최신 빌드를 확인하세요."},
	"template.pin":                    {"Select an unrevoked name, version and template digest from codename template list.", "codename template list에서 철회되지 않은 이름·판본·템플릿 다이제스트를 선택하세요."},
	"template.target":                 {"Obtain a fresh report from codename-agent template-target on the enrolled workload server. Check the server and agent identities.", "등록한 워크로드 서버에서 codename-agent template-target으로 새 관측 파일을 만들고 서버·에이전트 신원을 확인하세요."},
	"template.resources":              {"Check the Docker workload version, architecture, capabilities and minimum resources in codename template show.", "codename template show에서 Docker 워크로드 버전·아키텍처·필수 기능·최소 자원을 확인하세요."},
	"template.claim":                  {"Use an unused ReadWriteOnce claim on this server with at least the template's minimum size.", "같은 서버의 미사용 ReadWriteOnce 볼륨 중 템플릿 최소 용량 이상을 지정하세요."},
	"template.secret":                 {"Use a separate, current operator-provided runtime SecretRef in this environment.", "같은 환경에 운영자가 등록한 유효한 런타임 시크릿 참조를 각각 지정하세요."},
	"template.review":                 {"Check the target and references again, then review a new creation plan.", "대상과 참조 상태를 다시 확인한 뒤 새 생성 계획을 검토하세요."},
	"scope.unknown":                   {"The selected ID is unavailable in this scope.", "선택한 범위에서 해당 ID를 확인할 수 없습니다."},
	"scope.session":                   {"Use a saved human login without CODENAME_TOKEN to select a default scope.", "CODENAME_TOKEN을 해제하고 사람 계정으로 로그인한 컨텍스트에서 기본 범위를 선택하세요."},
	"scope.environment":               {"A CODENAME_* scope variable would override this selection. Clear the conflicting variable first.", "CODENAME_* 환경 변수가 새 범위보다 우선합니다. 충돌하는 변수를 먼저 해제하세요."},
	"scope.organization":              {"This context already belongs to another organization. Choose a different login context.", "이 컨텍스트에 다른 조직이 지정돼 있습니다. 별도 로그인 컨텍스트를 사용하세요."},
	"ref.choice":                      {"Select one resource by name or ID.", "이름 또는 ID 중 하나만 지정하세요."},
	"ref.retry":                       {"Use immutable IDs when replaying a request with a fixed key.", "같은 요청 키로 재시도할 때는 리소스 ID를 사용하세요."},
	"ref.missing":                     {"No exact match in the selected scope. Check the resource list and context.", "현재 범위에서 일치하는 이름을 찾지 못했습니다. 리소스 목록과 컨텍스트를 확인하세요."},
	"ref.ambiguous":                   {"Several resources match this name. Choose an ID from the resource list.", "같은 이름이 여러 개입니다. 목록에서 ID를 확인해 지정하세요."},
	"app.name-conflict":               {"Use one application selector. For a pinned retry, use the application ID.", "앱 대상을 하나만 지정하세요. 요청 키로 재시도할 때는 앱 ID를 사용하세요."},
	"app.placement-required":          {"Choose --placement-name or --placement-id from codename app status. For a fixed request key use --placement-id.", "codename app status에서 배치를 확인하고 --placement-name 또는 --placement-id를 지정하세요. 요청 키를 고정할 때는 --placement-id를 사용하세요."},
	"app.placement-missing":           {"No placement ID matches this name in codename app status.", "codename app status에 이 이름과 일치하는 배치 ID가 없습니다."},
	"app.placement-service":           {"The selected placement belongs to a different service. Check codename app status.", "선택한 배치는 다른 서비스에 속합니다. codename app status에서 확인하세요."},
	"app.restart-target":              {"Select a service or placement, or use --all on its own to restart the entire application.", "서비스나 배치를 선택하거나 앱 전체를 재시작하려면 --all만 사용하세요."},
	"app.rollback-source":             {"Choose exactly one of --previous and --revision-id.", "--previous와 --revision-id 중 하나만 지정하세요."},
	"app.deploy-source":               {"Choose one source. Use --digest with an optional registry, --source-sha with an optional --build-pool-id, or --revision-id alone.", "배포 원본 하나를 선택하세요. --digest에는 레지스트리를, --source-sha에는 --build-pool-id를 추가할 수 있습니다. --revision-id는 단독으로 사용하세요."},
	"query.time-range":                {"--until must be later than --from. Use RFC 3339 timestamps.", "--until은 --from보다 늦어야 합니다. RFC 3339 시각을 사용하세요."},
	"query.stream-window":             {"Choose a time range of at most 24 hours.", "조회 기간은 최대 24시간입니다."},
	"query.page-size":                 {"Choose a page size from 1 to 100.", "페이지 크기는 1~100 사이로 지정하세요."},
	"query.log-limit":                 {"Choose a record limit from 1 to 1000.", "레코드 수는 1~1000 사이로 지정하세요."},
	"node.config":                     {"Write a new workload or edge node install JSON file separately from the enrollment token", "워크로드 또는 에지 노드 설치 JSON을 등록 토큰과 별도 새 파일에 저장"},
	"node.size":                       {"Node configuration exceeds 64 KiB. Shorten paths or reduce the number of peers and reserved hosts.", "노드 설정이 64 KiB를 초과합니다. 경로를 줄이거나 허용 주소와 예약 호스트 수를 줄이세요."},
	"node.installation":               {"Installation UUID verified with the control plane operator", "설치 관리자가 확인한 설치 UUID"},
	"node.trust":                      {"Current installation trust generation", "설치의 현재 신뢰 세대"},
	"node.key":                        {"Verified binary Ed25519 work public key (.pub, 32 bytes)", "검증한 바이너리 Ed25519 작업 공개 키(.pub, 32바이트)"},
	"node.key-id":                     {"Active work signing key ID", "현재 작업 서명 키 ID"},
	"node.ca":                         {"Absolute path to the public node CA on the destination Linux node", "설치할 Linux 노드에서 공개 노드 CA를 둘 절대 경로"},
	"node.socket":                     {"Absolute path to the Docker socket on the destination Linux node", "설치할 Linux 노드의 Docker 소켓 절대 경로"},
	"node.gateway":                    {"Operational mTLS origin, defaulting to the enrollment host on port 7443", "운영 mTLS 원본 주소, 기본값은 등록 호스트의 7443 포트"},
	"node.outputs":                    {"Supply both --credential-file and --node-config-file as distinct new files", "--credential-file과 --node-config-file에 서로 다른 새 파일 경로를 지정하세요"},
	"node.role":                       {"Select a single Server role (workload or edge) and use only its installation options.", "Server 역할로 workload 또는 edge 하나를 선택하고 해당 역할의 설치 옵션만 지정하세요."},
	"node.placement":                  {"Check the organization and server. Exactly one matching Docker placement target is required", "조직과 서버를 확인하세요. 일치하는 Docker 배치 대상이 정확히 하나여야 합니다"},
	"node.issued":                     {"The issued metadata cannot produce a node configuration. Check enrollment state before requesting a new token", "노드 설정을 만들 수 없는 발급 메타데이터입니다. 새 토큰 요청 전 등록 상태를 확인하세요"},
	"auth.password-file":              {"With --account and --totp-file, read the password from a private file", "--account 및 --totp-file과 함께 비공개 파일에서 비밀번호 읽기"},
	"auth.emergency":                  {"Emergency administrator sign-in requires a TOTP code. Signing in records an audit event and notifies administrators.", "비상 관리자 로그인에는 인증 앱 코드가 필요합니다. 로그인하면 감사 기록과 관리자 알림이 남습니다."},
	"auth.totp-file":                  {"Read a fresh six-digit login code from a separate private file", "새 로그인 인증 번호 6자리를 별도 비공개 파일에서 읽기"},
	"auth.file-pair":                  {"Use --account, --password-file and --totp-file together with two distinct private files", "--account, --password-file, --totp-file과 서로 다른 비공개 파일 두 개를 사용하세요"},
	"fleet.name":                      {"Create a new server with this name and generation zero, without a JSON request", "JSON 없이 이름으로 새 서버 생성, 기준 세대 0"},
	"fleet.address":                   {"Private backend IP for the new server", "새 서버의 사설 백엔드 IP"},
	"fleet.retire-name":               {"Check this server name and use its current generation for removal", "해제할 서버 이름을 확인하고 현재 세대 사용"},
	"fleet.retire-server":             {"Check the agent's server UUID and use the current enrollment generation for revocation", "폐기할 에이전트의 서버 UUID를 확인하고 현재 등록 세대 사용"},
	"fleet.compromised":               {"With --server-id, include certificate revocation for suspected compromise", "--server-id와 함께 사용해 침해 의심 시 인증서 폐기 포함"},
	"fleet.mismatch":                  {"Stopped. Check the organization, server, agent, generation and retirement status", "중단했습니다. 조직, 서버, 에이전트, 세대와 폐기 상태를 확인하세요"},
	"audit.action":                    {"Exact action. Dotted event names such as agent.revoke are filtered on each returned page", "동작 이름 전체. agent.revoke처럼 점이 있는 이름은 조회한 페이지에서 정확히 일치하는 항목만 표시"},
	"enrollment.fingerprint":          {"Complete sha256: CSR fingerprint read independently from the node, with --target-id", "노드에서 별도로 확인한 sha256: CSR 지문 전체, --target-id와 함께 사용"},
	"enrollment.return-file":          {"Verify an expired node's private copy of return-request.json before approval", "만료된 노드에서 별도로 받은 비공개 return-request.json으로 복귀 확인"},
	"enrollment.trust-generation":     {"Current installation trust generation for --return-request-file", "--return-request-file과 함께 사용할 설치의 현재 신뢰 세대"},
	"enrollment.return-mismatch":      {"Return stopped. Check the agent, target, enrollment and trust generations, certificate expiry and quarantine status", "복귀 승인을 중지했습니다. 에이전트, 대상, 등록 세대, 신뢰 세대, 인증서 만료와 격리 여부를 확인하세요"},
	"enrollment.mismatch":             {"Approval stopped. Check the pending enrollment ID, target, full fingerprint, expiry and quarantine status", "승인을 중지했습니다. 대기 중인 등록 ID, 대상, 지문 전체, 만료 시각과 격리 여부를 확인하세요"},
	"auth.local":                      {"Use https://127.0.0.1:7400 and the installed management CA on this host", "이 호스트의 https://127.0.0.1:7400 및 설치된 관리 CA 사용"},
	"auth.local-conflict":             {"Local login requires the installed origin and CA, no SSH route and no token override", "로컬 로그인에는 설치된 출처와 CA를 사용하고 SSH 경유 설정과 토큰 환경 변수를 해제하세요"},
	"secret-terminal":                 {"Use hidden prompts or redirect a private file or pipe for secret input", "기밀은 숨김 프롬프트로 입력하거나 비공개 파일 또는 파이프를 표준 입력으로 연결하세요"},
	"setup.summary":                   {"Register the first administrator on a standard control-plane installation via its local socket", "기본 설치 경로에서 로컬 소켓으로 첫 관리자 등록"},
	"setup.root":                      {"Run setup as root on the Linux installation host", "Linux 설치 호스트에서 root로 setup을 실행하세요"},
	"setup.status":                    {"Read the next step without changing registration", "등록을 변경하지 않고 다음 단계 조회"},
	"setup.resume":                    {"Resume the pending TOTP verification", "진행 중인 TOTP 인증 재개"},
	"setup.account":                   {"First administrator account name", "첫 관리자 계정 이름"},
	"setup.password-file":             {"Begin with a private password file and stop for TOTP enrollment", "비공개 비밀번호 파일로 시작하고 TOTP 등록 단계에서 멈춤"},
	"setup.totp-file":                 {"Verify with a private six-digit code file and --resume", "--resume과 함께 6자리 인증 번호가 든 비공개 파일로 확인"},
	"setup.uri-file":                  {"With --password-file, export only the authenticator URI to a new private file", "--password-file 사용 시 인증 앱 URI만 새 비공개 파일로 내보내기"},
	"setup.begin":                     {"Start with sudo codename setup --account owner", "sudo codename setup --account owner로 시작하세요"},
	"setup.verify":                    {"Import only the authenticator URI, then use sudo codename setup --resume before expiry", "인증 앱 URI만 가져온 뒤 만료 전에 sudo codename setup --resume을 실행하세요"},
	"setup.retry-code":                {"Verification is still pending. Check the input file and clock, then use a fresh code with setup --resume", "아직 인증 대기 중입니다. 입력 파일과 시계를 확인하고 새 번호로 setup --resume을 실행하세요"},
	"setup.check-completion":          {"The account is ready but completion could not be confirmed locally. Check your recovery files and keep your authenticator", "계정 등록은 끝났지만 로컬 저장을 확인하지 못했습니다. 복구 파일을 확인하고 인증 앱을 유지하세요"},
	"setup.cleanup-pending":           {"Run sudo codename setup --resume to clean up the pending file without a code", "sudo codename setup --resume으로 인증 번호 없이 임시 등록 파일을 정리하세요"},
	"setup.codes-busy":                {"Cannot reserve the recovery codes path. Secure any existing file before continuing", "복구 코드 경로를 사용할 수 없습니다. 기존 파일이 있으면 안전하게 옮긴 뒤 계속하세요"},
	"setup.renew":                     {"Reissue the setup token on the installation host with codename-server init --resume", "설치 호스트에서 codename-server init --resume으로 설정 토큰을 다시 발급하세요"},
	"setup.done":                      {"Keep both recovery files safe off-host. As your normal user, sign in with a fresh code using codename auth login --local --context team --account <name>", "복구 파일 두 개를 호스트 밖에 안전하게 보관하세요. 일반 사용자로 새 번호를 받아 codename auth login --local --context team --account <계정>으로 로그인하세요"},
	"setup.check-kit":                 {"The backup recovery kit was not found or its metadata is invalid. Check your offline copy", "백업 복구 키트가 없거나 파일 속성이 올바르지 않습니다. 오프라인 보관본을 확인하세요"},
	"setup.check-codes":               {"Registration is complete but the recovery code file was not verified. Check your saved copy and keep your authenticator", "등록이 완료됐지만 복구 코드 파일을 확인하지 못했습니다. 보관본을 확인하고 인증 앱을 유지하세요"},
	"setup.input":                     {"Use --account with --password-file or --resume with --totp-file when prompts are disabled", "비대화식 입력은 --account와 --password-file 또는 --resume과 --totp-file을 함께 지정하세요"},
	"setup.password":                  {"First administrator password", "첫 관리자 비밀번호"},
	"setup.repeat":                    {"Repeat the password", "비밀번호 확인"},
	"setup.password-invalid":          {"Enter the same password twice, at least 12 characters and at most 1,024 UTF-8 bytes", "비밀번호를 12자 이상, UTF-8 기준 1,024바이트 이하로 두 번 똑같이 입력하세요"},
	"setup.code":                      {"Import the private URI file %s into your authenticator if needed. Enter its six-digit code before %s", "필요하면 인증 앱으로 비공개 URI 파일 %s을 가져오세요. %s 전에 인증 번호 6자리를 입력하세요"},
	"setup.failed":                    {"Could not confirm local registration. Check the installed server, API service, account and private input files", "로컬 등록을 확인하지 못했습니다. 설치된 서버, API 서비스, 계정과 비공개 입력 파일을 확인하세요"},
	"setup.help":                      {"Run sudo codename setup --status and follow docs/first-admin.md before retrying", "재시도 전에 sudo codename setup --status와 docs/first-admin.md를 확인하세요"},
	"setup.cleanup":                   {"Could not remove a private /run/.codename-setup-* file. Secure the remaining file before continuing", "비공개 /run/.codename-setup-* 파일을 정리하지 못했습니다. 계속하기 전에 남은 파일을 보호하세요"},
	"review.origin":                   {"Management origin", "관리 출처"},
	"review.org":                      {"Organization", "조직"},
	"review.project":                  {"Project", "프로젝트"},
	"review.environment":              {"Environment", "환경"},
	"review.name":                     {"Name", "이름"},
	"ssh.remote-port":                 {"Remote management loopback port (defaults to HTTPS origin port)", "원격 관리 루프백 포트 (기본값은 HTTPS 출처 포트)"},
	"ssh.host-key-changed":            {"SSH host key changed. Independently verify the rotation before removing the named pin from the Codename configuration directory", "SSH 호스트 키가 바뀌었습니다. 별도 신뢰 경로로 교체를 확인한 뒤 Codename 설정 디렉터리에서 표시된 지문 파일을 삭제하세요"},
	"join.no-wait":                    {"Use --join-operation to receive the key after registration", "등록 완료 후 --join-operation으로 키를 수령하세요"},
	"join.unavailable":                {"This installation does not provide Tailnet join keys", "이 설치에서는 Tailnet 가입 키를 수령할 수 없습니다"},
	"case.observation-pending.cause":  {"The node observation is not stored yet", "노드 관측이 아직 저장되지 않았습니다"},
	"case.observation-pending.remedy": {"Apply the same plan again in a moment; it was not consumed", "잠시 뒤 같은 계획을 다시 적용하세요. 계획은 소비되지 않았습니다"},
	"problem.cause":                   {"Cause", "원인"},
	"problem.impact":                  {"Impact", "영향"},
	"problem.impact-value":            {"The command could not complete", "명령이 완료되지 않았습니다"},
	"problem.remedy":                  {"Remedy", "해결"},
	"problem.remedy-value":            {"Check the recovery steps for this code before retrying", "다시 시도하기 전에 이 코드의 복구 절차를 확인하세요"},
	"problem.details":                 {"Details", "자세히"},
	"problem.stream-cap":              {"Too many streams are open for this account. Close other `logs --follow` sessions or browser tabs, then retry after the Retry-After interval", "이 계정에 열린 스트림이 너무 많습니다. 다른 `logs --follow` 세션이나 브라우저 탭을 닫고 Retry-After 시간이 지난 뒤 다시 시도하세요"},
	"problem.no-code":                 {"no code", "코드 없음"},
	"problem.remote-failed":           {"The operation ended in failure", "작업이 실패로 끝났다"},
	"problem.last-step":               {"Last step", "마지막 단계"},
	"problem.failure-class":           {"Failure class", "실패 분류"},
	"problem.remote-remedy":           {"Check the reason with", "사유를 확인하라:"},

	"join.key-file":              {"Write the one-time Tailnet key to a new private file", "일회 Tailnet 가입 키를 새 보호 파일에 기록"},
	"join.totp-file":             {"Read a fresh TOTP from a private file after registration succeeds", "등록 완료 후 보호 파일에서 새 TOTP 읽기"},
	"join.operation":             {"Resume Tailnet key delivery for a completed registration operation", "완료된 등록 작업의 Tailnet 가입 키 수령 재개"},
	"join.mfa-prompt":            {"Enter a fresh TOTP for Tailnet key delivery", "Tailnet 가입 키 수령에 사용할 새 TOTP를 입력하세요"},
	"auth.mfa-prompt":            {"Enter the TOTP code for this action.", "이 동작의 TOTP 코드를 입력하세요."},
	"auth.keyring-delete-failed": {"Could not remove the local session from the keyring.", "키링에서 로컬 세션을 지우지 못했습니다."},
	"join.server":                {"Server ID of the completed registration", "등록을 완료한 서버 ID"},
	"join.pending":               {"Server registration has not finished", "서버 등록이 아직 완료되지 않았습니다"},

	"route.termination":      {"TLS termination", "TLS 종단"},
	"route.owner":            {"Certificate owner", "인증서 소유자"},
	"route.expires-at":       {"Certificate expires", "인증서 만료"},
	"route.last-probe":       {"Last probe", "마지막 탐침"},
	"route.not-observed":     {"not observed", "관측 없음"},
	"route.owner-edge":       {"Codename edge (ACME or operator certificate)", "Codename 에지(ACME 또는 운영자 인증서)"},
	"route.owner-cloudflare": {"Cloudflare", "Cloudflare"},

	"ssh.endpoint":    {"Operator SSH endpoint (user@host[:port])", "운영자 SSH 주소 (user@host[:port])"},
	"ssh.identity":    {"Private SSH key file (default: SSH agent)", "SSH 개인 키 파일 (기본값: SSH 에이전트)"},
	"ssh.fingerprint": {"Verified SHA256 fingerprint of the SSH host key", "검증한 SSH 호스트 키의 SHA256 지문"},
	"ssh.host-key":    {"SSH host key verification failed. Check the saved host key or provide a verified --ssh-fingerprint.", "SSH 호스트 키 검증에 실패했습니다. 저장된 호스트 키를 확인하거나 검증한 --ssh-fingerprint를 지정하세요."},
	"ssh.options":     {"Check the SSH address, fingerprint, and identity or SSH agent settings.", "SSH 주소와 지문, 개인 키 또는 SSH 에이전트 설정을 확인하세요."},
	"ssh.confirm":     {"Compare the SSH host fingerprint with a trusted source and enter the exact fingerprint", "신뢰할 수 있는 출처와 SSH 호스트 지문을 대조하고 지문 전체를 입력하세요"},

	"ui.network-provider": {"Network provider (byo or tailscale)", "네트워크 공급자 (byo 또는 tailscale)"},

	"ui.enrollment-target-kind": {"Enrollment target kind (Server or Cluster)", "등록 대상 종류(Server 또는 Cluster)"},
	"ui.enrollment-target-id":   {"Enrollment target ID", "등록 대상 ID"},
	"ui.enrollment-roles":       {"Comma-separated enrollment roles", "쉼표로 구분한 등록 역할"},
	"ui.enrollment-ttl":         {"Enrollment token lifetime", "등록 토큰 유효 기간"},
	"ui.token-kind":             {"Kind of token to issue", "발급할 토큰 종류"},
	"ui.write-credential-file":  {"Write issued credential once to a new private file", "발급 자격을 새 보호 파일에 한 번 기록"},
	"ui.write-proof-file":       {"Request an action-specific proof and write it to a new private file", "동작별 MFA 증거를 요청해 새 보호 파일에 기록"},
	"credential-output":         {"Could not write the one-time value to its private file", "일회 값을 보호 파일에 기록할 수 없습니다"},

	"session-context": {"Select a saved context with a keyring reference", "키링 참조가 있는 저장 컨텍스트를 선택하세요"},
	"ui.read-a-one-time-step-up-proof-from-a-private-file": {"Read a one-time MFA proof from a private file", "보호된 파일에서 일회 MFA 증거 읽기"},
	"ui.first-available-cursor":                            {"First available cursor", "최초 가용 커서"},
	"ui.review-plan":                                       {"Review change plan", "변경 계획 검토"},
	"approval.pending":                                     {"Plan %s awaits approval from %d other person(s); no MFA was requested and nothing was applied", "계획 %s은(는) 다른 사람 %d명의 승인을 기다립니다. MFA를 요청하거나 적용하지 않았습니다"},
	"approval.resume":                                      {"After approval, resume with: codename plan apply %s --if-match '%s'", "승인 뒤 이어서 적용: codename plan apply %s --if-match '%s'"},
	"approval-pending":                                     {"Another person must approve this plan before it can be applied", "다른 사람이 승인해야 적용할 수 있는 계획입니다"},
	"ui.plan-target":                                       {"Target", "대상"},
	"help.root-usage":                                      {"usage: codename [flags] [command]", "사용법: codename [flags] [command]"},
	"help.short-usage":                                     {"usage: codename --help", "사용법: codename --help"},
	"help.mcp-usage":                                       {"usage: codename mcp serve [--toolsets <list>] [--response-budget <bytes>]\n\nflags:", "사용법: codename mcp serve [--toolsets <목록>] [--response-budget <바이트>]\n\n플래그:"},
	"help.credential-usage":                                {"usage: codename context credential set", "사용법: codename context credential set"},
	"help.follows":                                         {"Follow-up API operations", "후속 API 작업"},
	"help.confirm-prompt":                                  {"Apply this change? [y/N]", "이 변경을 적용할까요? [y/N]"},

	"arguments":                    {"Invalid command or arguments. Use --help.", "명령 또는 인수가 잘못되었습니다. --help를 확인하세요."},
	"arguments.unknown-command":    {"Unknown command %[1]q for %[2]q", "%[2]q에 없는 명령입니다: %[1]q"},
	"arguments.unexpected":         {"Unexpected argument %[1]q for %[2]q", "%[2]q에 필요 없는 인수입니다: %[1]q"},
	"arguments.unknown-flag":       {"Unknown flag %[1]s for %[2]q", "%[2]q에 없는 플래그입니다: %[1]s"},
	"arguments.flag":               {"Invalid flag: %[1]s", "플래그가 잘못되었습니다: %[1]s"},
	"arguments.help":               {"Run %[2]s --help", "%[2]s --help를 실행하세요"},
	"remedy.output":                {"Use -o table, json, yaml, or ndjson", "-o에는 table, json, yaml, ndjson 중 하나를 쓰세요"},
	"required.scope":               {"Pass %[1]s, set the global %[2]s flag or %[3]s, or select a saved context with codename context use <name>", "%[1]s를 지정하거나, 전역 %[2]s 플래그 또는 %[3]s를 설정하거나, codename context use <name>으로 저장 컨텍스트를 선택하세요"},
	"required":                     {"Required input is missing", "필수 입력이 누락되었습니다"},
	"invalid":                      {"Invalid input", "입력값이 잘못되었습니다"},
	"body":                         {"Expected a complete and valid request on stdin", "표준 입력에 완전하고 유효한 요청이 필요합니다"},
	"context":                      {"The saved context could not be selected", "저장 컨텍스트를 선택할 수 없습니다"},
	"server":                       {"A management HTTPS origin is required (--server or CODENAME_SERVER)", "관리 HTTPS 출처가 필요합니다 (--server 또는 CODENAME_SERVER)"},
	"conflict":                     {"The server or organization conflicts with the selected credential context", "서버 또는 조직이 선택한 자격 컨텍스트와 충돌합니다"},
	"credential":                   {"The context credential is unavailable", "컨텍스트 자격을 사용할 수 없습니다"},
	"connection":                   {"The management server could not be reached", "관리 서버에 연결할 수 없습니다"},
	"response":                     {"The management server returned an invalid or unsafe response", "관리 서버가 유효하지 않거나 안전하지 않은 응답을 반환했습니다"},
	"stream":                       {"The stream was interrupted", "스트림이 중단되었습니다"},
	"wait":                         {"Waiting timed out or was interrupted", "대기 시간이 초과되었거나 대기가 중단되었습니다"},
	"unavailable":                  {"This workflow is unavailable in this build", "이 빌드에서는 이 작업 흐름을 사용할 수 없습니다"},
	"confirmation":                 {"The reviewed target must match --confirm", "--confirm 값은 검토한 대상과 일치해야 합니다"},
	"mfa":                          {"Continue in a human session with fresh MFA verification", "사람 세션에서 새 MFA 검증을 거쳐 계속하세요"},
	"bootstrap.ca":                 {"The management server CA is unavailable", "관리 서버 CA를 사용할 수 없습니다"},
	"bootstrap.context":            {"The saved context could not be selected", "저장 컨텍스트를 선택할 수 없습니다"},
	"bootstrap.keyring":            {"Could not save the credential in the keyring", "키링에 자격을 저장할 수 없습니다"},
	"help.mcp-toolsets":            {"Comma-separated tool sets: read, deploy, config, routes, servers, backups (default: read,deploy)", "쉼표로 구분한 도구 묶음: read, deploy, config, routes, servers, backups (기본값: read,deploy)"},
	"help.mcp-response-budget":     {"Untrusted text budget per response in bytes, 1-65536 (default: 16384)", "응답 한 건의 비신뢰 텍스트 예산(바이트, 1~65536, 기본값: 16384)"},
	"help.mcp-env":                 {"\nenvironment:\n  CODENAME_SERVER    management HTTPS origin; mcp serve reads it only from this variable or the saved context (the global --server flag is not accepted)\n  CODENAME_TOKEN     AI token (cdn_ai_…) issued by a human\n  CODENAME_CA_FILE   absolute path of a private CA bundle", "\n환경 변수:\n  CODENAME_SERVER    관리 HTTPS 출처. mcp serve는 이 변수나 저장 컨텍스트에서만 읽는다 (전역 --server 플래그는 받지 않음)\n  CODENAME_TOKEN     사람이 발급한 AI 토큰(cdn_ai_…)\n  CODENAME_CA_FILE   사설 CA 번들의 절대 경로"},
	"bootstrap.mcp-args":           {"Invalid mcp arguments; see `codename mcp serve --help`", "mcp 인수가 올바르지 않습니다. `codename mcp serve --help`를 확인하세요"},
	"bootstrap.mcp-credential":     {"MCP credentials are unavailable: set CODENAME_TOKEN to an AI token (cdn_ai_…) issued by a human, or save one with `codename context credential set`", "MCP 자격을 사용할 수 없습니다. 사람이 발급한 AI 토큰(cdn_ai_…)을 CODENAME_TOKEN에 지정하거나 `codename context credential set`으로 저장하세요"},
	"bootstrap.mcp-origin":         {"Invalid MCP management HTTPS origin: set CODENAME_SERVER to an https:// URL or use a saved context with `server`", "MCP 관리 HTTPS 출처가 올바르지 않습니다. CODENAME_SERVER에 https:// 주소를 지정하거나 `server`가 있는 저장 컨텍스트를 사용하세요"},
	"bootstrap.mcp-spec":           {"Could not read the embedded OpenAPI specification", "임베드된 OpenAPI 명세를 읽을 수 없습니다"},
	"bootstrap.mcp-start":          {"Could not start MCP", "MCP를 시작할 수 없습니다"},
	"diagnostic.args":              {"Invalid local diagnostic options. See --help.", "진단 옵션을 확인하세요. --help로 사용법을 볼 수 있습니다."},
	"diagnostic.output":            {"Cannot write diagnostics. Choose a new file in a writable directory.", "진단 결과를 쓸 수 없습니다. 쓰기 가능한 디렉터리에 새 파일 이름을 지정하세요."},
	"diagnostic.context":           {"Check the selected context, contexts.json format and file mode (0600).", "컨텍스트 선택과 contexts.json 권한(0600), 파일 형식을 확인하세요."},
	"diagnostic.origin":            {"Check that CODENAME_SERVER is an HTTPS origin without a path and matches the selected context.", "CODENAME_SERVER가 경로 없는 관리 HTTPS 주소이고 선택한 컨텍스트와 일치하는지 확인하세요."},
	"diagnostic.org":               {"Check that CODENAME_ORG is a lowercase UUID and matches the organization in the selected context.", "CODENAME_ORG가 소문자 UUID이고 선택한 컨텍스트의 조직과 일치하는지 확인하세요."},
	"diagnostic.missing-server":    {"Set CODENAME_SERVER to the management HTTPS origin. CODENAME_CA_FILE requires it even with a saved context.", "CODENAME_SERVER에 관리 HTTPS 주소를 지정하세요. CODENAME_CA_FILE을 쓰면 저장 컨텍스트가 있어도 이 값이 필요합니다."},
	"diagnostic.ca-file":           {"Cannot load the CA file. Check its path, owner and permissions. CODENAME_CA_FILE requires an absolute path.", "CA 파일을 읽을 수 없습니다. 경로와 소유자, 권한을 확인하세요. CODENAME_CA_FILE에는 절대 경로를 지정하세요."},
	"diagnostic.ca":                {"No PEM certificate could be parsed. Supply the CA certificate for this management origin in PEM format.", "읽을 수 있는 PEM 인증서가 없습니다. 해당 관리 주소의 CA 인증서를 PEM 형식으로 지정하세요."},
	"diagnostic.config-root":       {"Cannot open the configuration directory. Check --config-root and directory access.", "설정 디렉터리를 열 수 없습니다. --config-root 경로와 디렉터리 접근 권한을 확인하세요."},
	"diagnostic.role-missing":      {"Role configuration not found. Check the installation layout and restore the missing file for this role.", "역할 설정 파일을 찾을 수 없습니다. 설치 경로를 확인하고 누락된 역할 설정을 복원하세요."},
	"diagnostic.role-access":       {"Cannot inspect the role configuration. Check the role directory and access permissions.", "역할 설정 파일 정보를 확인할 수 없습니다. 역할 디렉터리와 접근 권한을 확인하세요."},
	"diagnostic.role-type":         {"The role configuration must be a regular file. Check for a link or directory in its place.", "역할 설정이 일반 파일이 아닙니다. 심볼릭 링크나 디렉터리가 있는지 확인하세요."},
	"diagnostic.role-mode":         {"Incorrect role configuration mode. Verify the owner and set mode 0400 or 0600.", "역할 설정 파일 권한이 잘못되었습니다. 소유자를 확인하고 권한을 0400 또는 0600으로 설정하세요."},
	"diagnostic.role-empty":        {"The role configuration is empty. Restore it from a verified copy.", "역할 설정 파일이 비어 있습니다. 검증한 사본에서 복원하세요."},
	"diagnostic.role-size":         {"server.json exceeds the 64 KiB limit. Check the generated configuration and regenerate it within the limit.", "server.json이 64KiB를 초과합니다. 설정 생성에 사용한 입력을 확인하고 제한 이내로 다시 생성하세요."},
	"diagnostic.space":             {"Check the state directory, permissions and available space on the Linux host.", "Linux 호스트의 상태 디렉터리와 접근 권한, 여유 공간을 확인하세요."},
	"diagnostic.kit":               {"Check the offline kit file and its owner and mode (root, 0400), then rehearse a restore separately.", "오프라인 키트 파일과 소유자·권한(root, 0400)을 확인하고 별도로 복원 시험을 실행하세요."},
	"diagnostic.local":             {"Local checks only. No connections or uploads. Omitted checks are not verified.", "로컬 검사만 실행합니다. 외부 연결이나 전송은 없습니다. 생략한 항목은 확인하지 않습니다."},
	"diagnostic.bundle":            {"Preview the JSON on stdout or save it to a new absolute path with --file.", "표준 출력에서 JSON을 검토하거나 --file로 새 파일의 절대 경로를 지정하세요."},
	"help.completion":              {"Print a shell completion script (bash, zsh, fish, powershell)", "셸 자동 완성 스크립트 출력 (bash, zsh, fish, powershell)"},
	"help.context":                 {"Manage saved contexts", "저장 컨텍스트 관리"},
	"help.default":                 {"Default", "기본값"},
	"help.doctor":                  {"Run local diagnostics without connecting to the server", "서버에 연결하지 않고 로컬 진단 실행"},
	"help.example":                 {"Examples", "예제"},
	"help.help":                    {"Show command help", "명령 도움말 표시"},
	"help.mcp":                     {"Model Context Protocol server", "Model Context Protocol 서버"},
	"help.mcp-serve":               {"Serve MCP tools over stdio", "표준 입출력으로 MCP 도구 제공"},
	"help.operation":               {"API operation", "API 작업"},
	"help.options":                 {"Options", "옵션"},
	"help.support-bundle":          {"Create a redacted local support bundle", "민감 정보를 가린 로컬 지원 번들 생성"},
	"help.version":                 {"Show the client version and build", "클라이언트 버전과 빌드 정보 표시"},
	"ui.approved-request-id":       {"Approved request ID", "승인 요청 ID"},
	"ui.codename-management-cli":   {"Codename management CLI", "Codename 관리 CLI"},
	"ui.commands":                  {"Commands", "명령"},
	"ui.confirm-a-reviewed-change": {"Confirm a reviewed change", "검토한 변경 확인"},
	"ui.disable-prompts":           {"Disable prompts", "프롬프트 사용 안 함"},
	"ui.environment-id":            {"Environment ID", "환경 ID"},
	"ui.exact-name-of-the-reviewed-destructive-target":       {"Exact name of the reviewed destructive target, required in all modes", "모든 실행 모드에서 필요한 파괴 대상의 정확한 이름"},
	"ui.exit-10-when-there-are-changes":                      {"Exit 10 when there are changes", "변경이 있으면 종료 코드 10 반환"},
	"ui.expected-resource-generation":                        {"Expected resource generation", "기대 리소스 세대"},
	"ui.field-tvalue":                                        {"FIELD\tVALUE", "필드\t값"},
	"ui.filter":                                              {"Filter", "필터"},
	"ui.generate-a-plan":                                     {"Generate a plan", "계획 생성"},
	"ui.management-https-origin":                             {"Management HTTPS origin", "관리 HTTPS 출처"},
	"ui.maximum-wait-duration":                               {"Maximum wait duration", "최대 대기 시간"},
	"ui.message-language-en-ko":                              {"Message language: en, ko", "메시지 언어: en, ko"},
	"ui.name-tid-tstatus":                                    {"NAME\tID\tSTATUS", "이름\tID\t상태"},
	"ui.operation":                                           {"Operation", "작업"},
	"ui.reclaim":                                             {"Retained candidate reclaim", "잔여 후보 회수"},
	"ui.organization-id":                                     {"Organization ID", "조직 ID"},
	"ui.output-format-table-json-yaml-ndjson":                {"Output format: table, json, yaml, ndjson", "출력 형식: table, json, yaml, ndjson"},
	"ui.project-id":                                          {"Project ID", "프로젝트 ID"},
	"ui.read-a-one-time-step-up-proof-from-stdin":            {"Read a one-time step-up proof from stdin", "표준 입력에서 일회 MFA 증거 읽기"},
	"ui.read-request-input-from-stdin":                       {"Read request input from stdin", "표준 입력에서 요청 읽기"},
	"ui.read-request-input-from-file":                        {"Read JSON request from a file", "JSON 요청을 파일에서 읽기"},
	"ui.read-totp-code-from-stdin":                           {"Read TOTP code from stdin", "TOTP 코드를 표준 입력에서 읽기"},
	"ui.registered-secret-purpose":                           {"Registered secret purpose", "등록된 시크릿 용도"},
	"ui.seconds":                                             {"seconds", "초"},
	"ui.request":                                             {"Request", "요청"},
	"ui.required-plan-id":                                    {"Required plan ID", "필수 계획 ID"},
	"ui.required-resource-id":                                {"Required resource ID", "필수 리소스 ID"},
	"ui.return-after-acceptance":                             {"Return after acceptance", "접수 후 종료"},
	"ui.reuse-a-request-key":                                 {"Reuse a request key", "기존 요청 키 재사용"},
	"ui.saved-context":                                       {"Saved context", "저장 컨텍스트"},
	"ui.strong-digest-of-the-reviewed-plan":                  {"Strong digest of the reviewed plan", "검토한 계획의 강한 digest"},
	"ui.usage":                                               {"Usage", "사용법"},
	"ui.waiting-for-operation":                               {"Waiting for operation %s. If interrupted, resume with: codename operation wait %s", "작업 %s 완료를 기다리는 중입니다. 중단되면 다음으로 이어서 추적하세요: codename operation wait %s"},
	"ui.progress-step":                                       {"step %d", "단계 %d"},
	"ui.progress-gap":                                        {"Some progress records were skipped", "일부 진행 기록을 건너뛰었습니다"},
	"ui.wait-for-the-operation":                              {"Wait for the operation", "작업 완료 대기"},
	"ui.warning-the-management-endpoint-is-publicly-exposed": {"Warning: the management endpoint is publicly exposed.", "경고: 관리 엔드포인트가 공개되어 있습니다."},
}

// Language returns the message language before Cobra constructs help and flag text.
func Language(args []string, getenv func(string) string) string {
	locale := first(getenv("LC_ALL"), getenv("LC_MESSAGES"), getenv("LANG"))
	lang := "en"
	language := strings.ToLower(locale)
	if language == "ko" || strings.HasPrefix(language, "ko_") || strings.HasPrefix(language, "ko-") ||
		strings.HasPrefix(language, "ko.") || strings.HasPrefix(language, "ko@") {
		lang = "ko"
	}
	if explicit := strings.TrimSpace(getenv("CODENAME_LANG")); explicit != "" {
		normalized, _, _ := strings.Cut(strings.NewReplacer("_", "-", ".", "-", "@", "-").Replace(strings.ToLower(explicit)), "-")
		lang = explicit
		if normalized == "ko" || normalized == "en" {
			lang = normalized
		}
	}
	for i, arg := range args {
		if arg == "--" {
			break
		}
		if text, ok := strings.CutPrefix(arg, "--lang="); ok {
			lang = text
		} else if arg == "--lang" && i+1 < len(args) {
			lang = args[i+1]
		}
	}
	return lang
}

func Text(language, key string) string {
	value, ok := messages[key]
	if !ok {
		return key
	}
	if language == "ko" {
		return value.ko
	}
	return value.en
}

func (s *session) t(key string) string { return Text(s.language, key) }

func (s *session) formatted(key string, args []any) string {
	text := s.t(key)
	if !strings.Contains(text, "%") {
		return text
	}
	return fmt.Sprintf(text, args...)
}

func (s *session) message(en, ko string) string {
	if s.language == "en" {
		return en
	}
	return ko
}
