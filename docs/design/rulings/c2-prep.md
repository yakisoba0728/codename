# C-2 준비 · 정본 후보 흡수와 청사진 한 번 갱신

2026-12-04 · Opus(설계 담당) · 근거 `final/00-decisions.md` B.13.10(A41·A39·A19·A24·A38·A31, 작업 C-2·DB-1·DB-7·P-4)

- **상태.** C-2 정본 반영 완료(2026-12-04). K-1 `4eddf2ed`를 포함한 통합선 `9488a873`의 원천을 대조했다. 아래 §6에 반영과 검증 기록을 남겼다.
- **기준.** 통합선 5ca35246(`integ/wave2-next`) 스냅샷과 지금 청사진(`final/blueprint/openapi.yaml`은 C-1 반영본 `fa8ee444`)이다. K-1 병합 뒤에는 §4의 1단계로 차이를 다시 뽑아 이 표와 맞춘다.
- **범위.** A41 차이 분류의 「정본 후보」와 「표기·의미」, A39(R3 24~27), A19(`requestDigest` 설명), 작업 DB-1(0140), DB-7(`authentication_summary_runs`), P-4(역할별 영수증·제한 시간). 그리고 준비 중에 찾은 C-3 차단 한 건(§1)이다.

---

## 1. 먼저 풀 것 · C-3 차단(새로 찾음)

`api/sync.sh`는 카탈로그를 만들 때 `go run ./tools/parity -blueprint final/12-impl-blueprint.md -snapshot`을 돌린다. 지금 정본으로는 이 단계가 실패한다.

```
planAppRestart: absent from blueprint operation table
```

- **원인.** 12 §5.3 작업표의 `planAppRestart` 행(981행) 위험 칸이 `` `safe` (중단이 있으면 `change`) ``다. `tools/parity`의 행 정규식은 위험 칸에 백틱 값 하나만 받는다(`` `([a-z]+)` \| ``). 그래서 이 행만 빠지고 OpenAPI 작업과 짝이 맞지 않는다. 나머지 128행은 맞는다.
- **언제부터.** v1 동결본(12 MD5 `767d5a5d`)부터 그렇다. B.13.10 편집과는 무관하다(편집 전후 모두 같은 오류, 5ca35246의 `tools/parity`로 재현). 통합선의 `test/contract/testdata/catalog.json`은 그 전 동기화본이라 `risk: safe`를 갖고 있다. CI는 `sync.sh`를 돌리지 않아 드러나지 않았다(X5).
- **권장.** C-2 묶음에서 12의 그 칸을 `` `safe` ``로 되돌린다. 동적 상향은 12 §2 표(635행 「`planAppRestart`는 `safe`가 하한이며 중단 대상이 있으면 `change`다」)에 이미 있으므로 뜻은 잃지 않는다. 카탈로그 값(`safe`)도 그대로다.
- **대안.** 백엔드 `tools/parity` 정규식이 위험 칸 뒤의 괄호 주석을 받게 한다. 표가 기계 판독용 열이라는 원칙이 흐려져 권하지 않는다.
- **확인.** 바꾼 뒤 같은 명령이 성공하고, 생성한 `catalog.json`이 통합선의 것과 같은지 본다.

---

## 2. 파일별 흡수 판단

분류는 A41 표와 같다. 「정본 채택」은 청사진을 그대로 두고 구현이 `sync.sh`로 따라오는 것이다. 「흡수」는 구현의 내용을 청사진에 옮기는 것이다.

### 2.1 `openapi.yaml`

줄 번호는 C-1 이전 청사진(v1 동결본 `b20f29ae`) 기준이다. 9350행 뒤는 C-1로 6줄씩 밀렸다.

