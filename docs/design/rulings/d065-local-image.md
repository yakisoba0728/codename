# D-065 1항 단일 호스트 로컬 이미지 배포 경로 판정

- 일자: 2026-12-22
- 요청: v0.2 E2E-28 구현 착수 전 코드 지도 작성. 구현 규모와 계약 결정 필요 여부 판정
- 상태: **판정 초안. 구현 보류.** 아래 `사용자 확인 필요` 항목이 풀리기 전에는 DDL·OpenAPI·와이어를 바꾸지 않는다.

## 결론

1. **구현은 D-065가 잡은 1.5인-일에 들어가지 않는다.** 로컬 경로는 빌더의 게시 단계 하나를 빼는 일이 아니다. 레지스트리 계정이 승인 사슬 전체(계획·아티팩트·리비전·서명·GC)의 필수 열이기 때문이다. 현재 코드 기준 추정은 6~8인-일이고, DDL·OpenAPI·와이어 변경이 모두 들어간다. 사용자 결정(D-065 1항의 구현 형태)이 먼저 필요하다.
2. **승인·서명 식별자는 지금과 같은 OCI manifest SHA-256 digest다.** 태그는 어느 층에도 넣지 않는다. 로컬 경로는 digest의 출처를 레지스트리에서 노드의 검증된 OCI 아카이브로 바꿀 뿐이다.
3. **허용 조건은 "빌드 노드와 모든 실행 대상이 같은 서버 하나"다.** 계획 단계에서 닫고(`422 E-REQ-006`), 승인 뒤 위상이 바뀌면 실행 노드가 컨테이너 생성 전에 닫는다(`E-RUN-002`). 새 오류 코드는 만들지 않는다.
4. **실행 노드는 레지스트리 없이 서명한 digest로 아카이브를 검증하고 `docker load`한다.** 실행은 태그가 아니라 검증한 이미지 ID로 컨테이너를 만든다. 같은 태그를 다른 이미지로 바꿔도 대상 digest는 바뀌지 않는다.
5. 새 결정 번호는 없다. D-019 3항과 D-065 1항의 구현 정리다.

## 현상: 코드 지도(main `985df00c`)

| 단계 | 위치 | 사실 |
|---|---|---|
| 빌드 | `internal/adapters/buildkit/buildkit.go` `Build` | 전용 rootless BuildKit이 `image.tar` OCI 아카이브를 내고 `archiveDigest`(`archive.go`)가 `index.json`의 단일 manifest digest를 아카이브 안 blob 해시로 검증한다. 결과는 `Artifact{Digest, Path}`다. |
| 게시 | `internal/builder/agent/build.go` `Run`·`publishBuild` | 대상 URL은 `https` 필수. `ociregistry.PublishOCI`로 push하고 반환 digest가 같아야 한다. 아카이브는 직후 지운다. |
| 입력 거부 | `internal/agent/bootstrap/builder_run.go` `approvedAgentBuild` | `Destination.Repository`·`CredentialVersionId`가 비면 `buildkit.ErrInput`. `registry-push` 전달 자료가 필수다(`matchAgentBuildMaterials`). |
| 기록·서명 | `workcodec/build.go`, `cp/signer/work.go`, `adapters/postgres/{builder_evidence,supply_intake,supply_revision}.go` | 빌더 영수증 `VerifiedBuild`가 digest를 담고, 접수가 `artifact_submissions`에 넣는다. |
| DDL | `0001_init.sql` 627·3077·3604행 | `artifact_submissions.registry_id uuid NOT NULL`(FK `registry_accounts`), 유일키·GC 트리거(`registry_collection_claims`)가 이 열에 의존한다. 605행 `applications.registry_id`만 nullable이다. |
| 계획 | 12 청사진 1193행 | Git 소스 앱은 `build.registryRef`가 필수다. 없으면 `422 E-REQ-006`, `errors[].path`는 그 속성이다. |
| 실행 입력 | `work.proto` `ImageReference{repository, digest, credential_version_id}`, `executor/docker.go` `revision` | `digest`는 정확히 32바이트여야 하고 `repository`는 레지스트리 저장소 이름이다. |
| 이미지 취득 | `adapters/docker/image.go` `resolveImageWith` | `repo@sha256:…`를 inspect하고 없으면 pull 또는 `loadRegistryImage`(`transport/egress/registry_pull.go`가 승인 origin에서 받아 검증한 OCI 레이아웃을 `docker load`). 결과는 `RepoDigests`가 ref와 맞아야 한다(`matchesImageDigest`). 컨테이너는 `image.ID`로 만든다. |
| 시험 | `test/integration/docker/image_pull_test.go` | 비공개 Distribution과 실제 Docker로 pull을 시험한다. 로컬 경로 시험은 없다. |

