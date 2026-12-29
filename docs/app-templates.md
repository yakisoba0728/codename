# 개발용 템플릿으로 비공개 앱 미리보기와 생성 계획 만들기

[English](en/app-templates.md) · [설계 판정](design/rulings/development-app-templates.md)

**세 예제 모두 공식 지원과 런타임 인증을 받지 않았다.** CLI에는 시험 서명과 특정 버전에 고정된 개발용 자료가 들어 있다. 인덱스의 고정값·서명·만료·철회와 OCI manifest·본문을 로컬에서 검증한다. 공개 카탈로그, 공식 릴리스 서명, 온라인 철회 갱신은 아직 없다. 만료되면 최신 CLI 빌드를 확인한다. 만료를 피하려고 시계를 바꾸지 않는다.

## 예제 선택

```bash
codename template list
codename template show uptime-kuma
codename template show uptime-kuma -o json
```

선택한 항목의 `version`과 **템플릿** `digest`를 사용한다. `image`에 붙은 이미지 인덱스 다이제스트, Linux amd64의 `platformDigest`, 이후 생성할 변경 계획의 다이제스트는 용도가 다르다. 각 예제는 Docker 서버 한 대에 복제본 하나를 둔 비공개 앱 **한 개**를 만든다. CPU 1개 이상, 총 메모리 1 GiB 이상, 표시된 워크로드 기능이 필요하다. 현재 조합은 워크로드 호환 버전 `0.2.0`만 허용한다. 자원 확인 단계에서 실제 용량을 예약하지 않는다.

| 예제와 출력 파일 | 서버·배치 그룹 외 추가 입력 | 배포 전 확인 |
|---|---|---|
| [PostgreSQL 18.7](examples/template-postgresql.json) | `--volume-claim-id`, `--password-secret-id` | 새 로컬 볼륨과 환경 런타임 시크릿 참조 ID를 사용한다. 기존 PostgreSQL 프로필이 암호를 파일로 전달한다. |
| [Uptime Kuma 2.5.13 rootless](examples/template-uptime-kuma.json) | `--volume-claim-id` | `/app/data`에 새 로컬 볼륨을 지정한다. 실행기가 지정하는 UID로 쓸 수 있는지 확인한다. Docker 소켓 모니터와 내장 MariaDB는 이 예제에서 제외한다. |
| [Umami 3.5.1](examples/template-umami.json) | `--database-url-secret-id`, `--app-secret-id` | 운영자가 직접 관리하는 서로 다른 런타임 시크릿 참조를 `DATABASE_URL`과 `APP_SECRET`으로 전달한다(`compat`). 접근 승인을 받은 PostgreSQL의 앱 전용 계정을 사용한다. |

[환경과 워크로드 서버, 배치 그룹](first-deployment.md)을 선택한다. 각 참조에는 `metadata.uid`를 쓴다. 볼륨이 필요하면 같은 서버에 1 GiB 이상의 미사용 `ReadWriteOnce` 볼륨을 준비한다. 예를 들어 `codename volume-claim create status-data --server-id "$SERVER" --size 2Gi --dry-run`의 계획을 검토해 먼저 적용한다. `codename volume-claim list -o json`과 `codename secret list -o json`에서 참조를 확인한다.

PostgreSQL은 [암호 준비 절차](data-workloads.md)를 따로 진행한다. Umami는 선택한 프로젝트·환경에서 각 값을 비공개 표준 입력으로 `codename secret set KEY --purpose runtime --base-generation 0 --from-stdin --dry-run`에 전달하고 각 시크릿 계획을 검토해 적용한다. 인자와 렌더링 파일에 비밀 원문을 넣지 않는다. DB 관리자 자격 증명을 사용하거나 플랫폼에서 생성한 파일 전용 값을 환경 변수로 복제하지 않는다.

## 오프라인 미리보기

아래 Bash 예시는 조직 레지스트리에 [승인한 이미지](oci-approval.md)가 있다고 가정한다. `MIRROR`에 원본의 전체 이미지 인덱스 다이제스트를 유지한 `호스트/저장소@sha256:…`를 태그 없이 지정한다. 원본 참조를 그대로 승인했다면 `--image`를 생략한다. `template show uptime-kuma`에서 `VERSION`과 `TEMPLATE_DIGEST`를 확인하고 그룹·서버·볼륨 ID를 준비한다.

