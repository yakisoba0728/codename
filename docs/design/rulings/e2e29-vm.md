# E2E-29 1 GiB VM의 구성과 RC 수용 형태 판정

- 일자: 2026-12-08
- 요청: E2E-29 구현(브랜치 `feat/e2e29-vm` `43d6ce19`, `test/e2e/ROLE-JOURNEYS.md` E2E-29 행 갱신)이 남긴 판정 질문
- 차이 기록: `e2e29-vm.diff`

## 결론

1. **VM 안에 둘 것.** 06 §6.1 E2E-29의 「evaluation 1 GiB」는 사용자가 1 GiB 호스트 하나에 올리는 `evaluation` 단일 호스트 설치다. VM 안에 상주하는 것은 이 설치의 구성뿐이다. 다음과 같다.
   - CP 네 역할
   - 번들 PostgreSQL 18.7(제품 기본 설정)
   - 워크로드·에지 에이전트
   - Docker Engine
   - 배포한 앱
2. **하네스는 VM 밖.** 시험 프로세스, 독립 관측기, 랩 레지스트리, 랩 Git·DNS·CA는 VM 밖에 둔다. 빼도 되는 것이 아니라 빼야 한다. 노드 흉내 DinD는 VM 밖으로 빼는 것도 허용하지 않는다. 노드는 VM의 Docker Engine 위의 실제 에이전트다.
3. **v0.1 RC 수용 형태.** CI 필수 잡이 아니다. 같은 로컬 서명 후보로 로컬 KVM에서 다시 실행할 수 있는 절차와 그 실행 기록을 RC 증거로 받는다. 이것은 D-035의 실제 VM 판정이다. CI는 VM 없이 거부 단언을 회귀로 지킨다. CI로 옮기려면 Runquill 러너가 그 잡에만 `/dev/kvm`을 주어야 한다. GitHub 호스티드 러너는 쓰지 않는다(D-072).
4. **드라이버 방식.** VM 안에 `deploy/roles`의 수동 절차대로 단일 호스트 설치를 한다. 이 절차를 랩 스크립트로 고정한다. 픽스처를 VM 안에 그대로 두는 재설계는 하지 않는다.
5. **QR-11과의 관계.** QR-11은 운영 조립의 유휴 예산이다. E2E-29는 1 GiB VM의 구성별 상주 RSS를 06 §6.4의 `evaluation` 별도 측정으로 기록할 뿐이고, QR-11 판정에 쓰지 않는다.

새 결정 번호는 없다. OpenAPI·와이어·DDL·등록부·오류 원장은 바꾸지 않는다.

## 현상

| 항목 | 실측(오케스트레이터 전달, `ROLE-JOURNEYS.md` 61행) |
|---|---|
| VM | 1024 MiB KVM, MemTotal 961 MiB, 스왑 0 |
| 후보 | 로컬 서명 후보 `fb4af0e8`(VM 안에서 `verify-local-candidate.sh` 검증) |
| 빌드 거부 | VM 안 단언과 호스트의 외부 관측기 모두 통과. `422 E-RUN-002`·「2 GiB」, 효과 0 |
| 사전 준비 OCI | 두 번 실패. 1차는 API 연결 `EOF`, 2차는 MemAvailable 15 MiB 뒤 조회 시간 초과. 커널 OOM 0 |
| 최저 시점 상주 메모리 | CP 네 역할 합 약 64 MiB, 픽스처 PostgreSQL 약 300 MiB, VM 안 시험 프로세스 117 MiB, 노드 흉내 DinD dockerd 3개 약 85 MiB, 랩 레지스트리 53 MiB |
| 설치 | 원샷 설치기 없음. `deploy/roles/README.md`의 수동 절차뿐 |

VM 안 상주 메모리 가운데 시험 프로세스·DinD·랩 레지스트리는 제품 설치에 없는 것이다. 합하면 약 255 MiB다. 픽스처 PostgreSQL도 제품 기본 설정인지 확인되지 않았다. 그래서 이 실패로 「제품이 1 GiB를 넘는다」고 판정할 수 없고, 「1 GiB에서 된다」고도 할 수 없다.

## 판정 1. 「1 GiB」가 VM 안에 두기를 요구하는 것

정본 근거:

- D-065 2항과 D-008 5항은 「`evaluation` 프로필은 1 GiB에서 이미지 배포만 지원」이라고 적었다.
- 02 §1.2의 `evaluation` 행은 「CP·PostgreSQL·워커 호스트를 함께 둘 수 있다」고 적었다.
- 06 §6.4 참조 온보딩은 「새 VM」에서 `evaluation` 1 GiB를 별도로 재고, 상주 CP·DB RSS를 관측한다.