| # | 차이(청사진 ↔ 구현) | 분류 | 처리 | 근거 결정 |
|---|---|---|---|---|
| 1 | `releaseAgentQuarantine` 경로(청사진 777~841행)와 격리 스키마 셋(`AgentIdentityQuarantine`·`AgentIdentityQuarantineConnection`·`AgentQuarantineReleaseInput`, 청사진 8872~8919행)의 위치 | 표기 | 정본 채택 | — |
| 2 | `PlacementExplanation.delegation.nodes`·`PlacementNodeDecision.reasons`의 `description` 위치(11285·11303행) | 표기 | 정본 채택 | — |
| 3 | `Problem` `allOf` 주석(7778행) 한국어 ↔ 영어 | 표기 | 정본 채택 | — |
| 4 | `applyChangePlan` 설명(3584행), `PlacementExplanation.available` 설명(11342행)의 문구 | 표기 | 정본 채택 | — |
| 5 | `explainPlacement` summary(1148행) 「후보와 런타임별 배치 판정」 ↔ 「후보와 제외 사유」 | 표기(정본이 최신 의미) | 정본 채택 | D-012 해석(RESTBR2-006) |
| 6 | `approveEnrollment` 설명(1672행)과 `EnrollmentApprovalInput.quarantineIncidentId` 설명(12965행). 청사진에만 있음 | 의미, 정본 선행 | 정본 채택. 구현은 이미 사건 ID를 결속하므로(0137, 3498a8ab) 대조 시험만 둔다 | D-028 해석, D-054 |
| 7 | 시크릿 계획 설명(4972행). 청사진에는 「사람 또는 값을 명시 위임한 AI만 호출한다」가 있고 구현에는 없다. 나머지는 같은 뜻이다 | 의미 대조 | 정본 채택. 위임 없는 AI의 호출 거부 시험이 구현에 있는지 함께 본다 | D-048(값 입력 결속), B.13.4 |
| 8 | `AuditEntry`의 `code`·`pathIds`·`count`. 구현에만 있고 설명이 영어다 | 정본 후보(구현 선행) | 흡수. 설명은 한국어로 옮긴다. `count`는 401 요약의 묶음 수(B.13.7 AUDR-003, D-061 해석), `code`는 공개 응답 오류 코드, `pathIds`는 요청 경로의 유효 식별자다. 넣기 전에 12의 감사 계약(§5.3 `listAudit` 문단, §8) 문구와 맞춘다 | D-061 해석 |
| 9 | `StepUpIntent.requestDigest` 설명. 구현에만 있다 | 정본 후보 | 보완해서 흡수(§2.1.1) | D-049, A19 |

#### 2.1.1 `requestDigest` 설명의 보완

구현 설명은 다섯 작업만 적는다(`approveApproval`·`denyApproval`은 `If-Match`의 계획 digest, `createToken`·`revokeToken`은 RFC 8785 본문, `applyChangePlan`은 `planDigest`와 `approvalRef`의 JSON). 그런데 `StepUpIntent.operation` 열거는 10종이다. 흡수할 때 아래 넷을 더하고, 각 식을 구현 코드와 12 §8.2(1660행)로 확인한다.

| 작업 | 구현의 의도 | 위치(5ca35246) | 확인할 것 |
|---|---|---|---|
| `approveEnrollment` | `approveEnrollment/v1` 정규 의도. 등록 ID·조직 ID·운영자가 확인한 CSR 지문·선택한 격리 사건(없으면 영값). 본문 SHA-256은 멱등성에만 쓴다 | `internal/domain/trust/registration.go`(`EnrollmentApprovalDigest`), `internal/cp/rest/enrollment.go` | `signer`가 같은 함수로 독립 계산하는지(A19). CLI가 사람이 확인한 지문으로 같은 값을 만드는지(작업 S-5) |
| `releaseAgentQuarantine` | RFC 8785로 정규화한 본문(`incidentId`)의 SHA-256 | `internal/cp/rest/enrollment.go`(`plans.CanonicalInput`) | 대상 `targetRef`가 에이전트 ID인지 |
| `enableAI`(`disableAI`) | 본문의 `json.Marshal` 결과의 SHA-256 | `internal/cp/rest/organization_ai.go` | `json.Marshal`이 RFC 8785 정규형과 같은지. 다르면 정규화로 통일하거나 설명에 그대로 적는다 |
| `issueTailnetJoin` | `codename/tailnet-join-claim/v1/` 뒤에 작업 ID를 붙인 값의 SHA-256 | `internal/domain/plans/tailnet.go`(`TailnetJoinIntent`) | 대상이 tailnet 가입 대상인지 |
| `approveApprovalBatch` | `requestDigest`를 쓰지 않는다(`approvalBatch` 분기) | 스키마 `oneOf` | 설명에 「이 분기는 쓰지 않는다」를 적는다 |

### 2.2 `oapi-server.yml`(구현 `codegen-server.yaml`)

| 차이 | 분류 | 처리 | 근거 |
|---|---|---|---|
| `generate.embedded-spec: true`. 구현에만 있다 | 정본 후보(**필수**) | 흡수. 빠지면 `internal/cp/rest/register.go`의 `server.GetSpec()`이 사라져 빌드가 깨진다. REST는 이 임베디드 스펙으로 라우팅하고 요청을 검증한다 | B.13.10 A27·A41 |

### 2.3 `proto/buf.yaml`