빌더 Docker 소켓(BuildKit 전용)과 워크로드 Docker 엔진은 다른 프로세스·다른 엔진이다. 같은 서버라도 빌더가 만든 이미지는 워크로드 엔진의 이미지 저장소에 이미 있지 않다. 그리고 `docker load`한 이미지는 `RepoDigests`가 비어 현재 `matchesImageDigest`를 통과하지 못한다.

## 설계

### 신원과 서명

- 승인·서명·`EnsureRevision.image.digest`는 manifest digest 32바이트다. 변경 없다.
- 로컬임을 알리는 값은 서명 입력 안에 있어야 한다(서명 안 값은 서명자가 정하고 노드가 신뢰한다). 후보는 `사용자 확인 필요` Q-1이다.
- 태그는 신원이 아니다. 노드는 `latest` 같은 이름을 해석하지 않는다.

### 빌드와 보관

- 같은 서버의 빌더가 검증한 OCI 아카이브(`archiveDigest` 통과)를 게시하지 않고, 서버 로컬 아티팩트 저장소에 digest 이름으로 보관한다(`<artifactDir>/local/<hex>.oci.tar`, 0600, 빌더 역할 소유).
- 레지스트리 클라이언트·`registry-push` 전달·송신 허용 목록을 만들지 않는다. 빌드 중 외부 호출은 D-019 해석의 베이스 이미지·패키지 가져오기뿐이고 로컬 경로가 더하는 호출은 0이다.

### 실행

- 워크로드 에이전트가 보관소에서 아카이브를 읽는다. 읽기 전에 manifest digest와 모든 config·layer blob의 크기·해시를 서명 digest와 다시 대조한다(`registry_pull`의 OCI 레이아웃 검증을 재사용한다).
- 통과한 아카이브만 자격 없이 `docker load`한다. 적재 뒤 이미지 ID가 검증한 manifest에서 계산한 값(containerd 저장소는 manifest/index digest, 그래픽 드라이버는 config digest)과 같을 때만 `image.ID`로 컨테이너를 만든다. 다르거나 둘 이상이면 컨테이너 생성 0건이다(`E-RUN-002`).
- 이미 로컬에 같은 ID가 있어도 서명 digest와 매핑을 재검증한다. 태그·`RepoDigests`는 판정에 쓰지 않는다.

### 허용 조건과 거부

| 시점 | 조건 | 결과 |
|---|---|---|
| 계획 | 설치의 Docker 서버가 정확히 하나이고 그 서버에 `builder`와 `workload` 역할이 모두 등록돼 있으며 배치 대상이 그 서버뿐이다 | 아니면 `422 E-REQ-006`, `errors[].path`는 `build.registryRef`(Q-3) |
| 승인(signer) | 같은 조건을 서명 시점의 노드 키·세대로 다시 도출한다. 빌드 서버와 대상 서버의 신원(서버 ID·등록 세대)이 같아야 한다 | 불일치는 발급 거부 |
| 승인 뒤 | 두 번째 서버가 등록돼도 이미 서명한 작업은 대상 노드가 같은 서버일 때만 실행된다. 롤백으로 로컬 digest를 다른 서버에 보내는 계획은 계획 단계에서 거부한다 | 실행 노드 거부는 `E-RUN-002`(컨테이너 생성 0) |

### 보존

- 활성·직전 정상·진행 중 digest의 아카이브는 지우지 않는다(F-REG-004와 같은 규칙). 저장소 상한과 정리 순서는 Q-5다.
- 레지스트리 GC 트리거(`registry_collection_claims`)는 로컬 아티팩트에 적용하지 않는다.

## 구현 요구 R-n(승인 뒤 적용)

| ID | 요구 | 영향 | 규모(인-일) |
|---|---|---|---|
| R-1 | 로컬 서명 신원 표시. 서명 입력에 로컬 여부를 싣고 서명자·노드가 검증 | `work.proto`(가산), `workcodec`, signer | 1 |
| R-2 | `artifact_submissions`·`revisions`가 레지스트리 없이 digest를 가질 수 있게 한다(Q-2). GC 트리거·유일키·ACL TSV 동반 | DDL(예약 0173), `db-registry.tsv`, `supply_*` | 1.5 |
| R-3 | `build.registryRef` 생략을 단일 호스트에서만 허용. 계획 거부 규칙 | OpenAPI(속성 선택화, 가산), 계획 코드 | 1 |
| R-4 | 빌더: 게시 없는 `Run` 분기와 로컬 보관소, `registry-push` 요구 제거 | `builder/agent`, `bootstrap/builder_run.go` | 1 |
| R-5 | 워크로드: 아카이브 재검증, 자격 없는 load, 로컬 ID 대조(`matchesImageDigest` 대체 경로) | `adapters/docker/image.go`, `executor/docker.go` | 1.5 |
| R-6 | 같은 서버 판정을 signer·계획 두 곳에서 같은 함수로 도출 | `cp/signer`, 계획 | 0.5 |
| R-7 | 보존·정리와 용량 상한 | 빌더·워크로드 에이전트 | 0.5 |
| R-8 | 시험: E2E-28 4개 단언 | 아래 | 0.5 |
| R-9 | 사용자 문서(first-deployment 단일 호스트 절) | docs | 0.25 |