그래서 1 GiB는 그 호스트에 설치가 상주시키는 전체의 조건이다. VM 안에는 다음을 둔다.

| 구성 | 조건 |
|---|---|
| CP `api`·`gateway`·`worker`·`signer` | 서명 후보의 운영 빌드. `deploy/roles`의 역할 계정·소켓·권한 분리 |
| 번들 PostgreSQL | D-008 1항의 고정 이미지(`postgres:18.7@sha256:64c8b0d3…`). 설정은 제품 기본값이다. 시험용 설정을 쓰지 않는다 |
| 에이전트 | 워크로드와 에지 역할. 그 VM의 Docker Engine을 쓴다 |
| Docker Engine | D-035 2항의 고정 버전 |
| 앱 | 사전 준비한 OCI에서 배포한 컨테이너 |

경계:

- **단기 명령.** 설치·초기화·로컬 일회 승인 같은 운영 명령은 SSH로 VM 안에서 실행해도 된다. 실행을 마치면 끝나는 프로세스여야 한다. 배포 단계 동안 VM 안에 상주하는 하네스 프로세스는 없어야 한다.
- **합격용 조정.** 합격을 위해 VM 안에서만 바꾼 설정(PostgreSQL 매개변수, 역할 환경 변수, 커널 조정)은 쓰지 않는다. 바꾸려면 제품 기본값(설치 절차와 `deploy/`)에 넣고, 그 커밋을 후보에 포함한다.
- **메모리와 스왑.** 「1 GiB」는 VM에 준 메모리 1024 MiB다. 커널이 보는 MemTotal(이번 961 MiB)은 기록한다. 스왑은 0으로 판정한다. 클라우드 이미지 기본값이고, 제품이 스왑을 전제로 하지 않기 때문이다.

## 판정 2. 하네스를 VM 밖으로

- **시험 프로세스·CLI·관측기.** VM 밖에 둔다. CLI는 원래 사용자 작업 환경의 원격 클라이언트다. 독립 관측(06 §6.1 E2E-29 「외부 HTTPS」, §1의 관측기 시계)은 VM 밖이어야 성립한다.
- **랩 레지스트리.** VM 밖에 둔다. D-065 4항대로 알파의 「사전 준비한 이미지」는 외부 레지스트리에 있다. 레지스트리는 설치의 구성이 아니다.
- **랩 Git·DNS·CA.** VM 밖에 둔다. 빌드 거부의 Git 트리거 경로도 VM 밖의 랩 Git에서 보낸다.
- **노드 흉내 DinD.** 허용하지 않는다. VM 밖으로 빼도 마찬가지다. D-035 4항은 DinD 하네스를 개발·PR용으로 두고 출시 게이트에서 인정하지 않는다. 워크로드 호스트를 VM 밖에 두면 「1 GiB 호스트 하나에서 배포」를 입증하지 못한다.
- **외부 HTTPS 경로.** 관측기는 VM의 네트워크 인터페이스를 거쳐 에지 리스너에 닿는다. 예: QEMU 포트 전달이나 랩 브리지. SSH 포워드는 VM 안의 루프백으로 들어가 네트워크 경로와 방화벽을 건너뛴다. 그래서 HTTPS 판정에 쓰지 않는다. SSH는 관리와 메모리 표집에만 쓴다. 인증서 발급은 E2E-04가 다룬다. E2E-29는 사전 발행 랩 TLS도 받는다.

## 판정 3. v0.1 RC 수용 형태

