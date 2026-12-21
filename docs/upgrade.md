# 업그레이드

컨트롤 플레인(CP)과 노드 에이전트를 새 릴리스로 올리는 방법입니다. 알파의 업그레이드는 **호스트의 root가 로컬에서 실행**하며, 웹 콘솔이나 API로 시작하지 않습니다. 도구가 릴리스 서명을 독립적으로 검증하고, 백업을 확보한 뒤에만 진행하며, 실패하면 이전 바이너리로 되돌릴 수 있게 설계되어 있습니다.

> 알파(v0.1)입니다. 이 문서의 절차와 구성 파일은 [`deploy/systemd/README.md`](../deploy/systemd/README.md#호스트-업그레이드)가 정본이며, 아래는 운영자 관점의 요약입니다.

## 지원 범위

- **지원되는 경로는 N-1 → N입니다.** 한 번에 한 버전씩 올립니다. 여러 버전을 건너뛰려면 중간 버전을 차례로 적용하세요.
- 에이전트는 CP와 **N/N-1** 사이에서만 새 쓰기를 주고받습니다. 이 범위를 벗어난 에이전트에는 새 쓰기를 보내지 않습니다.
- 되돌리기(`--revert`)는 릴리스가 서명으로 알린 **호환 창 안에서만** 됩니다. 창이 지났거나 이전 버전이 안전 하한 아래면 [복구 절차](recovery.md)로 넘어갑니다.
- 서명된 메타데이터가 **회수(recalled)**로 표시한 릴리스는 수동·자동 모두 적용 대상으로 고르지 않으며 사유를 출력합니다. 이미 설치한 회수 릴리스는 그대로 두고, `--revert`는 호환 창 안에서 계속 쓸 수 있습니다.

## 준비(한 번)

`codename-server install control-plane`은 업그레이드 구성과 업그레이드 유닛을 만들지 않습니다. 설치되는 것은 `codename-server@<역할>.service` 유닛 네 개뿐입니다. 업그레이드를 쓰려면 운영자가 호스트에서 한 번 준비합니다. 이 준비가 없으면 `codename-server upgrade`는 실행되지 않습니다.

1. root 소유의 `/etc/codename/upgrade.json`을 만듭니다. 릴리스 저장소 URL(`release.repository`), 독립적으로 확인한 SHA-256을 가진 최초 TUF root 파일(`release.rootFile`, `rootSHA256`), 훅과 이관 설정을 담습니다. 필드와 예시는 [`deploy/systemd/README.md`](../deploy/systemd/README.md#호스트-업그레이드)를 따르세요.
2. `deploy/systemd/`의 `codename-upgrade-check.service`와 `.timer`를 설치하고 타이머를 켭니다. 알림만 갱신합니다. 자동 적용을 쓰려면 `codename-upgrade.service`와 `.timer`도 설치하고, 위 README의 설명대로 `upgrade.json`의 `auto`를 켭니다([자동 업그레이드](#자동-업그레이드선택)).

## 시작 전 확인

1. **알림 확인**: 서명 검증을 마친 새 버전이 있으면 웹 콘솔 위쪽 알림 띠와 `codename status`에 새 버전과 **최소 안전 버전**이 표시됩니다. 이 값은 root 도구가 검증한 것만 보입니다(위 [준비](#준비한-번)에서 `codename-upgrade-check.timer`를 켜 두었을 때).
2. **검증된 CP 백업 확보**: 업그레이드는 백업 단계에서 검증한 전체 설치 백업을 확보한 뒤에만 이관으로 넘어갑니다. 최근 백업이 검증을 통과했는지 미리 확인해 두세요.

   ```bash
   codename backup list -o json
   codename backup show "$BACKUP" -o json     # 검증 결과 확인
   ```

3. **진행 중 작업 정리**: 배포·백업 같은 활성 작업이 끝났는지 확인합니다(`codename operation list`).
4. **후보 검증**: 적용 없이 서명과 설치 가능 여부만 확인합니다.

   ```bash
   sudo codename-server upgrade --check
   sudo codename-server upgrade --check --sha256 "$CANDIDATE_SHA256"   # 특정 후보의 digest 대조
   ```

5. **복구 키트와 시각**: 복구 키트가 설치 호스트 밖에 보관되어 있는지, 호스트 시각이 동기화되어 있는지 확인합니다.

사전 점검은 서명·버전·디스크·활성 작업·호환성·백업을 검사합니다. 하나라도 어긋나면 DDL을 실행하기 전에 멈춥니다.

## CP 업그레이드

설치 호스트에서 root로 실행합니다.

```bash
sudo codename-server upgrade
```

도구는 다음 순서로 진행합니다. 각 단계는 구성한 훅(`preflight`·`backup`·`health`)이 승인해야 넘어갑니다.

1. **사전 점검**: 서명(TUF와 Cosign keyless)·버전·디스크·활성 작업·호환성 확인
2. **백업**: 검증한 전체 설치 백업 확보
3. **expand 마이그레이션**: 검증을 마친 후보 바이너리가 내장 이관 SQL만 적용
4. **바이너리 교체와 재시작**
5. **헬스 확인**: API·DB·큐·노드·앱 경로 검증. 실패하면 서명된 호환 창 안에서 검증된 이전 바이너리로 자동 복귀

### 진행 중에 보이는 것

- 진행 동안 API는 조회를 계속 받지만 **새 로그인, 토큰 발급, 사용자·MFA 변경, 조직 쓰기는 보류**됩니다(`E-PLATFORM-002`). 세션 갱신, 로그아웃, step-up을 거친 토큰 폐기는 가능합니다. 시작하기 전에 필요한 세션을 열어 두세요.
- 웹 콘솔과 `codename status`에는 「업그레이드 진행 중」이 표시됩니다. 도구가 멈추면 5분 안에 「업그레이드 실패」 표시로 바뀝니다.

### 실패했을 때

| 상황 | 해야 할 일 |
| --- | --- |
| 사전 점검에서 멈춤 | 출력된 사유(서명, 디스크, 활성 작업, 백업 없음 등)를 해결하고 다시 실행합니다. DB에 아무것도 바뀌지 않았습니다 |
| 「업그레이드 실패」 잠금이 남음(부분 expand, 헬스 실패 등) | `sudo codename-server upgrade --revert`로 검증된 이전 바이너리로 복귀하고 쓰기 잠금을 풉니다 |
| 이관 중 잠금 경합(`reason=55P03` 등) | 막고 있는 DB 트랜잭션이 끝난 뒤 `--revert`로 정리하고 `codename-server upgrade`를 다시 실행합니다. 진단 안내는 [이관 중단과 재시도](research/local-diagnostics.md#이관-중단과-재시도)를 보세요 |
| 도구가 강제 종료됨 | 다시 `codename-server upgrade`를 실행하면 중단된 시도를 먼저 마무리하고 끝납니다. 한 번 더 실행하면 정상 절차를 따릅니다 |
| 호환 창이 지났거나 `transition.json`이 손상됨 | 복귀할 수 없습니다. [복구 리허설과 운영 전환](recovery.md)의 절차로 백업에서 복원합니다 |

헬스 실패로 롤백됐거나 `--revert`로 되돌린 릴리스는 더 높은 버전이 나올 때까지 **자동 적용하지 않습니다**. 직접 `codename-server upgrade`를 실행하면 그 릴리스도 적용합니다.

### 업그레이드 후 확인

```bash
codename status
codename server list -o json        # 서버 연결 상태(Ready)
codename app list -o json           # 앱 상태
codename app logs "$APP" --service web --limit 20 -o json
curl -I https://app.example.com/    # 공개 경로 응답
```

[서버 연결과 자원 관측](fleet-observability.md)에서 `Ready` 서버와 최신 표본을 확인하고, 다음 CP 백업이 검증을 통과했는지 봅니다.

## 자동 업그레이드(선택)

자동 적용은 기본으로 꺼져 있고 설치 운영자가 켭니다. 두 타이머의 유닛은 [준비](#준비한-번)에서 설치합니다.

- `codename-upgrade-check.timer`: 알림만 갱신합니다. 새 버전이 있으면 `GET /api/v1/access`에 새 버전과 최소 안전 버전을 표시합니다. 적용은 하지 않습니다.
- `codename-upgrade.timer`와 `upgrade.json`의 `"auto": true`: `codename-server upgrade --auto`로 적용합니다. 서명된 게시 시각과 이 설치가 같은 digest를 처음 검증한 시각 중 **늦은 쪽부터 48시간이 지나야** 적용하고, 호스트 시계가 뒤로 가면 멈춥니다.
- 자동 적용도 같은 쓰기 보류를 거치므로 타이머 시각은 쓰기가 적은 때로 잡으세요.
- 두 타이머를 함께 써도 설치 작업은 같은 호스트 잠금으로 직렬화됩니다.

## 에이전트(노드) 업그레이드

노드의 root가 각 노드에서 실행합니다.

```bash
sudo codename-agent upgrade
```

- 에이전트는 `/etc/codename/agent-upgrade.json`의 `release` 설정과 노드 고유의 `health` 실행 파일을 씁니다. 독립 검증 뒤 서비스를 재시작합니다.
- 작업에 승인된 고정 값이 있으면 `--version`, `--binary-sha256`, `--targets-sha256`을 함께 전달합니다.
- **CP를 먼저, 에이전트를 나중에** 올립니다. 구형 에이전트는 기존 하트비트로 연결 상태만 제공할 수 있습니다. CP가 신구 버전이 섞인 동안에는 에이전트 갱신을 미루세요([서버 연결과 자원 관측](fleet-observability.md#운영-확인-순서)).
- 에이전트 상태는 `codename-agent status --state-dir "$state" --json`과 `codename agent show`로 확인합니다([노드 설치](node-install.md#중단-후-판단)).
- 에이전트의 롤백도 CP와 같은 안전 하한을 씁니다.
- **Docker 앱 로그 수집이 기본으로 켜집니다.** 이전에 `workloadLogBytes`를 설정하지 않은 `role=workload`, `runtime=docker` 노드는 새 에이전트를 시작한 뒤부터 앱·서비스별 4 MiB로 수집합니다. 이전 동작(꺼짐)을 유지하려면 업그레이드 전에 `workloadLogBytes`를 `-1`로 설정하세요([기본값과 끄기](workload-logs.md#수집-기본값과-끄기)).

## 안전 하한(release floor)

도구는 마지막으로 검증한 릴리스의 `minSafeVersion`을 **안전 하한**으로 기억합니다(상태 폴더의 `release-floor.json`). 하한보다 낮은 서명 릴리스나 같은 버전의 다른 digest는 적용하지 않고 진단을 남깁니다. 이는 저장소 역행 공격을 막기 위한 장치입니다. 키 회전 없이 하한을 지워야 한다면 root가 `codename-server upgrade --reset-floor`(에이전트는 `codename-agent upgrade --reset-floor`)를 실행합니다. 하한을 지운 사실은 출력과 journal에 남습니다.

## 미러를 쓸 때

릴리스 저장소는 `upgrade.json`의 `release.repository`에 HTTPS URL로 지정합니다. 미러는 TUF `metadata/`와 `targets/<channel>/<os>/<arch>/<component>/<version>` 구조를 그대로 게시해야 합니다. 리디렉션과 프록시는 쓰지 않으므로 미러도 같은 호스트·경로 범위를 지켜야 합니다. `repository`만 바꾼 미러 전환은 회전된 root와 하한을 그대로 씁니다.

## 수동 설치

수동으로 구성한 설치를 `install control-plane`이 인수하는 경로는 지원하지 않습니다([지원 범위와 한계](control-plane-install.md#지원-범위와-한계)). 수동 설치의 업그레이드는 [역할별 배포 문서](../deploy/roles/README.md)를 따릅니다.

## 관련 문서

- [복구 리허설과 운영 전환](recovery.md): 호환 창을 넘어 복원해야 할 때
- [오류 코드별 조치](problems.md)
- [로컬 진단과 지원 번들](local-diagnostics.md)
- [`deploy/systemd/README.md`](../deploy/systemd/README.md#호스트-업그레이드): 구성 파일, 훅, 이관 실패 상세
