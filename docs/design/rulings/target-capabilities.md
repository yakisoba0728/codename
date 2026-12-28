# Docker 볼륨 능력의 기록 위치 판정 (2026-12-22)

입력은 v0.1 간극 조사다. 볼륨 마운트가 있는 Docker 서비스(F-PLC-009, F-APP-006)는 서명과 일 생성 단계에서 `readDockerVolumes`가 `targets.capabilities`에 `docker-volume-revisions`가 있어야 통과시킨다. 그런데 운영 코드는 이 열을 쓰지 않는다. 시험 픽스처만 쓴다. 그래서 실제 설치에서는 볼륨 마운트가 있는 서비스가 `E-WORK-001`로 끝난다.

## 결론

1. **설계에는 `targets.capabilities`의 기록자가 없다.** 기록 역할, 시점, 세대 결속을 정한 문장을 찾지 못했다.
2. **`targets.capabilities`는 읽지 않는다.** 능력은 검증된 hello가 기록하는 세션 단위 플래그 `agent_progress_checkpoints.docker_volume_capable`에서 읽는다.
3. **기록 시점과 결속은 기존 플래그와 같다.** `ConfirmWorkloadCapabilities`가 서명자의 검증된 hello 트랜잭션 안에서 `docker_workload_capable` 등과 함께 쓴다.
   - `workload` 역할만 승인된 에이전트가 `docker.ensure-revision`을 광고한 때만 참이 될 수 있다.
   - 세션이 바뀌면 체크포인트 저장이 지운다. 다음 hello가 다시 광고해야 한다.
4. **서명자와 작업자는 같은 질의를 쓴다.** `readDockerVolumes` 하나가 둘 다에 쓰인다. 대상의 현재 승인 에이전트(미폐기, `workload` 단독, 현재 신뢰·등록 세대의 체크포인트)에 활성 세션이 있고 플래그가 참일 때만 통과한다. 아니면 `E-WORK-001`로 닫힌다.
5. **광고하지 않은 대상은 계속 닫힌다.** 광고 전, 광고 없는 hello, 폐기된 에이전트, 새 세션 모두 거부한다.

## 근거

- 02 부록 A 등록부, 12 구현 청사진, `blueprint/schema`, 00 결정 원장, e2e05·imagepull-contract·wave3-residuals의 해당 문장 어디에도 `targets.capabilities` 기록자가 없다. `git log -S`로 보면 읽는 쪽(`c82c7351`, `fe6e0b3d`)만 들어왔고 쓰는 쪽은 한 번도 없었다. 계획했다가 뺀 흔적도 없다.
- 서명자의 `targets.capabilities` SELECT 권한은 있지만 쓰기 권한은 없다. 기록자를 새로 만들려면 서명자나 작업자에 쓰기 권한과 세대 결속 규칙을 새로 정해야 한다.
- 세션 플래그는 이미 hello 검증 트랜잭션이 쓰고, 서명자와 작업자가 모두 읽을 수 있다(체크포인트 전체 SELECT). 더 약한 입력(광고되지 않은 값)을 쓰는 길이 없다.
- 가산 이관 0174는 열 하나만 더한다. 새 권한이 없다. 기존 행은 `false`로 시작해 다음 hello가 확인한다.
- `targets.capabilities` 열과 그 SELECT 권한은 그대로 둔다(web-ui-v02의 판정과 같은 이유로 건드리지 않는다).

## 영향

- DDL: `db/migrations/0174_docker_volume_session_capability.sql`, `db/schema/0001_init.sql`, 청사진 사본, `blueprint.sha256`.
- OpenAPI·proto·와이어는 바뀌지 않는다.
- 광고한 에이전트에 세션이 없는 동안(연결이 끊긴 뒤 재연결 전) 볼륨 서비스의 새 일은 닫힌다. 재연결 hello가 풀어 준다.

## 열린 점

- 사용자 확인 필요: 대상 기능 목록을 API로 보이는 용도(`Target.status.capabilities`)에 이 세션 플래그를 쓸지, `targets.capabilities`에 기록자를 따로 둘지는 정하지 않았다. 이 판정은 볼륨 서명 경로에 한한다.
- 사용자 확인 필요: 활성 세션이 없는 동안에도 마지막 광고를 인정할지(지금은 인정하지 않는다).