- **D-035 3·4항.** RC는 실제 VM으로 판정한다. D-035 보강(2026-12-04)은 RC 서명 아티팩트를 이 호스트의 로컬 후보 서명으로 만들고 로컬 KVM VM 설치를 쓴다고 정했다. 혼합 8 VM 같은 실제 VM 판정도 CI 잡이 아니라 로컬 KVM 실행과 재실행 절차로 기록한다(`review/final/d035-vm/REPORT.md`).
- **E2E-29의 수용 형태.** 위와 같다. RC 후보 SHA와 같은 로컬 서명 후보로 재실행 절차(R-5)를 실행한 기록이 v0.1 RC의 E2E-29 증거다. 필수 E2E 목록에는 이 기록이 있을 때 「통과」로 올린다. 같은 SHA의 기록이 없으면 미실행이다.
- **CI.** `ir6-e2e-roles`는 VM 없이 `TestE2E29`의 거부 단언을 회귀로 지킨다. 대상은 `422 E-RUN-002`, 2 GiB 표기, 효과 0이다. 이 잡의 녹색은 1 GiB 조건의 통과가 아니다.
- **재실행.** 첫 실행의 실패는 재실행으로 지우지 않는다. 다시 실행할 수 있는 경우는 인프라 원인일 때 한 번뿐이고 사유를 기록한다(D-035 5항, 06 §4.5).
- **CI로 옮길 때(선택).** 다음을 모두 갖춰야 한다. 그 전에는 CI 필수로 두지 않는다.
  - Runquill 일회용 러너(D-072)가 그 잡에만 `/dev/kvm`을 장치와 그룹으로 준다. 특권 컨테이너는 쓰지 않는다.
  - 대상은 야간·RC 워크플로에서만이다. PR에서는 돌리지 않는다.
  - 기반 이미지를 해시로 고정한다.
  - 잡 종료 때 VM·overlay·키를 정리한다.
  - VM 시간을 06 §4.5의 「VM 준비·조정」이나 RC 항목에 계상한다.
  - GitHub 호스티드 러너는 쓰지 않는다(D-072 1항).

## 판정 4. 드라이버 방식

| 안 | 판정 | 이유 |
|---|---|---|
| **VM에 `deploy/roles` 수동 절차대로 단일 호스트 설치** | **채택** | 판정 1의 구성을 그대로 만든다. 사용자가 할 설치와 같은 절차이고, 서명 후보의 아티팩트만 쓴다. |
| 픽스처 재설계(시험 프로세스와 픽스처 PostgreSQL을 VM 안에 두고 줄임) | 버림 | 픽스처 PostgreSQL은 제품 기본 설정이 아니다. VM 안에 하네스가 남으면 판정 1·2를 어긴다. 줄인 하네스 메모리만큼 결과가 하네스에 달린다. |

원샷 설치기는 이 판정의 전제가 아니다. 수동 절차를 랩 스크립트로 고정하면 된다. 설치기가 생기면 그 설치기로 바꾼다.

## 구현 요건

### R-1. 단일 호스트 설치 드라이버(필수)

- `scripts/dev/e2e29-vm`에 설치 단계를 더한다. 순서는 다음과 같다.
  1. 서명 후보 검증(`verify-local-candidate.sh`)
  2. `deploy/roles`의 sysusers·tmpfiles·서비스 단위 배치
  3. 번들 PostgreSQL 18.7 고정 이미지 기동
  4. `db/roles.sql` → `db/database-access.sql` → `db/new-install-schemas.sql`
  5. 역할별 자격·`server.json` 배치와 네 역할 기동
  6. `init --isolation evaluation`
  7. 워크로드·에지 에이전트 등록
- 각 단계는 VM 안의 단기 명령이다. 설치가 끝나면 VM 안에 하네스 프로세스가 없어야 한다.
- PostgreSQL과 역할의 설정은 저장소의 제품 기본값만 쓴다. 바꾼 값이 있으면 설치 기록에 표시하고 그 실행은 판정에 쓰지 않는다.

### R-2. 시험 프로세스를 VM 밖으로(필수)

- `TestE2E29`는 VM 밖에서 돈다. VM의 API(포트 전달)와 CLI를 원격으로 부른다. `CN_TEST_VM_BINARY_DIR`로 VM 안에서 시험 프로세스를 돌리는 경로는 이 판정의 증거에 쓰지 않는다.
- 랩 레지스트리·랩 Git·DNS·CA는 VM 밖에서 띄우고, VM은 그 주소로만 접근한다.
- 노드 흉내 DinD는 쓰지 않는다. 배포 대상은 VM의 Docker Engine 위의 에이전트다.

### R-3. 관측(필수)

- `scripts/dev/e2e29-observe`는 HTTPS를 VM 네트워크 경로(QEMU 포트 전달이나 랩 브리지)로 보낸다. 라우트 호스트 이름(SNI)과 랩 CA로 검증한다. SSH 포워드는 관리와 표집에만 쓴다.
- 빌드 거부 판정은 지금처럼 VM 밖 관측기에서 한다. 대상은 `422 E-RUN-002`, 2 GiB 표기, 계획·작업·`RunBuild` 의도 0이다.
- 표집 대상은 다음과 같다. 표집은 VM 안 상주 프로세스 없이 SSH 단기 명령으로 한다.
  - 구성별 VmRSS(CP 네 역할 합, 모든 `postgres` PID 합, 에이전트, `dockerd`·`containerd`, 앱)
  - MemAvailable 최저값
  - 커널 OOM 수

