# 로컬 진단과 지원 번들

`codename doctor`는 실행한 컴퓨터의 설정을 점검한다. 관리 API가 응답하지 않아도 실행할 수 있다. 환경 변수에서 토큰을 가져오거나 키링을 열지 않으며 서버로 접속하지 않는다.

## 운영자 컴퓨터에서 확인

```sh
codename doctor --lang ko
codename doctor -o json
```

기본 검사는 저장 컨텍스트 형식과 파일 권한, 관리 HTTPS 주소와 조직의 일치 여부, 설정한 CA 파일에서 PEM 인증서를 읽을 수 있는지 확인한다. 주소에 실제로 접속하거나 로그인하지 않는다. `pass`는 해당 로컬 검사만 통과했다는 뜻이다. 입력을 생략했거나 앞선 검사 실패로 확인할 수 없는 항목에는 `skipped`가 표시된다. `fail`에는 다음 조치(`nextAction`)가 붙는다.

관리 설정은 아래 순서로 확인한다. 앞 단계가 실패하면 그에 의존하는 검사는 건너뛴다. 설치 파일과 저장 공간, 복구 키트 검사는 별도로 진행한다.

1. `context`가 실패하면 `CODENAME_CONTEXT`로 선택한 항목과 `contexts.json` 형식, 파일 권한(0600)을 확인한다.
2. `management.origin`이 실패하면 `CODENAME_SERVER`와 `CODENAME_ORG`를 선택한 컨텍스트와 대조한다. 이때 `management.ca`는 아직 검사하지 않았으므로 주소와 조직을 바로잡은 뒤 다시 실행한다.
3. `management.ca`가 실패하면 안내에 따라 주소 지정 여부, 파일 접근 또는 PEM 형식을 확인한다. 컨텍스트에 저장한 `caFile`이 우선한다. 환경 변수 `CODENAME_CA_FILE`을 쓰려면 절대 경로를 지정하고, 컨텍스트에 관리 주소가 있어도 `CODENAME_SERVER`를 함께 설정한다.

자동화에서는 `failed`와 각 `checks[].status`를 함께 읽는다. `doctor`는 검사 실패가 없으면 0, 실패가 있거나 결과를 쓰지 못하면 1, 잘못된 인수에는 2를 반환한다. JSON을 선택하면 검사 실패 때도 결과 객체 하나를 출력한다.

## 설치 호스트에서 추가 확인

모든 경로는 절대 경로로 지정한다. 아래 예는 [컨트롤 플레인 설치](control-plane-install.md) 직후 설정 파일이 있는 파일시스템에 1GiB 이상 여유가 있는지 확인한다. PostgreSQL이나 워크로드가 별도 볼륨에 있으면 그 볼륨에 이미 존재하는 디렉터리를 `--state-dir`에 지정해 각각 검사한다. 여유 공간 기준은 운영 환경에 맞춰 조정한다.

```sh
codename doctor --config-root /etc/codename \
  --state-dir /etc/codename --min-free-bytes 1073741824 -o json
```

| 인수 | 점검 내용 | 직접 확인해야 할 사항 |
|---|---|---|
| `--config-root` | 기본 배치의 `api/environment`와 `gateway`, `worker`, `signer`의 `server.json`이 비어 있지 않은 일반 파일이며 권한이 0400 또는 0600인지 확인한다. 세 역할의 `server.json`에는 서버와 같은 64KiB 상한을 적용한다. | 분리 설치와 사용자 지정 경로, 역할별 소유자, 내용의 유효성 및 서비스 상태 |
| `--state-dir` | Linux에서 지정한 파일시스템의 가용 바이트를 읽는다. `--min-free-bytes`를 생략해도 여유 공간이 0이면 실패한다. | 필요한 실제 저장량, 쓰기 권한과 사용자별 할당량 |
| `--recovery-kit-file` | 지정한 키트가 root 소유 0400, 링크 수 1의 비어 있지 않은 일반 파일인지 검사한다. 파일 내용은 읽지 않는다. | 별도 복구 환경에서 백업·키 일치 여부와 복원 결과를 검증한다. 오프라인 키트는 원래 보관 환경에서만 검사한다. |

`installation.roles`가 실패하면 먼저 `--config-root`가 역할 디렉터리들을 포함하는 상위 디렉터리인지, 접근할 수 있는지 확인한다. `installation.worker`처럼 역할 이름이 표시되면 해당 파일의 누락, 접근 문제, 유형, 권한, 빈 파일, 크기 초과 중 먼저 발견한 문제를 안내한다. 파일 본문은 읽지 않는다. 크기 초과 시 [역할별 설정](../deploy/roles/README.md)을 대조해 설정을 다시 생성한다. 수정 후 같은 인수로 재검사한다.

디스크 검사와 복원 연습의 근거는 [진단 기준과 참고 자료](research/local-diagnostics.md)에 정리했다. 제품의 논리 백업은 [컨트롤 플레인 복원 절차](../deploy/roles/README.md#cp-복원-대상-확인)를 따른다.

## 지원 자료를 검토하고 저장

`codename support-bundle`은 로컬 검사 결과를 JSON으로 만든다. 위의 경로·용량 인수를 동일하게 받는다. 관리 주소, 경로, 조직명, 컨텍스트·설정 파일 본문, 자격, 원시 오류와 로그는 포함하지 않는다. 버전은 공개 버전 형식과 개발 빌드만 표시하고 그 외에는 `custom`으로 표시한다.

기본 동작은 표준 출력에 미리보기다. 관련 작업을 표시하려면 `--operation-id`, `--release-id`, `--server-id`에 필요한 UUID만 지정한다. `--error-code`는 등록된 오류 코드만 받는다. 예시의 값은 실제 사건에 맞춰 바꾼다.

```sh
codename support-bundle --operation-id 00000000-0000-4000-8000-000000000041 --error-code E-RUN-002
codename support-bundle --operation-id 00000000-0000-4000-8000-000000000041 --error-code E-RUN-002 \
  --file "$PWD/support.json"
```

새 파일을 0600으로 생성하며 기존 파일은 덮어쓰지 않는다. 진단이 실패해도 보고서를 정상 생성하면 종료 코드는 0이다. 실행마다 다시 측정하므로 저장한 파일도 공유 전에 검토한다. 이 명령은 외부 전송을 수행하지 않는다.