### 시험 계획(R-8)

단위: 신원 대조(digest 불일치·blob 변조·다중 manifest 거부), 위상 판정 표, 계획 거부 코드. 통합(`-tags=integration`, `test/integration/docker`, DinD 호스트):

1. 같은 호스트 로컬 이미지를 승인 digest로 배포하면 컨테이너 이미지 ID가 그 digest의 이미지와 같다.
2. 같은 태그를 다른 이미지로 다시 만들어도 `EnsureRevision` 대상 digest와 실행 이미지 ID가 그대로다.
3. 카운터를 건 레지스트리 스텁과 송신 기록으로 외부 레지스트리 요청 0건을 확인한다(로컬 경로에 레지스트리가 설정돼 있어도 0).
4. 서버 2대 설치에서 같은 요청은 `422 E-REQ-006`이고, 노드는 컨테이너를 만들지 않는다.

DinD 시험은 Linux Docker가 필요하다. macOS 호스트에서는 `scripts/lab/suite.py`로 직접 돌리지 못할 수 있으므로 실행 결과는 컨테이너 안 실행으로 기록한다.

## 사용자 확인 필요

- **Q-1 로컬 신원 표현.** (a) `ImageReference`에 가산 필드 `bool local`을 둔다(권장, 서명 입력에 들어가 명시적). (b) 예약 저장소 이름 `codename.local/<서비스>`를 쓴다(와이어 변경 없음, 이름 규칙으로 구분하므로 약함).
- **Q-2 DDL 형태.** (a) `registry_id`를 nullable로 바꾸고 `local` 판별 검사를 둔다(권장). (b) 설치마다 합성 "local" 레지스트리 계정을 만든다(계정 의미·자격 열이 거짓이 됨).
- **Q-3 계획 표면.** `build.registryRef` 생략으로 로컬 경로를 켜는지, 명시 값(`build.local: true`)을 요구하는지. 암묵 선택은 실수로 단일 호스트 로컬을 고를 수 있다.
- **Q-4 진입 범위.** E2E-28 문구("로컬 이미지의 승인 digest", "동일 태그 교체")는 Git 빌드 산출물 외에 사용자가 호스트에서 직접 만든 로컬 이미지(`app:latest`)를 digest로 배포하는 경로도 가리킬 수 있다. 후자는 이미지의 출처를 서명자가 증명할 수 없고(빌더 서명 없음) 아카이브 보관소도 없다. v0.2에서 (a) Git 빌드만, (b) 둘 다 중 무엇인가. (b)면 "호스트 관리자가 digest를 승인"하는 새 출처 클래스가 필요해 별도 결정이다.
- **Q-5 보존 상한.** 로컬 아티팩트 보관소의 용량 상한·초과 시 새 빌드 거부 여부(코드는 `E-BUILD-002`의 출력 상한과 같은 분류 가능).
- **Q-6 같은 서버의 정의.** 서버 ID·등록 세대 일치로 정의했다. 같은 물리 호스트에 에이전트가 두 서버로 등록된 경우는 다중 서버로 보아 거부한다.
- **Q-7 1 GiB `evaluation`.** 로컬 빌드는 2 GiB 이상이 필요하다(D-065 2항). 1 GiB 프로필에서 로컬 보관소만 쓰는 이미지 배포(Q-4 (b))를 허용하는지.

## 영향

- 문서: 01 F-REG-003·F-BLD-006(로컬 경로 문구는 이미 있음), 02 DDL, 05 첫 배포 흐름, 06 §6.1 E2E-28, 12 `RunBuild`·ImagePull 절, `rulings/imagepull-contract.md`(로컬은 자격 없는 적재라 자격 표는 해당 없음).
- 계약: 승인 전 상태에서는 OpenAPI·proto·DDL·오류 원장을 바꾸지 않았다. 확정 시 가산 변경만 필요하다(오류 원장은 불변).
- 이 판정으로 코드는 바뀌지 않았고 E2E-28은 아직 통과하지 않는다.