### R-4. 판정(필수)

- 통과는 다음을 모두 만족할 때다.
  - 사전 준비 OCI의 외부 HTTPS 200
  - 빌드 거부 단언
  - 커널 OOM 0
  - 시험의 기존 기한 안 완료
- 메모리 수치는 기록이다. 새 합격 수치는 두지 않는다. 측정 근거가 없기 때문이다.
- 판정 1·2를 어긴 실행은 무효다. 예: VM 안 하네스, DinD, 합격용 조정. 무효인 실행은 통과로도 실패로도 세지 않는다.
- 판정에 맞는 실행이 메모리 부족으로 실패하면 제품 실패다. 고칠 길은 두 가지다. 제품 기본값을 줄이거나, D-065 2항의 「1 GiB」를 개정한다. 개정은 설계 판정으로 올린다.

### R-5. RC 증거와 재실행 절차(필수)

- 다음을 하나의 재실행 절차로 묶는다.
  - 후보 SHA
  - 서명 검증 출력
  - VM 사양(메모리 1024 MiB, MemTotal, 스왑 0, vCPU, 커널)
  - 설치 기록
  - 관측기 판정
  - R-3의 표집 원시 자료
  - 정리 결과(QEMU·overlay·키 잔류 0)
- 묶음은 `review/final/d035-vm`의 형식을 따른다.
- `ROLE-JOURNEYS.md` E2E-29 행은 이 기록의 SHA가 RC 후보와 같을 때만 통과로 적는다.

### R-6. CI 회귀(필수)

- `ir6-e2e-roles`의 `TestE2E29`(VM 없음)는 거부 단언을 그대로 지킨다. 이 잡의 결과를 1 GiB 조건의 통과로 표시하지 않는다.
- KVM 잡을 더하려면 판정 3의 「CI로 옮길 때」 조건을 모두 갖추고 따로 보고한다.

## 시험 요건

- 판정 1·2를 지킨 VM 실행 1회 이상에서 다음을 확인한다.
  - OCI HTTPS 200
  - 빌드 거부
  - 커널 OOM 0
  - R-3 표집 기록
- 음성 대조: VM 안에서 시험 프로세스를 띄운 실행을 무효로 표시한다. VM 안 상주 하네스를 감지해 무효로 남기는지 본다.
- 관측기가 SSH 포워드로만 HTTPS를 보낸 실행은 HTTPS 단언을 실패로 낸다.

## 정본 반영

| 문서 | 위치 | 내용 |
|---|---|---|
| 00 | D-065 해석(2026-12-08, E2E-29 구현 질의), 상태 줄, §2 결정 색인 D-065 행, B.3 변경 이력(2026-12-08 행) | VM 안의 구성, 하네스 위치, RC 수용 형태, QR-11과의 관계 |
| 06 | §6.1 E2E-29 행 | VM 안의 구성, 하네스 위치, DinD 불가, VM 네트워크로 HTTPS 관측, OOM 0, RC 수용 형태 |
| 06 | §6.4 bullet | `evaluation` 1 GiB 측정은 E2E-29 VM 실행에서 기록, 하네스가 VM 안에 있던 값은 제외, QR-11 판정에 쓰지 않음 |
| README | 남은 위험 1의 E2E-29 줄, 설계 판정 목록 | 판정 링크와 목록 행 |

### 체크섬

| 정본 파일 | 이전 sha256 | 새 sha256 |
|---|---|---|
| `final/00-decisions.md` | `13efdd5e5066bc3ad984941652daf8f7851a79e4291481dbaa931fcbdac740a0` | `10c17eaa240d488c69d426703c2752c3800987f5638bd3dc9738c401fe9d1b27` |
| `final/06-quality-release.md` | `f335d59c6d66aa6f2db37e23795cc8e87013a90e926d7c1da1ad3ceb5d98262e` | `981c30360ad10c0ffd2f4864355e3f064d75b47b7c07ffef569b9eeb6b032280` |
| `final/README.md` | `da16f59ec814a878ab18799206e161f410516546f042a7095d62240a442f90ef` | `b91c233c4946e010ee57fe98c715e411f0d6328fc7c38153d4a048cc6406faa7` |

