# 청사진 v1 후속의 구현 동기화 요청

청사진 v1 후속 판정에서 「구현이 정본과 다름」은 0건이었다. 구현 코드를 고칠 요청은 없다. 다만 구현이 해시로 고정한 정본 파일 세 개가 바뀌었다. 다음 청사진 동기화 때 아래 순서로 받는다. 동작, 공개 계약, DDL(`0001_init.sql`), 권한 등록부는 바뀌지 않는다. 근거는 00 B.13.10 「정본 반영 3차」 38·50·51행이다.

| 정본 파일 | 이전 sha256 | 새 sha256 | 구현의 고정 위치 | 바뀐 내용 |
|---|---|---|---|---|
| `blueprint/openapi.yaml` | `0aae9be03e3393fbb27d14feca108f4595b39f4d7c20f37459e14900bea385e4` | `d628513bc45fc1cba482f6cb92e815ec7a8eb1377a43e1e551701d3016cd839a` | `api/blueprint.sha256`의 `api/openapi/openapi.yaml` | `PlacementDelegation.eligibleNodeCount`·`PlacementExplanation.available` 설명에 클러스터 후보 조건을 더했다. 형식·필수 속성·경로는 그대로다. |
| `blueprint/verification/db-boundaries.sql` | `7c6a1119f564e5676d09b3316064912a2338a9698460e3a8fed92b77f8563e9c` | `c4c0a6462047df4513306ca2a0a3800d80d6dec8908172534515e18dc7b59b7c` | `db/migrations/blueprint.sha256`의 `test/integration/postgres/testdata/db-boundaries.sql` | 멤버십 폐기 사례에 설치 문맥을 넣었다. 파일 끝에 R4RV-007 사례 넷을 더했다. |
| `blueprint/verification/db-lifecycle.sql` | `33b9aa8cab995aecc9713b49f9d5291d0b6551013c55c0540d61ad152545cdc9` | `089867f7f0044228f4b3ab2cc2a1e2e9ee0914ecf899f94d1e26080f7c1f5cd1` | `db/migrations/blueprint.sha256`의 `test/integration/postgres/testdata/db-lifecycle.sql` | G-1~G-6 이름표를 실제 역할(`signer`)로 고쳤다. G-7은 등록부대로 `signer`의 `id`·`decommissioned_at` 읽기를 허용하고 등록되지 않은 열 읽기를 거부한다. |

`db-round6-allowed.tsv`도 주석만 바뀌었다(이전 `dc9a9fd5…`, 새 `e1aa59e7…`). 구현은 이 파일을 고정하지 않는다. 네 파일의 전체 diff는 blueprint-followup-sync.diff에 있다.

## 확인한 것

구현 `26ae3d3e`의 스냅샷에서 바뀐 정본에 대해 다음을 확인했다.

- `./api/blueprint-pins check`는 `openapi.yaml`만 다르다고 보고했다. 편집 전 정본에서는 통과했다.
- `./db/migrations/sync-blueprint check`는 `db-boundaries.sql`·`db-lifecycle.sql`만 다르다고 보고했다. 편집 전 정본에서는 통과했다.
- `tools/parity`의 작업 카탈로그(12 §5.3)는 편집 전후 출력이 같다.
- 정본 `0001_init.sql`의 sha256은 구현이 고정한 값(`6abf07a8…`)과 같다. 그래서 정본 검증기를 정본 DDL로 돌린 결과(`recheck-postgres.sh` 통과)는 구현 DDL에도 그대로 적용된다.

## 요청

