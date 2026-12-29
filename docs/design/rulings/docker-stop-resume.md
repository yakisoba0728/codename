# Docker 앱 정지와 재개

웹 앱 상세의 **복제 수 조절** 또는 CLI의 `app scale`로 검토할 계획을 만든다. 정지는 서비스 중단과 컨테이너 쓰기 계층의 영구 삭제를 수반한다. 앱 선언, 릴리스 기록, 마지막 정상 리비전과 이전 정상 리비전은 유지한다. 배포 이력이 없는 앱의 복제 수 변경은 선언만 수정한다.

- 앱에 활성 서비스와 배치가 각각 하나이며 `replicated` Docker여야 한다. 라우트, 서버 고정, 필수 배치 조건, 볼륨, Compose, DB 연결, 상태 저장형 서비스와 Kubernetes는 제외한다.
- 정지는 모든 슬롯의 정상 리비전, 할당, 예약, 호스트, 에이전트와 실행 순번을 검토한다. 오프라인 호스트나 정리되지 않은 보존 인스턴스가 있으면 먼저 해결한다.
- 아래 명령은 현재 범위에서 정지 계획만 만든다. 적용 전 대상 앱 이름과 파괴적 변경을 확인하고 재인증한다. 재개하려면 정지 완료 후 **새 앱 세대**를 확인하고 같은 배치에 `--replicas 1`부터 `32`까지 지정한다. 각 복제본에는 준비된 별도 호스트가 필요하다.

```sh
codename app scale "$APP_ID" --org "$ORG_ID" --project "$PROJECT_ID" --environment "$ENVIRONMENT_ID" \
  --placement-id "$PLACEMENT_ID" --base-generation "$GENERATION" --replicas 0 --dry-run
```

각 슬롯은 서명된 `RetireRevision`으로 드레인하고 정지·제거한다. 슬롯 번호에서 1을 뺀 단계 번호를 유지하므로 중간에 중단돼도 이미 끝난 슬롯을 건너뛴다. 노드 완료 영수증, 모든 할당 종료, 예약 해제와 라우트 부재를 함께 확인해야 작업이 `Succeeded`, 릴리스가 `Reconciled`가 된다. 목표 수 0이나 노드 폐기만으로 정지 완료를 판단하지 않는다.

`Held` 상태는 작업 상세에서 결과와 보류 원인을 먼저 확인한다. 결과가 불명확하면 임의로 다시 실행하지 않는다. 퇴역 실패나 취소로 할당이 남으면 최신 세대에서 0개로 다시 계획한다. 재개는 마지막 정상 이미지와 새 실행 순번을 쓴다. 재개가 실패한 경우 같은 복제 수로 다시 계획하면 실행 중인 슬롯의 순번과 기존 예약을 유지하고 나머지 슬롯에 새 순번을 발급한다.

## Stop and resume a Docker app

Open **Scale** on the app page or use the command above to review a stop. Only a single replicated Docker service with one placement is eligible. Remove routes first. Pinned hosts, required scheduling labels, volumes, Compose, database bindings, stateful services and Kubernetes are excluded. Stopping interrupts service and permanently discards container writes. Confirm the app name and reauthenticate before applying.

Check the operation for `Succeeded` and the release for `Reconciled`. Zero desired replicas alone do not prove retirement. Resolve held work before retrying. After a partial stop, replan zero with the current generation. To resume, use the new generation and a count of 1–32 with one ready host per replica. The last healthy image starts with a fresh instance ordinal. Retry an interrupted resume with the same count to preserve serving copies and existing reservations.