이전 값은 [실패 후보 정리 후속 판정](failed-candidate-followups.md)의 새 값과 같다. 구현 쪽 고정 파일(`backend/**/*.sha256`·`*.lock`)은 이 문서들을 고정하지 않는다.

### 동결 해시

`v1-freeze-manifest.md5`는 동결 당시의 기록이므로 고치지 않았다. 이 파일의 md5는 `1f319a8573518570dbf48a055d5369ab` 그대로다.

## 검증

- **표·링크·앵커.** 고친 세 문서와 이 판정문을 검사했다. 표의 열 수가 머리 행과 같은지, 상대 링크의 파일이 있는지, 앵커가 대상 문서의 제목과 맞는지 보았다. 이상은 0건이다.
- **변경 범위.** 판정 직전에 `final/*.md` 전체의 md5를 떠 두었다. 지금과 다른 것은 위 세 파일뿐이다. 청사진은 바꾸지 않았다.
- **코드 대조.** `scripts/dev/e2e29-vm`과 커밋 `bed96fff`·`43d6ce19`는 `git show`로 읽었다. 작업 트리(`ci/speedup`)는 건드리지 않았다.
- **보존.** `design/`·`design-gpt/`·`research/`와 코드는 고치지 않았다. 커밋·push는 하지 않았다.

## 보충(2026-12-08): 이미지 배포의 출하 기본값

### 질의

- `feat/e2e29-vm` `a0166eae`(`scripts/dev/e2e29-install-guest`)가 1 GiB VM에 `deploy/roles` 절차로 `evaluation` 단일 호스트를 설치했다. 네 역할이 active이고, 번들 PostgreSQL 18.7은 기본 설정이다.
- 그런데 OCI 배포에 필요한 설정 셋은 `deploy/systemd/README.md`에 글로만 있다. 공급 접수 소켓, OCI 신뢰 키 파일, 에지 중계 소켓(`/run/codename/edge`)이다. 출하 drop-in·tmpfiles에는 없다.
- `worker`의 `ReleaseRollouts`(`internal/cp/bootstrap/product.go:44`, JSON 기본 `false`)는 어떤 문서에도 없다.
- 이것들을 VM 안에서만 더하면 R-1의 「VM 안에서만 바꾼 설정」에 해당한다.

### 판정

**출하 기본값으로 올린다.** 근거는 다음과 같다.

- D-065 4항: 알파 배포는 외부 레지스트리와 외부 CI 경로로 충족한다.
- D-065 2항, D-008 5항: `evaluation`은 이미지 배포 전용이다.

그러면 외부 CI 공급 → digest 배포 → 외부 HTTPS가 `evaluation`이 제공하는 제품 기능의 전부다. 이 경로를 여는 배선과 스위치가 없으면, 출하한 그대로 설치한 제품은 배포를 할 수 없다. 출하 tmpfiles에 소켓 디렉터리를 넣는 방식은 이미 선례가 있다(00 B.13.10 X3, 백업 probe 소켓).

나누는 기준은 다음과 같다.

| 구분 | 무엇 | 어디에 |
|---|---|---|
| 출하 기본값 | 소켓 디렉터리·그룹·모드·경로, 키 파일 경로, 기능 스위치 | `deploy/roles`의 sysusers·tmpfiles·서비스 drop-in, 코드 기본값 |
| 설치별 입력 | 역할 UID(sysusers가 할당한 값), 신뢰 키 내용(조직·레지스트리·세대·공개 키), 자격·인증서 | 문서화한 설치·운영 절차가 쓰는 역할 환경 파일·역할 JSON·키 파일 |

문서화한 절차로 설치별 입력을 넣는 것은 R-1의 「VM 안에서만 바꾼 설정」이 아니다. 출하 파일에 없는 경로·그룹·스위치를 VM 안에서 만드는 것이 거기에 해당한다.

### 값