| 차이 | 분류 | 처리 | 근거 |
|---|---|---|---|
| `breaking.use`에 `FIELD_NO_DELETE_UNLESS_NAME_RESERVED`·`FIELD_NO_DELETE_UNLESS_NUMBER_RESERVED`, `breaking.ignore_only.FIELD_NO_DELETE`에 `agent.proto`·`enrollment.proto`(주석: D-028이 옛 proof 필드를 바꾸고 이름·번호를 예약) | 정본 후보 | 흡수. 주석은 한국어로 옮긴다. 이름과 번호를 둘 다 예약한 삭제만 허용하는 규칙이라 동결 뒤 호환 원칙(D-054)과 맞는다 | D-028 해석(proof 형식), D-054 |

### 2.4 `agent.proto`

| 차이 | 분류 | 처리 | 근거 결정 |
|---|---|---|---|
| `Observation.kubernetes_inventory = 7`, `KubernetesInventory`(target_id·enrollment_generation·trust_generation·nodes), `KubernetesNode`(name·labels·ready·taints·unschedulable=6, `reserved 5`·`"allocatable"`), `InventoryValue`, `KubernetesNodeTaint` | 정본 후보 | 흡수 | D-012 해석(RESTBR2-006, 노드별 판정·500개 상한). `allocatable` 예약은 자원 여유가 알파 밖(F-PLC-005 Later)이라는 D-012 보강과 맞는다 |
| `ResourceObservation` 24~27(`private_uplink`, `public_ready_at`, `ready_edge_backends`, `optional restart_ordinal`) | 정본 후보 | 흡수 | A39(R3RR-005), A04(재시작 순번 결속) |
| `WorkReceipt.tunnel_connectors = 19`, `TunnelConnectorObservation`(connector_id·current) | 정본 후보 | 흡수 | 다중 경로 터널(CH-17, `handoff/design-notes/feat-multi-route-tunnel.md`), D-053 |

**함께 바꿀 곳.**
- 12 §6.2 정규화 표(1355~1371행)에 행을 더한다. 구현 `internal/workcodec/repeated.go`의 집합 키와 같아야 한다. 모두 엄격 증가(중복 거부)다.

| 정규화 대상 | 정규 키 |
|---|---|
| `KubernetesInventory.nodes` | `name` |
| `KubernetesNode.labels` | `key` |
| `KubernetesNode.taints` | `(key, effect)` |
| `WorkReceipt.tunnel_connectors` | `connector_id` |
| `ResourceObservation.ready_edge_backends` | 문자열 값 |

- 02 A.11 레지스트리에 새 메시지와 필드를 등록한다.

### 2.5 `work.proto`

| 차이 | 분류 | 처리 | 근거 결정 |
|---|---|---|---|
| `WorkloadSettings.required_node_labels` 주석 | 표기 | 정본 채택 | D-015 보강(QA16-008) |
| `EnsureTunnelConnector` 5~9(`sealed_value`, `delivery_key_id`, `secret_id`, `remote_tunnel_id`, `reconnect_session_id`) | 정본 후보 | **근거 대조 뒤** 흡수 | D-053(커넥터 회전), D-069(봉인 키) |
| `RetireTunnelConnector.keep_version_id = 3` | 정본 후보 | 흡수 | D-053 |

- **주의(`EnsureTunnelConnector`).** 봉인값과 전달 키 ID를 작업 입력에 직접 싣는다. 12 §6.2와 D-069는 시크릿을 `DeliverSecret`과 `SecretDeliveryBinding`(노드·등록 세대·봉인 키 ID·시크릿 버전·용도·단계 키 결속)으로 보낸다고 적는다. 흡수하기 전에 이 필드의 봉인 문맥이 같은 결속을 갖는지 확인한다. 맞지 않으면 A41의 단서대로 그 항목만 「확정 결정과 모순」으로 오케스트레이터에 올린다.

### 2.6 `verification/agent-preimages.json`

| 차이 | 분류 | 처리 |
|---|---|---|
| 청사진의 `work-envelope-kubernetes-labels`와 라벨을 담은 `kubernetes-revision-prepare`·`kubernetes-revision-shift` | **구현**(K-1) | 청사진 그대로. K-1이 들어오면 구현이 이 벡터를 통과한다 |
| 구현의 `observation-kubernetes-inventory` | 정본 후보 | 흡수(아래 절차) |

