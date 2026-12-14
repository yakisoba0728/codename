# D-058 root 정족수 1의 구현 요청

입력은 2026-12-07 사용자 결정이다(`PROGRESS.md` 「사용자 결정 4건」, 20:02 KST). 사용자는 YubiKey 2개를 이미 갖고 있다. 키 하나로도 서명할 수 있게 root 정족수를 1로 두고, 나머지 하나는 예비로 둔다. 이 결정은 D-058 보강(2026-12-03, QA13-008)의 임시결정 「하드웨어 키 3개·root 정족수 2」를 대체한다.

구현 줄 번호는 공개 `main` `62f6d404`(`62f6d404e29d90441cbea474f18dfe874d6afec8`) 기준이다. `git show`로 읽기만 했고, 코드와 시험은 돌리지 않았다. `backend/`는 고치지 않았다.

## 결론

1. **정본은 개정한다.** D-058에 개정(2026-12-07, 사용자 결정)을 더했다. 새 결정 번호는 없다. OpenAPI·와이어·DDL·등록부·오류 원장·청사진 파일은 바꾸지 않는다. 반영한 곳은 [정본 반영](#정본-반영)에 있다.
2. **구현은 바꿔야 한다.** 지금 구현은 「3개 중 2개」를 강제한다. 사용자가 정한 키 배치로 만든 root는 서명이 유효해도 `ErrPolicy`로 거부된다. 구현 요건은 [R-1~R-5](#구현-요건)다.
3. **클라이언트 정책 하한은 「root 키 2개 이상, 정족수 1 이상이면서 키 수보다 작음」이다.** 「예비 하나」를 정책으로 옮긴 것이다. [판정 1](#판정-1-클라이언트-정책-하한)
4. **「서명된 회전이 정족수를 낮추면 거부」는 고정 하한으로 읽는다.** 이전 세대와 비교하지 않는다. 정족수 1에서는 0으로 내리는 회전과 예비를 없애는 회전이 거부 대상이다. [판정 2](#판정-2-정족수를-낮추는-회전)
5. **키 하나의 침해는 수동 재설치로만 회복한다.** 사용자가 이 위험을 받아들였다. 잃은 경우(침해 의심 없음)에만 남은 키로 root를 회전한다. [판정 3](#판정-3-분실과-침해)

## 현상

### 정본

- D-058 6항: TUF root·targets 키는 오프라인 하드웨어 키 2개, 1개는 따로 보관.
- D-058 보강(2026-12-03, QA13-008): 키 3개, root 정족수 2(임시결정). 「사용자가 2개를 고르면 root 정족수는 1(예비 키)로 두고, 키 하나를 빼앗기면 수동 재설치로 대응한다」는 대안을 함께 적었다.
- TUF 클라이언트는 새 root를 받을 때 이전 root의 정족수와 새 root의 정족수를 모두 확인한다([TUF 사양](https://theupdateframework.io/specification/), D-058 보강이 2026-12-03에 확인).

### 구현(`62f6d404`)

| 번호 | 내용 | 근거 |
|---|---|---|
| I1 | 정책 상수 `minRootThreshold = 2`, `minRootKeys = 3`. 주석은 「root metadata is signed by two of three offline devices. A rotation that lowers this policy is a separate operator procedure (reinstallation).」 | `internal/platform/update/store.go:107-112` |
| I2 | `separateRoles`가 역할마다 `1 ≤ 정족수 ≤ 키 수`를 확인하고, 키 재료가 역할 사이에 겹치지 않게 한다. 마지막에 root 역할의 정족수가 `minRootThreshold`보다 작거나 키가 `minRootKeys`보다 적으면 `ErrPolicy`다. 비교 대상은 고정 상수이고 이전 세대가 아니다. | `store.go:114-134` |
| I3 | `TestUPF09RootPolicy`의 주석은 「D-058: root quorum is 2 of 3. A validly signed rotation must not lower it.」이다. 거부 사례는 `one-key-threshold-one`, `three-keys-threshold-one`, `two-keys-threshold-two`, `timestamp-threshold-zero`, `targets-threshold-above-keys`다. | `internal/platform/update/rehearsal_test.go:272-298` |
| I4 | `TestUPF09RootRotationQuorums`의 고정 픽스처는 root 키 3개·정족수 2다. `lost-key`(남은 두 키가 서명)만 받고, `old-quorum-only`·`new-quorum-only`·`one-signature`·`removed-targets-key`·`keyless-only`는 거부를 단언한다. `test/e2e/run.py:375`의 `upgrade-rehearsal` 묶음이 이 시험 이름을 쓴다. | `internal/platform/update/repository_test.go:88-106`·`:181-226` |
| I5 | 다른 UP-F-09 시험(`TestUPF09RootChain`, `TestUPF09KeyReuse`, `TestUPF09KeyRecoveryReleasesFloor` 등)도 `rootSpec`에 `metadata.ROOT: 2`를 넣고 `f.root[:2]` 또는 `f.root[1], f.root[2]`로 서명한다. | `rehearsal_test.go:236-270`·`:300-341`·`:402-441` |
| I6 | `TestUPF09KeyRecoveryReleasesFloor`는 targets 장치 0을 빼앗긴 뒤 남은 장치로 root를 회전해 오염된 하한을 푸는 시나리오다. | `rehearsal_test.go:402-441` |

## 판정 1. 클라이언트 정책 하한

root 역할의 하한은 아래 셋이다.

- root 키는 2개 이상
- 정족수는 1 이상
- 정족수는 root 키 수보다 작음

마지막 조건이 「나머지 하나는 예비」다. 정족수가 키 수와 같으면 키 하나를 잃는 순간 이전 root의 정족수를 채울 수 없어 root를 더 바꾸지 못한다. 그러면 분실도 수동 재설치로만 회복하게 된다. 사용자가 받아들인 것은 「침해 때 수동 재설치」이지 「분실 때 수동 재설치」가 아니다. 그래서 2-of-2는 거부한다. 3-of-3도 같은 이유로 거부한다. 나중에 2-of-3로 올리는 것은 하한을 만족하므로 받는다.

targets·snapshot·timestamp의 기존 조건(1 ≤ 정족수 ≤ 키 수, 역할 사이 키 재료 중복 금지)은 그대로다. targets는 역할별 키 쌍을 두 장치에 두고 정족수 1이다. root 키와 targets 키는 같은 장치에 있어도 키 재료가 다르므로 `separateRoles`를 통과한다.

## 판정 2. 정족수를 낮추는 회전

I1의 주석과 I3의 시험 이름은 「서명이 유효해도 정족수를 낮추는 회전은 거부한다」는 규칙을 적었다. 구현은 이 규칙을 고정 하한(I2)으로 집행한다. 이 해석을 유지한다.

- **고정 하한으로 비교한다.** 이전 세대의 정족수와 비교하지 않는다. 이전 세대와 비교하면, 한 번 2-of-3로 올린 뒤 키를 잃은 운영자가 1-of-2로 돌아올 길이 없어진다. 반대로 공격자가 키 하나로 하한 안의 root(예: 1-of-2)를 만들 수 있는 것은 정족수 1의 본질적 위험이고, 비교 방식으로 막을 수 없다([판정 3](#판정-3-분실과-침해)).
- **정족수 1에서 거부하는 회전**: 정족수 0, root 키 1개(예비 없음), 정족수가 키 수 이상(2-of-2 등). 서명이 이전·새 root의 정족수를 모두 채워도 `ErrPolicy`다. 저장된 root 세대는 바뀌지 않는다.
- **나중에 정족수를 올릴 때**: 정본에서 정족수를 올리면 같은 릴리스에서 하한 상수도 올린다. 그러면 올린 뒤의 클라이언트는 다시 낮추는 회전을 거부한다. 지금은 올릴 계획이 없다.

## 판정 3. 분실과 침해

- **키 하나를 잃음(침해 의심 없음).** 잃은 키는 남의 손에 없으므로 서두를 필요가 없다. 새 장치를 마련한 뒤 남은 키 하나로 새 root를 서명한다. 이전 root의 정족수 1과 새 root의 정족수 1을 같은 서명이 함께 채운다. 새 root에서 잃은 장치의 root·targets 키를 빼고 새 장치의 키를 넣는다. 새 장치 구매는 그때 사용자가 승인한다. 새 장치가 오기 전에는 root를 바꾸지 않고 남은 키로 릴리스한다. 하한(키 2개 이상) 때문에 키 1개짜리 root로는 회전할 수 없다.
- **키 하나를 빼앗김(도난, PIN 노출 의심).** 공격자도 혼자 root를 서명할 수 있다. 정당한 소유자가 먼저 root를 회전해도 공격자가 그 뒤 세대를 만들 수 있으므로 자동 회복 경로가 없다. 서명 공지를 내고 수동 재설치로 넘어간다. 설치 스크립트는 남은 키와 새 장치로 만든 새 root의 지문을 담고, 사용자는 SHA-256을 확인한다. 빼앗긴 키로 서명한 root·targets를 이미 받은 설치도 같은 절차로 회복한다. 11 R-033의 잔여 위험이고, 사용자가 받아들였다.
- **둘 다 잃거나 빼앗김.** 같은 수동 재설치다.
- **I6의 위치.** 장치를 빼앗긴 경우 그 장치의 root 키도 공격자 손에 있으므로, I6의 회전은 정족수 1에서 침해 회복이 아니다. 시험 자체는 「새 root가 targets 키를 빼면 그 키로 서명한 하한이 풀린다」는 클라이언트 동작을 검증하므로 유지한다. 시험 이름과 주석은 분실 회복으로 고친다(R-4).

## 구현 요건

### R-1. 정책 상수와 주석(필수)

`internal/platform/update/store.go`의 상수를 `minRootThreshold = 1`, `minRootKeys = 2`로 바꾼다. 주석은 「D-058 (2026-12-07 사용자 결정): root는 오프라인 장치 2개, 정족수 1, 하나는 예비. 하한을 벗어난 회전은 서명이 유효해도 거부한다. 키 하나의 침해는 수동 재설치로 회복한다」는 뜻으로 고친다.

### R-2. 예비 조건(필수)

`separateRoles`의 root 검사에 `role.Threshold >= len(role.KeyIDs)`이면 `ErrPolicy`를 더한다. 키 수는 서로 다른 키 재료의 수여야 한다. 지금 `separateRoles`는 모든 역할의 키 재료를 한 집합으로 모아 같은 역할 안의 중복도 거부하므로, 키 ID 수가 곧 재료 수다. 이 성질에 기대는 것이므로 같은 키 재료의 두 인코딩(예: 대문자 16진)으로 「키 2개」를 꾸민 root의 거부를 회귀 시험으로 둔다(R-4 `duplicate-root-key-encoding`).

### R-3. 시험 픽스처(필수)

- `repository_test.go`의 `newFixture`는 root 키 2개와 targets 키 2개를 만들고, `rootDoc`의 root 정족수는 1이다. 첫 root는 키 하나로 서명한다.
- `rehearsal_test.go`의 `rootSpec`에 넣는 `metadata.ROOT: 2`는 정책 하한 사례가 아닌 곳에서 1로 바꾸고, 서명자도 키 하나로 줄인다. `TestUPF09RootChain`의 세 하위 시험은 같은 단언(빠진 세대·번호 불일치·직전 세대 정족수 미달의 거부)을 유지한다.
- 시험 함수 이름은 바꾸지 않는다. `test/e2e/run.py`의 `upgrade-rehearsal` 묶음이 이름으로 고른다.

### R-4. 시나리오(필수)

`TestUPF09RootPolicy`(주석은 「D-058: root는 키 2개 이상, 정족수 1 이상·키 수 미만」):

| 사례 | 새 root | 기대 |
|---|---|---|
| `one-key-threshold-one` | 키 1개, 정족수 1 | `ErrPolicy`(예비 없음) |
| `two-keys-threshold-two` | 키 2개, 정족수 2 | `ErrPolicy`(정족수 = 키 수) |
| `two-keys-threshold-zero` | 키 2개, root 정족수 0 | `*metadata.ErrValue`(go-tuf 서명 확인 단계에서 거부) · 저장 세대 1 유지 |
| `timestamp-threshold-zero` | 키 2개, root 1, timestamp 0 | `ErrPolicy` |
| `targets-threshold-above-keys` | 키 2개, root 1, targets 3 | `ErrPolicy` |
| `duplicate-root-key-encoding` | 같은 키 재료의 두 인코딩, 정족수 1 | `ErrPolicy`(R-2) |
| `two-keys-threshold-one` | 키 2개, 정족수 1 | 받음(양성 대조) |
| `three-keys-threshold-two` | 키 3개, 정족수 2 | 받음(하한 위의 회전) |

모든 거부 사례에서 저장된 root 세대는 1로 남는다. `two-keys-threshold-zero`만 정책 검사 전에 go-tuf v2.6.0이 새 root의 서명을 확인하면서 정족수 0을 거부하므로(`metadata.go:429`) 오류 종류가 다르다. 보안 결과(회전 거부, 세대 1 유지)는 같다([구현 반영](#구현-반영)). 서명은 이전 root와 새 root의 정족수를 모두 채운다. 그래야 거부 원인이 정책 하한임을 가린다.

`TestUPF09RootRotationQuorums`(이전 root {A, B}, 새 root {B, C}, 정족수 1. C가 새 장치):

| 사례 | 서명 | 기대 |
|---|---|---|
| `lost-key` | B | 받음. targets 내려받기와 회전 저장까지 확인(지금 단언 유지) |
| `old-quorum-only` | A(새 root에서 빠진 키) | `ErrUnsignedMetadata`(새 root 정족수 미달) |
| `new-quorum-only` | C | `ErrUnsignedMetadata`(이전 root 정족수 미달) |
| `removed-targets-key` | B, targets는 빠진 targets 키 | `ErrUnsignedMetadata` |
| `keyless-only` | B, targets 서명 없음 | `ErrUnsignedMetadata` |

지금의 `one-signature`(정족수 2에서 서명 하나)는 정족수 1에서 `lost-key`와 같아진다. 거부 사례로 두지 않는다. 지우거나 `old-quorum-only`로 합친다.

`TestUPF09KeyRecoveryReleasesFloor`는 주석을 「키 분실 뒤 회전」으로 고친다. 단언은 유지한다([판정 3](#판정-3-분실과-침해)).

### R-5. 침해 위험의 기록(권장)

정족수 1에서 빼앗긴 키 하나로 서명한 하한 안의 root를 클라이언트가 받는다는 사실을 시험 하나로 남긴다. 예: 이전 root {A, B}에서 A만으로 서명한 {A, X} root를 받는다. 이 시험은 결함 검출이 아니라 받아들인 위험의 기록이다. 주석에 「회복은 수동 재설치(D-058 개정 2026-12-07)」를 적는다.

### 바꾸지 않는 것

OpenAPI, Agent v1 proto, DDL, 등록부, 오류 원장, 설치 설정 `upgrade.json`의 형식. keyless 신원 규칙과 targets·snapshot·timestamp 정책. 공개 서명 전까지 로컬 후보 서명을 쓰는 운영.

## 시험 요건

- 단위: `go test ./internal/platform/update/...`가 R-4의 표를 모두 통과한다. 수정 전 트리에서는 `two-keys-threshold-one`과 `lost-key`(서명 하나)가 실패해야 한다.
- 묶음: RC의 `upgrade-rehearsal`이 같은 시험 이름으로 통과한다.
- 정본 대조: 06 UP-F-09 행과 같은 세 리허설(남은 키 하나가 서명한 새 root 수신, 어느 세대의 정족수도 못 채운 root 거부, 뺀 키로만 서명한 targets 거부)이 있어야 한다.

## 정본 반영

새 결정 번호는 없다. OpenAPI·와이어·DDL·등록부·오류 원장·청사진 파일은 바꾸지 않았다. 차이 기록은 `d058-root-quorum.diff`다. 같은 날의 다른 사용자 결정 세 건(제품명 #1 보류, #19 알파 전까지 보류, 알파 영구 손실 재배치의 현행 유지 확정)도 같은 반영에 들어 있다.

| 문서 | 위치 | 내용 |
|---|---|---|
| 00 | 머리말 상태, 요약표 #1·#18·#19, §2 색인 D-058 행, D-058 개정(2026-12-07)·상태 줄, D-012 해석의 「알파의 영구 손실」, B.3 변경 이력(2026-12-07 행) | 키 2개·정족수 1·예비 하나·구매 없음, 클라이언트 하한, 분실·침해 절차. 제품명·D-045 보류. #19 알파 전까지 보류. 영구 손실 현행 유지 확정 |
| 02 | §10.2 호스트 업그레이드와 에이전트 카나리의 TUF 키 문단 | 키 2개·정족수 1·예비, 침해는 수동 재설치 |
| 03 | §9.4 제품 릴리스와 업데이트의 세 bullet, 「설계 QA 4차 반영 위치」 표 10행 | 같은 요지와 클라이언트 하한, UP-F-09 리허설 |
| 06 | M2 행, UP-F-09 행 | 키 2개 등록, 정책 하한 거부, 남은 키 하나의 회전 |
| 08 | §4.2 확정 당일 확보 순서의 두 문단 | 사용자 보유 2개, 구매 없음 |
| 09 | ADD-Q58 행, M2 문단, W1 승인 18행, D-058 대조 18행 | 같은 요지 |
| 10 | W1 공개 개발 착수 체크리스트 | 키 두 개, 정족수 하나 |
| 11 | R-033 행, 공개 전환 체크리스트 | 잔여 위험(키 하나 침해 = 서명 체계 탈취)과 수동 재설치 |
| 12 | §8.3의 에이전트 TUF 검증 문단, IR-6 D 행 | 키 배치와 클라이언트 하한, 이 구현 요청 |
| README | 요약표 #1·#18·#19, 공개 서명 전 필요한 결정, 미실행 항목, 알려진 제약, 남은 위험 4, 설계 판정 목록 | 네 가지 사용자 결정과 이 판정의 행 |

00 부록의 QA 반영 기록(B.6.12 112행, B.9 대조표의 「3개」 문구, QA13-008 판정 행)은 당시 수정의 이력이므로 고치지 않았다. 지금 기준은 D-058 개정이다.

### 체크섬

| 정본 파일 | 이전 sha256 | 새 sha256 |
|---|---|---|
| `final/00-decisions.md` | `08420b27864bbe0d12397e888b7e19d0e532ab2ae779f3f615962fe0ccdebcc9` | `4934b9911dcd00a5935c870df60fd52b9d8bbc0a9ef91ae4f8cc5eeb62b572d8` |
| `final/02-architecture.md` | `6a09068c70383a9af9a5ee2ccc7642c6fe8a9a8bce149c3f90ee57694c679736` | `5cab655c7696cef084ef32e7a33a56bb97835633b28d6c4d7606646ac92e915a` |
| `final/03-security.md` | `07e5656bd437bf871c600c73455a0349ec2a399e5c804947c9646752917e4538` | `e222406427bfd983148c51ffc60402f449c8122b37069f1621962223b8b9b8d4` |
| `final/06-quality-release.md` | `8b8615f9a9fed4ea815451ff93def831a7e7cc58f7c97910d5eb450b87d3ce2c` | `c5eee32d2ff71ba775b6e46605b9c0af275264ed059f30ee1563bffd817b4325` |
| `final/08-naming.md` | `82eb019e9a264ed482d9bb62d10681be66f4a09d329e787442dc9a5e2eca19d0` | `63f2f73cc95557dab3305dfb1d6d5c73afde47294654bb776ab25bd63d84d808` |
| `final/09-mvp-plan.md` | `6d37306e0993ae7516a8100796bd78513fa537cec6bb937a6e8dce27bf3853af` | `76bbe3c2ac7c82d847f296c34ec6c8d8622e50b5000ffc3841c42cf4fa62c783` |
| `final/10-launch-community.md` | `218f3cf558c06acadfc0d010e953c1f38a9acbdb1d2c1eed5c7b637e2fb76168` | `a481373e18f02c9ca7350521a6d1c0a424bfb378d91a6ca784314c030475f37b` |
| `final/11-risk-legal.md` | `f3a8a8263d214abf386919a7a611e250abf649f365de353e062ad3aa74f19e9c` | `3b879225a59928e2ab626f7fc4c9ebcaa4cf9644dfdab3197c374f329a63d72a` |
| `final/12-impl-blueprint.md` | `44d82a337e808cbe6fc2c7d6c41f7f1e5c5ffb2273eabc10cf636e54a39224f1` | `c66fcf45f17e2bacc5ce88c0983f8d8901b31f0985f6be261cd0fe9718d25b05` |
| `final/README.md` | `6aaaaf7f54f88d229928b4c5c802f3c8b1ba6c60b4ca236d2c34a441aef91da6` | `e2bef6c1f09db561c75a032721edb0a591a362b8fecfacc39fe7bdf8b91c212d` |
| `review/rulings/e2e05-manual-relocation.md` | `46f68758340f42e9c99779a6a7809de95b4c64e4c73d748d4b414a3d8d672c3e` | `059c98fa2adc5b32353426b0b089ccaffd02f15e392bd646080ec1307a3d8bb7` |

이전 값 가운데 00·02·06은 [수동 재배치 판정](e2e05-manual-relocation.md#체크섬)의 새 값과 같다. 12는 [실패 후보 정리 판정](e2e09-failed-candidate-retire.md#체크섬)의 새 값과 같다. README의 이전 값은 2026-12-07 최종 상태 문서 갱신(`62f6d404` 기준) 뒤의 값이다. 구현 쪽 고정 파일(`backend/**/*.sha256`·`*.lock`)은 이 문서들을 고정하지 않는다.

### 동결 해시

README 정책(「동결 당시의 해시는 별도 보존한다」)에 따라 `v1-freeze-manifest.md5`는 고치지 않았다. 파일의 md5는 `1f319a8573518570dbf48a055d5369ab` 그대로다. 이번 반영으로 `08-naming.md`와 `09-mvp-plan.md`가 처음으로 동결 당시 md5와 달라졌다. 하드웨어 키 문구를 고쳤기 때문이다. 나머지 여덟 파일은 앞선 판정들로 이미 동결 당시 값과 달랐다. 동결 목록에서 지금 값과 다른 항목은 반영 전 26개, 반영 뒤 28개다.

## 검증

- **표·링크·앵커.** 고친 열 문서, 이 판정문, E2E-05 판정문을 검사했다. 표의 열 수가 머리 행과 같은지, 상대 링크의 파일이 있는지, 앵커가 대상 문서의 제목과 맞는지 보았다. 이상은 0건이다. 검사기는 일부러 깨뜨린 표본(없는 파일, 없는 앵커, 표 열 수 불일치)에서 세 건을 모두 잡은 것과 같다.
- **남은 언급.** `grep -n -E "정족수|하드웨어 (보안 )?키|quorum"`과 `(키|장치) ?(3|세) ?개|3개 중|정족수 ?(는 )?(2|둘)`로 `final/`을 다시 훑었다. 남은 「3개」·「정족수 2」는 셋뿐이다. ① 00 D-058 보강(2026-12-03)의 본문(머리에 「아래 개정으로 대체」를 적음), ② 대체 사실을 적은 문장(00 #18·개정·B.3, README의 구현 요청 안내), ③ 00 부록의 QA 반영 이력(B.3 2026-12-03 행, B.6.12 112행, B.9 대조표, QA13-008 판정 행)이다.
- **변경 범위.** 반영 직전에 `final/*.md`와 `review/rulings/`를 떠 두었다. 지금과 다른 것은 위 열 문서와 E2E-05 판정문, 새 파일 둘(이 판정문과 `.diff`)뿐이다.
- **구현 인용.** 줄 번호와 시험 이름을 `62f6d404` 원문(`git show`)과 맞췄다. 시험은 돌리지 않았다.
- **보존.** `design/`·`design-gpt/`·`research/`, 코드, `backend/` 작업 트리, `review/final/`은 고치지 않았다. 커밋·push는 하지 않았다.

## 구현 반영

구현 커밋은 `fb4af0e8`(`fb4af0e83f480bb30144aa82f4e7afc8af71f7ef`, 부모 `62f6d404`, 브랜치 `integ/d058-root-quorum2`)이다. R-1~R-5를 반영했다. `main` `fb4af0e8`에 반영했다(CI 통과). 2026-12-07에 `main`이 `62f6d404`에서 `fb4af0e8`로 빨리감기로 전진했고, Presubmit [47809550753](https://github.com/yakisoba0728/codename/actions/runs/47809550753)·[47811689338](https://github.com/yakisoba0728/codename/actions/runs/47811689338)과 Full CI [47809550974](https://github.com/yakisoba0728/codename/actions/runs/47809550974)가 통과했다. 원격 RC는 다시 돌리지 않았다. 바뀐 파일은 `internal/platform/update`의 `store.go`·`rehearsal_test.go`·`repository_test.go`·`frozen_test.go`와 `test/integration/agentupgrade/repository_test.go`다.

- **판정과 다른 점 1건.** `TestUPF09RootPolicy`의 `two-keys-threshold-zero`는 `ErrPolicy`가 아니라 `*metadata.ErrValue`로 거부된다. go-tuf v2.6.0이 새 root 서명을 확인하는 단계에서 정족수 0을 먼저 거부하기 때문이다(`metadata.go:429`). 저장 root가 세대 1에 남아 보안 결과가 같으므로 오케스트레이터가 구현을 그대로 받아들였다. R-4 표의 기대값을 이에 맞췄다.
- **R-5.** 받아들인 침해 위험은 `TestUPF09StolenRootKeyRotationAccepted`로 기록했다. 이름은 그대로 둔다.
- **동결 출시 픽스처.** 저장소에 고정된 frozen-release `root.json`은 2-of-3 root다. 새 하한(키 2개 이상, 정족수 1 이상·키 수 미만)을 만족하므로 다시 만들지 않고 그대로 둔다. `frozen_test.go`의 생성 코드만 새 픽스처(키 하나로 서명)에 맞췄다.