1. **OpenAPI.** `./api/sync.sh <ROOT>/final/blueprint`를 돌린다. 생성 코드에서는 `EligibleNodeCount`·`Available`의 설명 주석(`internal/gen/openapi/server/server.gen.go`와 `internal/gen/openapi/client/client.gen.go`에 두 곳씩)과 서버의 내장 명세(`swaggerSpec`, `embedded-spec: true`)만 바뀐다. 그 뒤 `api/blueprint.sha256`의 `api/openapi/openapi.yaml` 행이 새 값인지 확인한다.
2. **DB 검증기.** `./db/migrations/sync-blueprint sync <ROOT>/final/blueprint`를 돌린다. `testdata/db-boundaries.sql`·`testdata/db-lifecycle.sql`과 `db/migrations/blueprint.sha256`의 두 행이 바뀐다.
3. **통합 시험 변형본(선택).** 구현의 통합 시험은 정본 사본이 아니라 `test/integration/postgres/testdata/migrated/`의 변형본을 돈다(`fixtures_test.go`). 그래서 다음은 구현 CI에서 돌지 않는다. 동작 차이는 아니다. 같은 DDL에서 정본 검증기가 통과했기 때문이다.
   - R4RV-007 사례 넷(이번에 정본에 더함): 수집 중 digest의 제출·리비전 연결 `23514`, API의 수집 예약 추가 거부, 살아 있는 행 삭제 0행과 수집 완료 행 삭제, 재제출 뒤 재수집. `migrated/db-boundaries.sql` 끝에 정본 사례를 그대로 붙이면 된다. 정본 사례는 `\connect - postgres`·`worker_login`·`api_login` 묶음만 쓰므로 `runSQLFixture`로 돈다.
   - 이번 변경 전부터 변형본에 없던 정본 사례: 복구 역할 폐기 열 목록의 `('secret_versions','revoked_at')`, 복구 역할의 공급자 비활성화 1행과 재활성화 거부. 근거는 D-059 보강(구현 요청 R5의 `secret_versions.revoked_at` 조건, QA8B-005의 `recovery_deactivate_only`)이다.
   - `migrated/db-lifecycle.sql`의 TRG-1 이름표가 「signer」다. 실제로 그 줄은 `worker` 묶음 안에 있다. 정본처럼 「worker」로 고친다.

1·2는 정본과 구현의 핀을 다시 맞추는 일이다. 3은 구현 CI가 정본 사례를 직접 돌게 하는 선택 작업이다.

## 4차 추가(사용자 결정 #22, 2026-12-05)

이 요청 뒤 사용자 결정 #22(빌드 실패 전용 코드)로 구현이 고정한 정본 파일 두 개가 더 바뀌었다. 근거는 00 B.13.10 「정본 반영 4차」 58·59행이다. 위 표의 `openapi.yaml` 새 값(`d628513b…`)은 이제 중간값이다.

| 정본 파일 | 구현 고정값 | 새 sha256 | 구현의 고정 위치 | 바뀐 내용 |
|---|---|---|---|---|
| `blueprint/openapi.yaml` | `0aae9be03e3393fbb27d14feca108f4595b39f4d7c20f37459e14900bea385e4` | `b90acc9dd20290657ce2f796f81bfa7e459bf0f1c431234ee786fc30336dd620` | `api/blueprint.sha256` 1행 | 3차 변경에 더해 `OperationStatus.problem` 설명과 `getOperation` 200 예시 둘(`buildFailed`·`buildLimitExceeded`)이 들어갔다. 형식·필수 속성·경로는 그대로다. |
| `blueprint/verification/agent-preimages.json` | `5d50d96d6e0296a9c6fe1cc0aefb250caab6e43f8846740ac3e45e13652e95c7` | `bd0ee9c2b290083fbe7480eb1102dd508492c290f09a31019d8d118ed4b0f917` | `api/blueprint.sha256` 7행 | 벡터 49개가 50개가 됐다. `work-receipt-run-build-completed-build`의 코드가 `E-BUILD-001`로 바뀌었고 `work-receipt-run-build-completed-build-limit`(`E-BUILD-002`)가 더해졌다. |

- 구현 `26ae3d3e` 스냅샷에서 `./api/blueprint-pins check`는 이 두 파일만 다르다고 보고했다. `tools/parity`의 작업 카탈로그는 4차 전후가 같다.
- 요청 1의 `./api/sync.sh`는 두 파일을 함께 받는다. 그 뒤 `api/blueprint.sha256` 1행은 `d628513b…`가 아니라 위 새 값이어야 한다.
- 4차 변경은 3차와 달리 동작을 바꾼다. 서명 벡터가 하나 늘어 `test/contract/workcodec_test.go`의 생성자 표도 고쳐야 한다. 그래서 동기화는 [빌드 실패 코드 구현 요청](build-error-codes.md)의 R8과 함께 한다.

## 5차 추가(웹훅 훅 ID 노출 판정, 2026-12-05)

[웹훅 훅 ID와 수신 경로의 노출 판정](webhook-hook-exposure.md)이 `openapi.yaml`을 다시 바꿨다. `GitHubSourceSummary`에 선택 필드 `webhookPath`를 더했고 `HookId` 설명을 바꿨다. `agent-preimages.json`은 그대로다.

- 동기화 뒤 `api/blueprint.sha256` 1행은 위 4차 값(`b90acc9d…`)이 아니라 `2e5f1274905b029fa0f2cdfbfd8b4b85a8e2277004d19e3e8504b9ffdea9bed9`이어야 한다. 7행은 4차 값 그대로다.
- 생성 코드에는 선택 필드 하나가 더 생긴다. 서버의 소스 조회가 이 필드를 채우는 일은 그 판정 문서의 R1이다.