| 항목 | 출하 기본값 | 설치별 입력 |
|---|---|---|
| 공급 접수 소켓 | (보충 2로 정정) sysusers `g codename-supply-intake`, `m codename-worker codename-supply-intake`. tmpfiles `d /run/codename/supply-intake 2750 codename-api codename-supply-intake -`. 소켓 `/run/codename/supply-intake/api.sock`(`api`가 열고 `worker`가 접속). `api` drop-in의 `ReadWritePaths`에 디렉터리를 더하고 `CODENAME_SUPPLY_INTAKE=1`, `CODENAME_GITHUB_INTAKE_SOCKET=/run/codename/supply-intake/api.sock`을 둔다 | `api` 환경 파일의 `CODENAME_GITHUB_WORKER_UID`, `worker` 역할 JSON의 `SupplyIntake`(`Path`는 위 경로, `PeerUID`는 `api` UID). GitHub 접수를 같이 쓰면 `GitHub.Intake`도 같은 경로·UID(`deploy/systemd/README.md` 61행 규칙) |
| 에지 중계 소켓 | (보충 2로 정정) sysusers `g codename-edge-relay`, `m codename-worker codename-edge-relay`. tmpfiles `d /run/codename/edge 2750 codename-gateway codename-edge-relay -`. 소켓 `/run/codename/edge/work.sock`(`gateway`가 열고 `worker`가 접속). `gateway` drop-in을 새로 두고 `ReadWritePaths`에 디렉터리를 더한다. `worker` drop-in에는 `CODENAME_EDGE_WORK_SOCKET=/run/codename/edge/work.sock`만 둔다 | `worker` 환경의 `CODENAME_EDGE_WORK_GATEWAY_UID`, `gateway` 역할 JSON의 `EdgeRelay`(`Path`는 위 경로, `PeerUID`는 `worker` UID) |
| OCI 신뢰 키 파일 | `api`·`worker` drop-in에 `CODENAME_OCI_TRUST_KEYS_FILE=/etc/codename/<role>/oci-trust-keys.json`(역할별 파일, D-019 보강 A28) | 설치 절차가 두 파일을 역할 소유 `0600`의 `[]`로 만든다. 운영자는 레지스트리를 등록한 뒤 두 파일에 같은 키(`Organization`·`Registry`·`Generation`·`PublicKey`)를 넣고 두 역할을 다시 시작한다 |
| `worker` 릴리스 롤아웃 | 켜짐. 역할 JSON에 `ReleaseRollouts`가 없어도 켜진다 | 없음 |

- **권한.** 두 소켓은 기존 IPC와 같다. 소켓 `0660`, 상위 setgid 디렉터리가 그룹을 물려준다. 서버·클라이언트는 상대 UID를 확인한다(`deploy/roles/README.md`). 접속하는 쪽(`api`, `gateway`)은 그 디렉터리를 `ReadWritePaths`에 넣지 않는다. `registry-inspection` 소켓과 같은 방식이다.
- **신뢰 키 파일의 상태.** 파일이 `[]`이거나 없으면 신뢰 키가 없는 것이다. 그때 외부 OCI 확정은 닫힘 실패한다. 서비스 기동은 실패하지 않는다.
- **`ReleaseRollouts`.** 제품 `worker`의 기본 기능이다. 끄는 값(`false`)은 시험·개발 구성에서만 쓰고, 지원 밖으로 표시한다.
- **에지 터널.** `CODENAME_TUNNEL_CONNECTOR_EDGE_FILE`과 Cloudflare 자격은 opt-in 기능이라 출하 기본값이 아니다. 이 보충은 직접 에지(외부 HTTPS)의 중계 소켓만 다룬다.
- **QR-11.** 기본으로 켜진 릴리스 롤아웃의 주기 작업은 QR-11의 「기본으로 켜지는 제품 내부 주기 작업」(D-010 해석)에 든다. 다음 IR-2 D 측정은 이 기본값으로 잰다.

### 구현 요건(R-1 보충)

- **R-1a.** `deploy/roles/codename.conf`·`codename-tmpfiles.conf`, `codename-server@api.service.d/sockets.conf`, `codename-server@worker.service.d/sockets.conf`에 위 표의 출하 기본값을 넣는다. `deploy/roles/README.md`의 역할 표와 `deploy/systemd/README.md`의 「외부 CI의 OCI digest 배포」·「Docker 에지 터널」 절을 출하 경로와 맞춘다.
- **R-1b.** `productConfig.ReleaseRollouts`를 `*bool`로 바꾸고, `nil`을 켜짐으로 본다. 기존 `true`는 그대로 받는다. `false`면 기동 로그에 「release rollouts disabled (unsupported)」를 남긴다.
- **R-1c.** `CODENAME_OCI_TRUST_KEYS_FILE`이 가리키는 파일이 `[]`이거나 없어도 `api`·`worker`는 기동한다. 그때 외부 OCI 확정은 닫힘 실패하고 기존 오류 코드를 쓴다. 파일이 있는데 권한이 `0600`·역할 소유가 아니면 지금처럼 거부한다.
- **R-1d.** `scripts/dev/e2e29-install-guest`는 출하 파일과 문서화한 설치별 입력만 쓴다. 다음은 그 실행을 무효로 표시한다.
  - VM 안에서 출하 파일에 없는 경로·그룹·환경·스위치를 만드는 것
  - 역할 JSON에 `ReleaseRollouts: true`를 넣는 것(기본값이 켜짐이므로 불필요)
  - 설치 기록에는 넣은 설치별 입력의 종류를 적는다. 값은 적지 않는다.
