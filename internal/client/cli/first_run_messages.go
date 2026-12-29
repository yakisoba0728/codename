package cli

import "maps"

func init() {
	maps.Copy(messages, map[string]translation{
		"first.access":    {"First run requires an unlocked local management profile with MFA and the saved origin. Check codename status.", "첫 실행은 MFA를 설정한 잠금 없는 로컬 관리 프로필과 저장된 관리 주소에서만 가능합니다. codename status를 확인하세요."},
		"first.artifact":  {"Check the app's submitted digest, the linux/amd64 platform and the CI approval before deploying.", "배포 전에 앱의 등록 다이제스트와 linux/amd64 플랫폼, CI 승인을 확인하세요."},
		"first.declined":  {"Stopped before this change. Check codename first-run status before resuming.", "이번 변경 전에 중단했습니다. codename first-run status로 확인한 뒤 이어가세요."},
		"first.directory": {"Use an absolute path to a private directory you own (0700 on Linux).", "본인 소유 비공개 디렉터리의 절대 경로를 지정하세요. Linux 권한은 0700입니다."},
		"first.enrolled":  {"Check existing enrollment and quarantine records. First run cannot replace a pending or approved identity.", "기존 가입 및 격리 상태를 확인하세요. 첫 실행에서는 대기 중이거나 승인된 신원을 교체할 수 없습니다."},
		"first.group":     {"Check the group name and its single Docker workload. Choose an unused name for a new group.", "그룹 이름과 단일 Docker 워크로드 멤버를 확인하세요. 새 그룹에는 사용하지 않은 이름을 지정하세요."},
		"first.hello":     {"Check the existing hello declaration, group and repository. Use the regular app commands for a different spec.", "기존 hello 선언, 그룹과 저장소를 확인하세요. 구성이 다르면 일반 app 명령을 사용하세요."},
		"first.image":     {"Supply the registry host and repository for Hello, optionally with a tag.", "Hello용 레지스트리 호스트와 저장소를 지정하세요. 태그도 붙일 수 있습니다."},
		"first.login":     {"Use a valid saved human session. For a new login run codename first-run --local --context team or use --ssh.", "유효한 사람 계정 세션을 사용하세요. 새 로그인은 codename first-run --local --context team 또는 --ssh를 사용하세요."},
		"first.occupied":  {"Keep existing join files. If issuance was interrupted, check the enrollment and revoke any unused grant before using a fresh directory.", "기존 가입 파일을 보존하세요. 발급이 중단됐으면 가입 상태를 확인하고 미사용 권한을 폐기한 후 새 디렉터리를 사용하세요."},
		"first.override":  {"Clear token, server and scope overrides and use the saved context.", "토큰, 서버 및 범위 재지정을 해제하고 저장한 컨텍스트를 사용하세요."},
		"first.plan":      {"The returned plan is expired, outside the reviewed scope or cannot be applied. Check codename first-run status.", "반환된 계획이 만료됐거나 확인한 범위를 벗어났거나 적용할 수 없습니다. codename first-run status를 확인하세요."},
		"first.ready":     {"Wait for the selected workload to become Ready. Check codename first-run status.", "선택한 워크로드가 Ready가 될 때까지 기다리세요. codename first-run status에서 확인할 수 있습니다."},
		"first.receipt":   {"Check the original private join.json, the unexpired node status and the selected organization and server.", "원래 비공개 join.json과 만료 전 노드 상태, 선택한 조직 및 서버를 확인하세요."},
		"first.registry":  {"The registry name or repository conflicts with the existing registration. Check codename registry list.", "레지스트리 이름 또는 저장소가 기존 등록과 충돌합니다. codename registry list를 확인하세요."},
		"first.rollback":  {"Review rollbackRevision from codename first-run status and supply that exact ID.", "codename first-run status에서 rollbackRevision을 확인한 뒤 해당 ID를 지정하세요."},
		"first.scope":     {"Check codename context show. Select a matching scope with codename context set-scope or use a separate context.", "codename context show를 확인하세요. codename context set-scope로 일치하는 범위를 선택하거나 별도 컨텍스트를 사용하세요."},
		"first.server":    {"Check the existing workload's private address, roles and enrollment before issuing a grant.", "가입 권한을 발급하기 전에 기존 워크로드의 사설 주소, 역할 및 가입 상태를 확인하세요."},
		"first.terminal":  {"Use an interactive terminal to confirm each change separately. For read-only checks use codename first-run status.", "각 변경을 따로 확인하려면 대화형 터미널을 사용하세요. 조회만 하려면 codename first-run status를 사용하세요."},
		"first.verify":    {"A healthy deployment of the requested version could not be verified. Check codename first-run status and the last operation before retrying.", "요청한 버전의 정상 배포를 확인하지 못했습니다. 재시도 전에 codename first-run status와 마지막 작업을 확인하세요."},
	})
}
