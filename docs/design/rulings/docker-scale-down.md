# Docker 복제 배치의 실행 중 스케일 다운 판정

입력은 구현 질의다. 증설은 `adf0a6df`가 열었고, 실행 중인 Docker 복제 배치의 감축은 계획 단계에서 `E-REQ-006`으로 거부한다. 정본(00·02·12)에는 감축의 대상 선택과 순서를 정한 문장이 없다. 이 판정은 새 결정 번호 없이 D-012(호스트 순차, 슬롯은 서로 다른 노드)와 D-054 해석(정지·제거는 `RetireRevision`의 드레인 → 정지 → 제거)을 감축에 적용한다. OpenAPI·와이어·DDL·등록부·오류 원장은 바꾸지 않는다.

## 결론

1. **적용 범위.** 서버 고정과 볼륨이 없는 `replicated` Docker 배치다. 증설과 같은 `planAppScale` 계획·같은 승인·같은 서명 연쇄를 쓰고 새 서명 동작은 두지 않는다. 0으로 줄이는 스케일은 이 판정의 밖이다(`destructive`, 05 §1317).
2. **제거 대상.** 슬롯 번호가 큰 쪽부터 뺀다. 증설이 낮은 번호부터 채우므로(`a.slot BETWEEN 1 AND desired_replicas`) 감축은 그 역순이다. 남는 슬롯의 호스트와 컨테이너는 옮기지 않는다.
3. **순서: 라우트에서 먼저 뺀 뒤 정지한다.**
   - 남는 슬롯이 먼저 `Prepare`·`Verify`·`Shift`·`Drain`을 같은 리비전·같은 순번으로 돈다. `Shift`가 에지 라우트를 새 슬롯 집합(`desired_replicas` 이내)으로 다시 적용하므로 제거 슬롯의 백엔드가 에지에서 빠진다.
   - 모든 남는 슬롯이 끝난 뒤에야 제거 슬롯마다 `Drain` 한 단계(`RetireRevision`: 드레인 → 정지 → 제거)를 발급한다. 제거 슬롯은 `Prepare`·`Verify`·`Shift`를 받지 않는다.
   - 제거 슬롯은 한 번에 하나씩, 번호가 큰 쪽부터 은퇴시킨다.
4. **실패.** 제거 슬롯의 `Drain`이 실패하면 그 슬롯은 서빙 리비전을 그대로 유지한 것으로 기록하고(후보로 남기지 않는다) 실행은 `PartiallyApplied`(이미 `Shift`한 슬롯이 있으므로)로 끝난다. 다음 슬롯으로 가지 않는다.
5. **거부 조건.** 제거 슬롯이 계획의 리비전을 서빙하지 않거나, 보존된 후보 인스턴스를 가졌거나, 마지막 정상 리비전이 다르면 계획을 거부한다(`E-RES-002`). 남는 슬롯이 없거나 제거 슬롯이 남는 슬롯보다 앞서는 계획도 거부한다(`E-RUN-002`). 롤백·재시작과 함께 쓸 수 없다.
6. **서명 근거.** 제거 슬롯의 `RetireRevision`은 증설과 같은 `liveScaleRuntimeApproval`(적용된 계획의 `placementRef`·`replicas`, 승인된 릴리스의 슬롯)로 결속한다. 슬롯 배정(`assignments.retired_at`)은 `Drain`이 정산된 뒤에만 닫고, 그 전에는 슬롯을 비우지 않는다.

## 구현 단계

| 단계 | 내용 | 상태 |
|---|---|---|
| 1 | 판정과 `internal/domain/releases`의 제거 슬롯(`Target.Removed`, `Command.Remove`) 진행·검증·시험 | 이 변경 |
| 2 | 승인 계획의 대상 읽기(`approvedRolloutTargets`)가 활성 슬롯 중 `desired_replicas`를 넘는 슬롯을 `Removed`로 싣기, 단계 수 계산, 서명 SQL(`liveScaleRuntimeApproval`)과 증거, 에이전트 실행기의 제거 `Drain` | 후속 |
| 3 | `validateLiveScale`의 Docker 감축 거부 해제, 통합 시험(`docker_replica_scale_up_test.go`와 같은 방식) | 후속. 2가 끝나기 전에는 열지 않는다 |

2가 끝나기 전에 3을 열면 승인된 감축 계획을 실행할 수 없으므로, `validateLiveScale`은 그때까지 감축을 계획 단계에서 거부한다.
