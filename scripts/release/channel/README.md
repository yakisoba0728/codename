# 오프라인 서명과 채널 준비

```sh
go build -mod=readonly -o bin/channel ./scripts/release/channel
go test -race -count=1 ./scripts/release/channel ./internal/platform/update
scripts/release/test-ci-sign.sh "$(scripts/lab/install-tool cosign)"
```

Linux에서 실행한다. `channel`은 검증을 마친 새 디렉터리까지만 만든다. 서명 장치 접근과 외부 게시 권한은 운영자가 관리한다. 외부 게시는 [후보 판정표](../../../docs/alpha-acceptance.md)와 [출시 절차](../README.md)를 따른다. 결과물을 실행 중인 서버의 문서 루트에 직접 쓰지 않는다.

## 1. 최초 신뢰 루트

`keys/`에 다음 이름으로 PKIX `PUBLIC KEY` PEM 파일을 각각 하나씩 둔다. 각 역할은 서로 다른 키를 사용한다.

| 파일 | 역할 |
| --- | --- |
| `root.pem`, `root-spare.pem` | 오프라인 신뢰 루트, 기본 장치와 예비 장치 중 하나로 서명 |
| `targets.pem`, `targets-spare.pem` | 오프라인 대상 목록, 기본 장치와 예비 장치 중 하나로 서명 |
| `snapshot.pem`, `timestamp.pem` | 별도 온라인 서명자 두 개 |

하드웨어 키의 공개 부분을 먼저 독립적으로 대조한다. `-spare`는 해당 작업의 오프라인 서명자만 바꾼다. `root` 명령은 **최초 버전 1**을 만든다. 이미 배포한 루트의 교체는 기존·새 루트의 정족수와 중간 버전을 검증하는 별도 절차가 필요하다. 새 초기 루트로 기존 설치를 덮어쓰지 않는다.

```sh
umask 077
printf '{"expires":"%s"}\n' "$ROOT_EXPIRY_UTC" > root-plan.json
bin/channel root -plan root-plan.json -keys keys -work work/root -out root.json
```

종료 코드 **3**이면 서명 요청이 생성되었다. 검토한 공개 키와 만료, 표준화된 `work/root/root.payload`의 내용, 표시된 SHA-256을 대조한다. 승인된 장치에서 이 파일의 **바이트 그대로** 서명하고 바이너리 서명을 `work/root/root.sig`에 둔다. 예를 들어 P-256은 SHA-256을 한 번 적용한 ECDSA ASN.1 DER 서명, Ed25519는 원문에 대한 64바이트 서명이다. 해시의 16진수 문자열, Base64 텍스트, 추가 개행이 들어가지 않게 한다. 같은 명령을 다시 실행한다. 성공하면 표시되는 `rootSHA256`과 루트 파일을 별도 신뢰 경로로 설치 담당자에게 전달한다.

## 2. 승격 계획

승인자가 확인한 **같은** RC의 `release-signed` 디렉터리를 고정한다. 다운로드한 설치 패키지 내부와 최종 출시 아티팩트는 `SHA256SUMS`의 범위가 다르므로 하나를 선택하고 최초부터 그 해시를 유지한다. `manifestSHA256`은 선택한 `SHA256SUMS` 원문의 SHA-256이고, `source`는 `SOURCE_COMMIT`의 40자리 값이다. 아래 꺾쇠 값과 예시 시각을 실제 승인 기록으로 바꾼다.

```json
{
  "rootSHA256": "<신뢰 루트의 소문자 64자리 SHA-256>",
  "generation": 1,
  "targetsExpire": "2027-04-01T00:00:00Z",
  "snapshotExpires": "2027-01-09T00:00:00Z",
  "timestampExpires": "2027-01-03T00:00:00Z",
  "promotion": {
    "source": "<검증한 소스 커밋>",
    "manifestSHA256": "<승인한 체크섬 목록의 소문자 64자리 SHA-256>",
    "version": "v0.1.0-rc.1",
    "channel": "beta",
    "minSafeVersion": "v0.1.0-rc.1",
    "observedSince": "2026-12-30T00:00:00Z",
    "publishedAt": "2027-01-02T00:00:00Z",
    "compatibleUntil": "2027-01-16T00:00:00Z"
  }
}
```

