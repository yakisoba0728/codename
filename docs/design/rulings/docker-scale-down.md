# Docker 복제 배치의 실행 중 스케일 다운 판정

입력은 구현 질의다. 증설은 `adf0a6df`가 열었고, 실행 중인 Docker 복제 배치의 감축은 단계 5 전에는 계획 단계에서 `E-REQ-006`으로 거부했고, 이제 이 판정대로 연다. 정본(00·02·12)에는 감축의 대상 선택과 순서를 정한 문장이 없다. 이 판정은 새 결정 번호 없이 D-012(호스트 순차, 슬롯은 서로 다른 노드)와 D-054 해석(정지·제거는 `RetireRevision`의 드레인 → 정지 → 제거)을 감축에 적용한다. OpenAPI·와이어·DDL·등록부·오류 원장은 바꾸지 않는다.

## 결론

1. **적용 범위.** 서버 고정과 볼륨이 없는 `replicated` Docker 배치다. 증설과 같은 `planAppScale` 계획·같은 승인·같은 서명 연쇄를 쓰고 새 서명 동작은 두지 않는다. 0으로 줄이는 스케일은 이 판정의 밖이다(`destructive`, 05 §1317).
2. **제거 대상.** 슬롯 번호가 큰 쪽부터 뺀다. 증설이 낮은 번호부터 채우므로(`a.slot BETWEEN 1 AND desired_replicas`) 감축은 그 역순이다. 남는 슬롯의 호스트와 컨테이너는 옮기지 않는다.
3. **순서: 라우트에서 먼저 뺀 뒤 정지한다.**
   - 남는 슬롯이 먼저 `Prepare`·`Verify`·`Shift`·`Drain`을 같은 리비전·같은 순번으로 돈다. `Shift`가 에지 라우트를 새 슬롯 집합(`desired_replicas` 이내)으로 다시 적용하므로 제거 슬롯의 백엔드가 에지에서 빠진다.
   - 모든 남는 슬롯이 끝난 뒤에야 제거 슬롯마다 `Drain` 한 단계(`RetireRevision`: 드레인 → 정지 → 제거)를 발급한다. 제거 슬롯은 `Prepare`·`Verify`·`Shift`를 받지 않는다.
   - 제거 대상 집합은 번호가 큰 쪽(`desired_replicas`를 넘는 슬롯)이다. 단계 번호는 남는 슬롯의 `4 × desired_replicas`개 뒤에 슬롯 번호 순으로 하나씩 붙는다(`첫 단계 + 4 × desired_replicas + (슬롯 − desired_replicas − 1)`). 낮은 제거 슬롯이 먼저 은퇴해도 나머지 슬롯의 단계 번호는 바뀌지 않는다.
4. **실패.** 제거 슬롯의 `Drain`이 실패하면 그 슬롯은 서빙 리비전을 그대로 유지한 것으로 기록하고(후보로 남기지 않는다) 실행은 `PartiallyApplied`(이미 `Shift`한 슬롯이 있으므로)로 끝난다. 다음 슬롯으로 가지 않는다.
5. **거부 조건.** 제거 슬롯이 계획의 리비전을 서빙하지 않거나, 보존된 후보 인스턴스를 가졌거나, 마지막 정상 리비전이 다르면 계획을 거부한다(`E-RES-002`). 남는 슬롯이 없거나 제거 슬롯이 남는 슬롯보다 앞서는 계획도 거부한다(`E-RUN-002`). 롤백·재시작과 함께 쓸 수 없다.
6. **서명 근거.** 제거 슬롯의 `RetireRevision`은 증설과 같은 `liveScaleRuntimeApproval`(적용된 계획의 `placementRef`·`replicas`, 승인된 릴리스의 슬롯)로 결속한다. 슬롯 배정(`assignments.retired_at`)은 `Drain`이 정산된 뒤에만 닫고, 그 전에는 슬롯을 비우지 않는다.

## 구현 단계

| 단계 | 내용 | 상태 |
|---|---|---|
| 1 | 판정과 `internal/domain/releases`의 제거 슬롯(`Target.Removed`, `Command.Remove`) 진행·검증·시험 | 완료 |
| 2 | 승인 계획의 대상 읽기(`approvedRolloutTargets`)가 활성 슬롯 중 `desired_replicas`를 넘는 슬롯을 `Removed`로 싣고, 단계 번호 해석(`rolloutPlacementRanges`·`dockerStageSQL`·`approvedDockerSlot`)이 제거 슬롯의 `Drain`을 읽는다 | 완료 |
| 3 | 서명자 증거: 제거 슬롯의 `Drain`은 이 작업의 완료된 라우트 작업이 그 슬롯을 더는 부르지 않음을 보인 뒤에만 서명한다(`removing`). 폐기(discard) 경로를 타지 않는다 | 완료 |
| 4 | 에이전트 실행기는 기존 `RetireRevision`(드레인 → 정지 → 제거)을 그대로 쓴다. 정산 시 배정을 닫고 예약을 푼다(`retireRemovedSlot`) | 완료 |
| 5 | `validateLiveScale`의 Docker 감축 거부 해제와 종단 시험(`api_live_scale_test.go`의 `scaleRun`이 제거 `RetireRevision`을 받도록 확장) | 완료. 종단 시험이 배정 종료·예약 해제·남는 슬롯의 서빙·작업 성공을 확인한다 |

## 알려진 제약

- 에이전트의 자원 펜스는 은퇴한 인스턴스(`RetiredInstances`)를 기록하고 같은 인스턴스의 `EnsureRevision`을 `E-AGENT-003`으로 거부한다. 같은 리비전·같은 재시작 순번에서 감축 뒤 같은 호스트로 다시 증설하면 거부된다. 안전한 쪽으로 실패하며, 해결은 증설 슬롯에 재시작 순번을 올려 발급하는 후속 작업이다. 재시작 순번은 슬롯이 아니라 배치 단위로 발급·관측·대조되므로(`IssueRestartOrdinal`, 서빙 증거의 순번 일치) 슬롯별로 올리는 일은 작지 않아 감축을 여는 단계에서는 고치지 않고 알려진 제한으로 공개한다(사용자 문서: `docs/cli.md`). 새 리비전 배포나 재시작으로 순번·인스턴스가 바뀐 뒤 증설하는 것이 우회로이며 이 우회로는 종단 시험으로 확인하지 않았다.
- `ReadLiveScaleBoundary`의 `ready_targets`는 점유한 호스트 중 하나라도 준비되지 않았으면 0이다. 감축도 같은 조건으로 계획 단계에서 거부한다(은퇴 `Drain`에 노드가 필요하다).