```bash
args=(status --template uptime-kuma --template-version "$VERSION"
  --template-digest "$TEMPLATE_DIGEST" --accept-development
  --group-id "$GROUP" --server-id "$SERVER" --volume-claim-id "$CLAIM"
  --image "$MIRROR")
codename template preview "${args[@]}" -o json
codename template render "${args[@]}" --spec-file status.json
```

파일은 새로 만들 수 있을 때만 저장한다. 내용은 `baseGenerations["Application/status"] = 0`인 일반 `SpecPlan`이다. 콘솔로 가져오면 이 선언을 독립적으로 검토한다. 파일에 템플릿 신뢰, 노드 증명, 현재 참조 확인 결과가 따라오지 않는다.

## 노드 확인과 계획 검토

등록된 워크로드 서버에서 노드 소유자가 기존 신뢰 상태 디렉터리를 `NODE`로 지정한다. 소유자 전용 디렉터리에서 다음을 실행한다.

```bash
(
  umask 077
  set -C
  codename-agent template-target --state-dir "$NODE" > status-target.json
)
```

공개 등록 식별자와 관측한 엔진 용량이 든 파일을 관리 장치에 안전하게 전달한다. 키와 노드 상태는 서버에 둔다. 관측 후 15분이 지나거나 인증서가 만료되면 새 파일 이름으로 다시 받는다.

```bash
codename template plan "${args[@]}" --target-file status-target.json -o json
```

이 명령은 서버에 계획을 만든다. 조직·프로젝트·환경·서버, `add /Application/status` 한 건, 만료 시각과 `status.digest`를 검토한다. 표준 오류에 출력한 요청 ID를 `REQUEST_KEY`로 보관한다. 직접 `--idempotency-key`를 지정했다면 그 값을 유지한다. 필요한 승인을 마친 뒤 검토한 계획 다이제스트를 `PLAN_DIGEST`에 넣는다. 같은 입력과 유효한 관측 파일로 이어간다.

```bash
codename template apply "${args[@]}" --target-file status-target.json \
  --idempotency-key "$REQUEST_KEY" --plan-digest "$PLAN_DIGEST"
```

CLI는 확인과 MFA 후 카탈로그, 에이전트 등록, 대상, 그룹, 볼륨과 시크릿 버전을 다시 검사한다. 검토 중 상태가 달라졌다면 참조를 확인하고 새 계획을 검토한다. 재시도에는 같은 요청 키와 다이제스트를 유지한다. 이미 적용한 계획에서는 원래 작업을 확인할 수 있다. 일반 `plan apply`에는 템플릿 전용 검사가 없다.

## 이미지 제출과 배포

선언 작업이 성공할 때까지 기다린다. 이 미러 예시는 등록한 레지스트리 이름과 이미지 인덱스의 `IMAGE_DIGEST`를 사용한다. 아래 각 일반 계획은 **하나씩** 검토하고 `codename plan apply "$PLAN" --plan-digest "$DIGEST"`로 적용한다. 성공을 확인한 뒤 다음 단계로 넘어간다.

```bash
IMAGE_DIGEST=${MIRROR##*@}
codename artifact submit status --registry-name "$REGISTRY" --digest "$IMAGE_DIGEST" --dry-run
codename app deploy status --registry-name "$REGISTRY" --digest "$IMAGE_DIGEST" --dry-run
codename app status status -o json
```

PostgreSQL은 [data-service submit과 deploy](data-workloads.md)를 사용한다. 비공개 상태에서 준비 여부를 확인한다. Kuma는 HTTP 3001, Umami는 HTTP 3000의 `/api/heartbeat`를 확인한다. 관리자 설정과 초기 암호 변경을 마친 뒤 별도 `Route` 공개를 검토한다. 템플릿은 호스트 포트 공개, DNS 생성, 데이터 복원을 수행하지 않는다. 백업과 [새 대상으로 복원](data-workloads.md)은 따로 검증한다.

이미지 참조는 [PostgreSQL 기록](https://github.com/docker-library/repo-info/blob/c0314bde8d86ef4bdf06678d1dd8634e9afdcb86/repos/postgres/remote/18.7.md), [Kuma 태그 메타데이터](https://hub.docker.com/v2/repositories/louislam/uptime-kuma/tags/2.5.13-rootless), [Kuma 비루트 실행 안내](https://github.com/louislam/uptime-kuma/wiki/Docker-Tags), [Umami 패키지](https://github.com/umami-software/umami/pkgs/container/umami), [Umami 설정](https://umami.is/docs/environment-variables)을 확인했다. 일반 레지스트리·서명·배포 검사는 계속 적용된다.