- 관찰 시작부터 승인된 게시 시각까지 48시간 이상이어야 한다. 게시 시각은 미래일 수 없고 호환 복귀 기한은 아직 남아 있어야 한다. 도구가 검사하는 값은 입력한 시각이다. 실제 관찰 기록과 일치하는지는 승인자가 확인한다.
- 만료는 현재 시각보다 뒤이며 timestamp ≤ snapshot ≤ targets ≤ root 순이다. 날짜는 UTC로 기록한다.
- CI가 서명한 `rc` 채널의 `vX.Y.Z-rc.N`을 `beta` 또는 `stable`에 연결한다. 공개 채널과 내장 버전은 별개다. 예를 들어 `stable`로 올린 `v0.1.0-rc.1`은 CLI와 설치 이력에 그대로 `v0.1.0-rc.1`로 표시된다. 재빌드하거나 표시를 `v0.1.0`으로 바꾸지 않는다.
- 운영자가 신뢰 경로로 별도 배포한 고정 Cosign과 Sigstore 신뢰 루트의 절대 경로를 쓴다. 참조 경로는 설치 클라이언트와 같은 소유권·권한 검사를 통과해야 한다. 서명 검증은 고정한 공식 저장소의 `main` 출시 워크플로와 OIDC 발급자에 대해 오프라인으로 실행한다. 시험용 로컬 후보와 nightly는 이 경로로 승격할 수 없다.

```sh
bin/channel stage -root root.json -plan generation-1.json -work work/g1 \
  -bundle "$RC" -cosign "$COSIGN" -trusted-root "$SIGSTORE_ROOT" -out repo-1
```

`targets.payload` → `snapshot.payload` → `timestamp.payload` 순서로 종료 코드 3이 돌아올 때마다 해당 역할의 검토·서명을 거쳐 같은 디렉터리에 `<역할>.sig`를 놓고 같은 명령을 다시 실행한다. 요청 파일은 전송 전과 서명 직전에 대조한다. **0**만 성공이고 **1**은 오류다. 계획·입력·만료가 변경되면 새 작업 디렉터리에서 검토를 다시 시작한다. 작업 디렉터리는 0700이고 매 세대 독립적으로 관리한다.

## 3. 갱신과 회수

다음 계획에서는 `generation`을 1 올리고 `previousTimestampSHA256`에 직전 `metadata/timestamp.json`의 검증한 SHA-256을 넣는다. 명령에 `-previous repo-1`을 추가하고 새 출력과 작업 경로를 쓴다. 직전 저장소에서 서명, 메타데이터 간 해시·길이·버전, 모든 대상 바이트를 다시 확인한다.

| 작업 | 계획과 인수 |
| --- | --- |
| 안정 채널 승격 | `promotion.channel`을 `stable`로 지정한다. 앞서 승인한 RC와 동일한 서버·에이전트 및 서명 번들을 요구한다. |
| N-1 패치 | `promotion.backport`를 `true`로 설정한다. 직전 출시 마이너의 서명된 별칭만 갱신하고 전체 `latest`는 유지한다. 승인자는 N-1 지원 범위를 확인한다. |
| 온라인 갱신 | `promotion`과 `recall`, `-bundle`을 생략한다. `targetsExpire`가 같으면 이전 `targets.json`을 그대로 쓰며 두 온라인 서명만 갱신한다. |
| 오프라인 갱신 | 같은 방식으로 `targetsExpire`를 변경해 targets 서명부터 갱신한다. |
| 회수 | `promotion`과 `-bundle`을 빼고 `"recall": {"channel":"beta","version":"v0.1.0-rc.1","reason":"배포 중지 사유"}`를 기록한다. 채널별로 새 세대를 만든다. |

회수는 원본과 해시를 보존하고 버전과 해당 버전을 가리키는 별칭을 회수 상태로 만든다. 과거 버전으로의 복귀나 digest 고정 요청에도 회수를 적용한다. 회수는 사용 중인 앱이나 데이터베이스를 복원하지 않는다.

## 4. 게시와 설치 설정

출력에는 `root.json`, `metadata/{targets,snapshot,timestamp}.json`과 `targets/<채널>/linux/amd64/<컴포넌트>/{<버전>,<버전>.sigstore.json,vX.Y,latest}`가 있다. 게시 담당자는 검증한 새 디렉터리 전체를 한 번에 전환한다. 본문과 메타데이터가 섞이지 않게 하고 이전 세대와 승인 기록을 보존한다. 서명 작업 폴더와 키 자료는 공개 경로에서 제외한다.

서버와 에이전트의 업그레이드 설정에서 `release.repository`는 저장소 기본 HTTPS 주소, `release.rootFile`과 `release.rootSHA256`은 처음에 독립적으로 받은 신뢰 루트, `release.channel`은 선택한 채널이다. `release.minorPin`을 `"v0.1"`로 지정하면 해당 마이너의 서명된 최신 패치만 추적한다. 고정 필드를 생략하면 전체 `latest`를 쓴다. 없는 마이너나 형식 오류는 거부한다. 고정 변경으로 이전에 검증한 최소 안전 버전과 캐시를 초기화하지 않는다.

외부 게시 후 빈 캐시와 기존 캐시 양쪽에서 갱신을 검사하고, 서명된 설치 파일과 관찰 대상을 다시 대조한다. 로컬 시험은 일회성 키와 격리된 인증기관을 사용한다. 공식 OIDC 서명, 물리 장치, 외부 게시와 관찰 기록은 각각 별도 증거로 남긴다.