- 청사진 JSON은 `verification/agent-vectors.py --write-fixture`가 만든다. 스크립트는 계산한 벡터 전체가 JSON과 같아야 통과하므로 JSON만 손으로 고칠 수 없다.
- `agent-vectors.py`에 `signed("observation", m, "observation-kubernetes-inventory")`를 더한다. 메시지 값은 구현 벡터의 `signing_input_hex`에서 접두(`codename.agent.v1/observation/1\0`)를 떼고 새 proto의 Python 타입으로 디코드해 옮긴다. 구현 시험(`test/contract/workcodec_test.go`)이 노드·라벨·taint 순서를 뒤섞어 정규화를 확인하므로, 같은 부정 단언을 스크립트에도 둔다.
- 구현 JSON에서 이 항목은 들여쓰기가 4칸이다. 재생성하면 2칸이 되고 값은 같다.
- 이 벡터는 `proof()`가 아니라 `signed()`로 만들므로 12 §6.2 독립 서명 표에 행이 필요 없다.

### 2.7 DB 등록(DB-1, DB-7)

| 작업 | 구현 | 청사진에 할 일 |
|---|---|---|
| DB-1 | `0140_bootstrap_token_revocation.sql`: 함수 `codename.keep_bootstrap_token_revocation()`(PUBLIC 실행 회수), 트리거 `bootstrap_token_revocation_write_once`(`BEFORE UPDATE OF revoked_at`, 한 번 쓴 `revoked_at`의 변경을 `23514`로 거부) | `schema/0001_init.sql`에 같은 함수와 트리거, 권한 등록부(02 A.5.1, `verification/db-registry.tsv`)의 해당 행 갱신. 새 설치와 이관 경로의 동등성 확인 |
| DB-7 | `0095_authentication_summary_runs.sql`: 표 `authentication_summary_runs`(installation_id PK·FK, run_id, started_at), RLS·FORCE, `codename_api` 정책(`local_installation()`), `codename_api`에 SELECT·INSERT·DELETE | `schema/0001_init.sql`의 표·정책·GRANT, 02 A.5.1 등록 행(`check-db-registry.py`가 실제 카탈로그와 대조), `db-registry.tsv` |

- 반영 방식은 이전 DB 원천 동기화(B.13.5 R5 이관, B.13.8 「DB 원천 동기화 방향」)를 따른다.

### 2.8 P-4(역할별 영수증·제한 시간)

- 에지와 RunBuild의 영수증 분류와 제한 시간(Build 단계 20분, `worker` 22분 안)을 12 §6.2·§7과 벡터에 등록한다.
- B.13.9 「v1 뒤 반영」 9행(빌드 영수증 분류 표와 §7의 20분 실행 기한)과 겹치므로 같은 묶음에서 한다.

---

## 3. 이번 묶음에 넣지 않는 것