- **R-1e.** 출하 기본값이 들어간 커밋이 RC 후보에 포함되어야 R-5의 기록이 RC 증거가 된다.

### 정본 반영(보충)

| 문서 | 위치 | 내용 |
|---|---|---|
| 00 | D-065 해석(2026-12-08, E2E-29)의 「출하 기본값(보충)」 항목, 상태 줄, B.3 변경 이력(2026-12-08 행) | 출하 기본값과 설치별 입력의 경계, 두 소켓·키 파일 경로·`ReleaseRollouts` 기본 켜짐 |
| 12 | §10.1 `/run/codename/*.sock` 행 | 디렉터리·그룹·모드·경로는 출하 sysusers·tmpfiles·drop-in이 만들고 설치 절차는 상대 UID만 씀 |
| README | 설계 판정 목록의 E2E-29 행 | 보충 요지 |

| 정본 파일 | 이전 sha256 | 새 sha256 |
|---|---|---|
| `final/00-decisions.md` | `d83b80c791d2f382b3393c91a0b883acbb4bdad192c679e7399267ff99339f02` | `08ec8206227eff2cc88dcab66de3b13714925e8f63129fbdb97de4379667f9c4` |
| `final/12-impl-blueprint.md` | `de4273a6f72574024526b3370498dd44e5e682bd530123deda493ec090fc9c15` | `9228f7fd0c2b47fd69e8a09688b9219c72f5996647d29871446498c3f4bb26cc` |
| `final/README.md` | `90aa146b89c9f18b3b42fc50ba259631295282ea027149d5e84402f3245c3e4b` | `582ea98e6b54e8384fcfdf8941f93e6199f2140a6f996194d9d8cf10ccb63fa6` |

