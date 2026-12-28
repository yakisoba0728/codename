package cli

import (
	"fmt"
	"strings"
)

type translation struct{ en, ko string }

var messages = map[string]translation{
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