- B.13.9 「v1 뒤 반영」의 나머지 행(1~4·8·10)과 B.13.7 「v1 뒤 반영」 목록은 문서 갱신이다. 청사진 핀과 무관하므로 C-2를 막지 않는다. 9행은 P-4와 함께 한다. 10행(빌드 전용 오류 코드 둘)은 12 §5.2 오류 표를 바꾸므로 `openapi-contract.py`의 오류 표 검사와 계약 픽스처를 함께 고쳐야 한다.
- 노드 폐기 동작(X1, 작업 S-2)과 운영자 채택 경로(#20, 작업 S-3)는 새 공개 동작이라 별도 청사진 갱신이다.

---

## 4. 절차(K-1 병합 뒤)

1. **차이 재생성.** 새 통합 커밋을 읽기 전용 스냅샷으로 풀고 아래를 실행한다. 결과를 §2의 표와 맞춘다.

   ```sh
   ./api/blueprint-pins check "$ROOT/final/blueprint"
   ./api/sync.sh --check "$ROOT/final/blueprint"
   B="$ROOT/final/blueprint"
   diff -u "$B/openapi.yaml"                           api/openapi/openapi.yaml
   diff -u "$B/oapi-server.yml"                        api/openapi/codegen-server.yaml
   diff -u "$B/proto/buf.yaml"                         api/proto/buf.yaml
   diff -u "$B/proto/codename/agent/v1/agent.proto"    api/proto/codename/agent/v1/agent.proto
   diff -u "$B/proto/codename/agent/v1/work.proto"     api/proto/codename/agent/v1/work.proto
   diff -u "$B/verification/agent-preimages.json"      test/contract/testdata/agent-preimages.json
   ```

   K-1 뒤에는 2.6의 라벨 벡터 차이가 사라져야 한다. C-1의 hunk는 구현에도 들어가 있어야 하므로 OpenAPI 차이에 다시 나오면 안 된다.
2. **청사진 한 번 갱신.** §1과 §2를 한 묶음으로 반영한다. 대상은 `openapi.yaml`·`oapi-server.yml`·`proto/buf.yaml`·`agent.proto`·`work.proto`·`verification/agent-vectors.py`(`--write-fixture`로 `agent-preimages.json` 재생성)·`schema/0001_init.sql`·`verification/db-registry.tsv`, 문서 02 A.5.1·A.11과 12 §5.3(1행)·§6.2(정규화 표)다. 00 B.13.10 「정본 반영」 표에 이어 적는다.
3. **정본 검증.** `openapi-contract.py`, `agent-vectors.py`(새 proto로 Python 타입 재생성 뒤), `check-db-registry.py`(PostgreSQL 카탈로그 필요), `tools/parity` 카탈로그 생성.
4. **C-3.** 오케스트레이터 승인 뒤 구현 담당이 `api/sync.sh "$ROOT/final/blueprint"`를 한 번 돌린다. 이 스크립트는 `api/proto`를 통째로 바꾸고 `blueprint-pins write` → `generate.sh` → 계약 시험까지 하므로 C-2의 흡수가 빠지면 빌드가 깨진다(`KubernetesInventory` 참조 20개 파일, `EnsureTunnelConnector` 14개, `TunnelConnectorObservation` 6개, `server.GetSpec()`).
5. **C-4.** CI `check-contracts-only`에 `./api/blueprint-pins check`를 결선하고 `scripts/ci/README.md`를 고친다.

---

## 5. 실행 전에 정할 것

| # | 질문 | 기본안 |
|---|---|---|
| 1 | §1의 12 `planAppRestart` 위험 칸을 언제 고치나 | C-2 묶음에서 고친다. K-1과 무관하므로 오케스트레이터가 원하면 지금 따로 해도 된다(정본 한 칸, 카탈로그 불변) |
| 2 | `EnsureTunnelConnector`의 봉인값이 D-069의 전달 결속과 맞는가 | 맞으면 흡수, 아니면 그 항목만 「확정 결정과 모순」으로 올린다 |
| 3 | `enableAI` 의도의 `json.Marshal`이 RFC 8785와 같은가 | 같으면 설명에 RFC 8785로 적고, 다르면 구현을 정규화로 맞춘다 |
| 4 | `AuditEntry` 세 필드의 계약 근거 | D-061 해석과 B.13.7 AUDR-003으로 짝짓고, 12 감사 문단과 문구를 맞춘다 |

## 6. 정본 반영 결과(2026-12-04)

- OpenAPI에는 `AuditEntry.code`·`pathIds`·`count`, `StepUpIntent.requestDigest`의 단건별 입력 설명을 반영했다. `enableAI`의 구현은 디코드한 단일 정수 필드 `BaseGeneration`을 Go JSON으로 인코딩한다. 구현의 실제 입력 형태를 적었다. 격리 해제·등록 승인·레지스트리 결속의 기존 정본 설명과 별도 작업인 S-2의 동작은 보존했다.
- `oapi-server.yml`에 임베디드 사양 생성을 켜고, `buf.yaml`은 이전 proof 필드의 이름과 번호를 모두 예약하도록 검사한다. proto에는 서명 K 노드 재고, 역할별 관측과 터널 영수증을 반영했다. `EnsureTunnelConnector`는 `TunnelTokenBinding`이 같은 `SecretDeliveryBinding`을 정규 인코딩하고 signer가 대상의 승인 키를 대조하는 것을 확인해 흡수했다. K-3의 8번 필드도 보존했다.
- 초기 DDL과 02 A.5.1·ACL 검사에 DB-1·DB-7을 반영했다. 02 A.11 및 12 §6.2·§7에 새 필드와 정규화 키, P-4 역할별 영수증과 20분·22분 경계를 등록했다.
- OpenAPI 계약과 Go 패리티 카탈로그 생성(작업 131개), 생성 Python proto의 고정 서명 전상 43건, PostgreSQL 18.7의 초기 DDL·ACL TSV 대조, DB-1의 폐기 되돌리기 거부와 DB-7의 타 설치 조회·삽입 거부를 검증했다.
- C-3 담당은 동기화 시 새 역할별 영수증·관측 및 K-3 벡터가 Go 계약 시험의 생성자 목록과 맞는지 확인한다. 백엔드의 정식 동기화와 이관 집합 전체의 동등성 검증은 구성 변경과 함께 C-3에서 수행한다. 온라인 체크포인트의 신규 이관·검증 벡터는 S-2b 작업이다.