- 이전 값은 [N3 판정 보충](n3-secret-delivery-held.md#보충2026-12-08-영수증-없는-세션-결속-전달의-확정-근거)의 새 값이다.
- 차이 기록은 `e2e29-vm.supplement.diff`다.
- 청사진(`final/blueprint/`)·OpenAPI·DDL은 바꾸지 않았다.
- 동결 해시 `v1-freeze-manifest.md5`의 md5는 `1f319a8573518570dbf48a055d5369ab` 그대로다.
- 이 보충의 링크·앵커·표 이상은 0건이다.

## 보충 2(2026-12-08): 소켓 방향 정정

**질의.** 보충의 값 표는 두 소켓 모두 「`worker`가 열고 `api`·`gateway`가 접속」으로 적었다. 그대로 출하하면 `api`·`gateway`가 소켓을 만들지 못해 기동하지 못한다.

**코드 사실.**

| 소켓 | 여는 쪽 | 접속하는 쪽 |
|---|---|---|
| 공급 접수 | `api`: `cpipc.StartSupplyIntake`(`internal/cp/bootstrap/releases.go`). 위치는 `CODENAME_GITHUB_INTAKE_SOCKET`, 상대는 `CODENAME_GITHUB_WORKER_UID`(`api.go:230`·`:238`) | `worker`: `cpipc.NewGitHubIntakeClient`(`github_poll.go:27`). 역할 JSON `SupplyIntake`(`PeerUID`는 `api`) |
| 에지 중계 | `gateway`: `cpipc.StartEdgeWorkRelay`(`gateway.go`). 역할 JSON `EdgeRelay`(`PeerUID`는 `worker`) | `worker`: `cpipc.NewEdgeWorkClient`(`worker.go:166`). 위치는 `CODENAME_EDGE_WORK_SOCKET`, 상대는 `CODENAME_EDGE_WORK_GATEWAY_UID`(`route_roles.go:80`) |

기존 E2E 픽스처도 같은 방향이다.

**판정: (가)를 택한다.** IPC 서버와 클라이언트를 뒤집는 (나)는 택하지 않는다. 코드와 시험의 범위가 크고, 바꿔서 얻는 보안 이득이 없다. 피어 UID 검사는 양쪽에 다 있다.

- **방향.** 디렉터리는 소켓을 여는 역할이 소유한다. 접속하는 역할은 그룹으로 들어간다. 로그 수신 소켓(`log-intake`, `worker`가 열고 `gateway`가 그룹)과 같은 틀이다.
- **공급 접수.**
  - sysusers: `g codename-supply-intake`, `m codename-worker codename-supply-intake`
  - tmpfiles: `d /run/codename/supply-intake 2750 codename-api codename-supply-intake -`
  - 소켓: `/run/codename/supply-intake/api.sock`
  - `api` drop-in: `ReadWritePaths`에 디렉터리. `CODENAME_SUPPLY_INTAKE=1`과 `CODENAME_GITHUB_INTAKE_SOCKET=/run/codename/supply-intake/api.sock`
  - 설치별 입력: `api`의 `CODENAME_GITHUB_WORKER_UID`, `worker` 역할 JSON `SupplyIntake`(`Path`는 위 경로, `PeerUID`는 `api` UID)
- **에지 중계.**
  - sysusers: `g codename-edge-relay`, `m codename-worker codename-edge-relay`
  - tmpfiles: `d /run/codename/edge 2750 codename-gateway codename-edge-relay -`
  - 소켓: `/run/codename/edge/work.sock`
  - `gateway` drop-in을 새로 둔다. `ReadWritePaths`에 디렉터리를 더한다.
  - `worker` drop-in에는 `CODENAME_EDGE_WORK_SOCKET=/run/codename/edge/work.sock`만 둔다.
  - 설치별 입력: `worker`의 `CODENAME_EDGE_WORK_GATEWAY_UID`, `gateway` 역할 JSON `EdgeRelay`(`Path`는 위 경로, `PeerUID`는 `worker` UID)
- **환경 변수 위치.** 각 역할이 자기 코드가 읽는 변수만 갖는다. 접속하는 `worker`는 위치와 상대 UID를 갖고, 여는 역할은 자기 위치와 상대 UID를 갖는다. 접속하는 쪽 drop-in에는 `ReadWritePaths`를 두지 않는다. 디렉터리를 통과하는 권한(그룹 `r-x`)과 소켓 파일의 그룹 쓰기 권한이면 충분하다.
- **소켓 파일 권한.** 여는 역할은 소켓 파일을 그룹 쓰기 가능(`0660`)하게 만든다. setgid 디렉터리라 그룹은 위 그룹이 된다. 지금 `cpipc`가 다른 모드를 쓰면 이 두 소켓에서 맞춘다.
- **보충의 다른 값은 그대로다.** OCI 신뢰 키 경로, `ReleaseRollouts`의 기본 켜짐, 설치 입력의 범위는 바뀌지 않는다. 보충 값 표의 두 행은 이 절에 맞춰 고쳤다.

**시험.**
- 출하 sysusers·tmpfiles·drop-in만으로 `api`·`gateway`·`worker`가 기동해야 한다.
- `worker`가 두 소켓에 접속해야 한다.
- 그룹 밖 UID의 접속은 거부돼야 한다. 거부는 피어 UID 검사로도 일어나야 한다.

### 정본 반영(보충 2)

| 파일 | 위치 | 내용 |
|---|---|---|
| `final/00-decisions.md` | D-065 해석 「출하 기본값(보충)」 | 디렉터리는 여는 역할 소유, `worker`는 그룹 |
| `final/00-decisions.md` | B.3 2026-12-08 E2E-29 보충 행, 새 정정 행 | 소유·그룹 값 정정 |
| `final/12-impl-blueprint.md` | §10.1 `/run/codename/*.sock` 행 | 같은 요지 |

변경 차이는 `e2e29-vm.supplement2.diff`다.

| 정본 파일 | 이전 sha256 | 새 sha256 |
|---|---|---|
| `final/00-decisions.md` | `f7b4eba45f3215659d2fad30903eb89ed55a5c2a0982b8cf8e0dea8675fa7af0` | `2d85fa556a217507073dcbfbddbd1e4b7aaebfa91977a515cd8421ac988484e5` |
| `final/12-impl-blueprint.md` | `3bc2911ec3f01599882a040b9e6a000663f6566188af05bea56865201777ac81` | `b5d190be8903ec0f2f38885f4e22ff6b04e42bfabde051e27bd7f8761b4e5b86` |

이전 값은 N9 보충의 새 값과 같다. 동결 md5 `1f319a8573518570dbf48a055d5369ab`는 그대로다.
