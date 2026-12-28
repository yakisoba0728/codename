# Docker 앱 로그 조회와 추적

Docker 워크로드 에이전트는 배포한 컨테이너의 표준 출력과 표준 오류를 읽는다. 앱은 로그를 `stdout` 또는 `stderr`에 써야 한다. 컨테이너 안의 파일과 빌드 로그, Kubernetes 워크로드는 이 수집 경로에 포함되지 않는다.

## 수집 기본값과 끄기

`role=workload`, `runtime=docker` 노드는 별도 설정 없이 앱·서비스별 4 MiB(4194304바이트)로 수집한다. 설정은 다음 순서로 적용한다.

| 값 | 의미 |
|---|---|
| 없음 또는 `0` | 기본값 4 MiB |
| `-1` | 수집을 명시적으로 끈다 |
| 65,536~67,108,864 | 앱·서비스별 상한 |
| 그 밖의 양수 | 스풀을 열지 못해 수집만 꺼지고 작업 수신은 계속한다. 설치기는 등록 전에 거절한다 |

- [노드 설정 발급](node-install.md#1-관리-호스트에서-발급) 시 `--node-log-bytes`로 선택한다. 예를 들어 `--node-log-bytes 65536`은 앱·서비스마다 64 KiB를 보관하며, `--node-log-bytes -1`은 수집을 끈다.
- 직접 설정할 때는 설치 JSON의 `"WorkloadLogBytes": -1`, 또는 `CODENAME_AGENT_RUNTIME_CONFIG_JSON`의 `"workloadLogBytes": -1`로 끌 수 있다.
- 세션 파일의 `WorkloadLogBytes`가 0이 아니면 런타임 설정을 덮어쓴다. 세션의 0은 런타임 설정을 유지하고, 세션의 `-1`은 끈다.
- **업그레이드.** 이 기본값이 없던 버전의 에이전트를 올리면 `workloadLogBytes`가 없던 기존 노드도 에이전트를 다시 시작한 뒤부터 수집한다. 이전 동작을 유지하려면 업그레이드 전에 `-1`을 설정한다. 수집량은 앱·서비스마다 4 MiB 스풀로 제한되지만 노드 전체 총량은 제한하지 않는다.
- 이 기본값은 CP가 로그 수신 소켓을 켜 둔 설치(출하 drop-in)를 전제로 한다. 소켓이 없으면 노드가 수집해도 조회되지 않는다.

## 수집 켜기

1. [서버 역할 구성](../deploy/roles/README.md#에이전트-로그-스풀)에 따라 worker와 gateway에 같은 로그 수신 소켓을 지정한다. 기본 배포 파일은 `CODENAME_LOG_INTAKE_SOCKET=/run/codename/log-intake/worker.sock`을 사용한다. worker에는 gateway 계정의 UID를 `CODENAME_LOG_GATEWAY_UID` 또는 `CODENAME_GATEWAY_UID`로, gateway에는 worker 계정의 UID를 `CODENAME_LOG_WORKER_UID` 또는 `CODENAME_WORKER_UID`로 지정한다. 기본 디렉터리는 worker가 소유하고 gateway가 `codename-log-intake` 그룹으로 접근한다.
2. 노드는 기본으로 수집한다. 상한을 바꾸려면 [노드 설치 명령](node-install.md)의 설치 JSON에 `"WorkloadLogBytes": 값`을, 수동 구성에는 `CODENAME_AGENT_RUNTIME_CONFIG_JSON` 최상위에 `"workloadLogBytes": 값`을, 이미 설치한 노드에는 `session.json`의 `WorkloadLogBytes`를 지정한다. 위 표의 범위를 따른다. 잘못된 상한이나 스풀 오류가 발생해도 작업 수신은 계속한다.
3. 변경한 역할과 에이전트를 다시 시작한다. 에이전트는 서명된 `EnsureRevision`을 성공적으로 적용하고 저널에 기록한 컨테이너를 찾는다. 기능 도입 전에 만든 저널에는 앱·서비스 정보가 없으므로 다음 배포로 정보가 기록된 뒤부터 수집한다. 자동 수집에는 `CODENAME_LOG_SOURCES_FILE`이나 수동 로그 소켓이 필요 없다.

## 조회

[CLI 연결 설정](cli.md#연결-설정)에서 서버와 자격, 조직·프로젝트·환경을 설정한 뒤 `APP_ID`에 앱 UUID를 넣는다. `web`은 앱에 선언한 서비스 이름으로 바꾼다.

```sh
codename app logs "$APP_ID" --service web --limit 100 -o json
codename app logs "$APP_ID" --service web --limit 100 --cursor "$CURSOR" -o json
codename app logs "$APP_ID" --service web --follow
```

- REST 경로는 `GET /api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/logs?service=web&limit=100`이다. 기본 조회 범위는 최근 15분, 한 번에 지정할 수 있는 시간 범위는 최대 24시간이다. RFC 3339 형식의 `from`은 포함하고 `until`은 제외한다. 조회 가능한 이력은 관측 시각 기준 최근 7일이다.
- 일반 JSON은 `items`, 선택적 `gaps`, `cursor`, `truncated`를 반환한다. `truncated`가 참이면 원래 필터와 반환된 커서로 이어서 읽는다. 건수 상한, 누락 구간 64개 또는 응답 기한 때문에 요청한 수보다 적게 반환될 수 있다. 첫 조회에서 생략한 시간 조건은 다음 요청에서도 생략한다. 커서가 만료되면 HTTP 410 응답의 `firstAvailableCursor`에서 다시 시작한다.
- `--follow`는 NDJSON으로 출력한다. REST에서는 `Accept: application/x-ndjson`과 `follow=true`를 사용한다. 서버는 연결당 5분, 종료 레코드를 포함해 최대 1,000개로 제한한다. CLI는 `limit`·`deadline` 종료 시 마지막으로 출력한 커서부터 이어 읽는다. 중간에 끊긴 전송이나 `unavailable`은 오류로 표시된다.
- [MCP](mcp.md)의 `app_logs`는 JSON 페이지를 조회한다. 기본값은 100건, 최대 200건이다. 원래 인자에 반환된 `cursor`를 넣어 다음 페이지를 받는다.

예를 들어 앱이 표준 오류로 `retrying`을 출력하면 로그 본문은 다음 형태다. 예시에서는 커서를 생략했다.

```json
{"kind":"log","at":"2026-12-08T03:00:00.123456Z","service":"web","stream":"runtime","entry":{"untrusted":true,"source":"runtime","text":"[stderr] retrying","truncated":false}}
```

기존 API의 `stream`과 `entry.source`는 모두 `runtime`이다. 본문의 `[stdout]`과 `[stderr]`가 출력 경로를 구분한다. 자동 수집 로그는 앱·서비스에 귀속되며 작업이나 릴리스 ID를 기록하지 않는다. `--release-ref` 필터를 지정하면 이 로그가 조회되지 않는다. `at`은 Docker가 기록한 시각이다. 에이전트는 나노초 단위로 재개 시점을 기록하고 PostgreSQL은 마이크로초 단위로 저장한다. 서로 다른 컨테이너의 시각이 겹칠 수 있으므로 다음 페이지는 커서로 찾는다.

## 재연결과 저장 한계

- 스풀 상한에는 원자적 교체에 쓰는 임시 파일도 포함된다. 한 스냅샷의 크기는 설정값의 절반 이하다. 기본 4 MiB 설정에서는 최대 2 MiB이며 재개 위치와 각 줄의 메타데이터도 이 공간을 쓴다. 연결이 끊긴 동안 보관할 수 있는 시간은 앱의 출력 빈도와 줄 길이에 따라 달라진다.
- 에이전트는 약 2초마다 저널을 확인한다. 교체를 검증하는 동안 이전 컨테이너도 추적하며, 은퇴한 인스턴스의 추적을 중단한다. worker는 현재 배치된 Docker 앱·서비스를 최대 256개까지 찾고, 게이트웨이가 약 5초마다 한 원천씩 돌아가며 전송 허가를 요청한다. 서비스가 많거나 로그량이 크면 전송 지연과 스풀 사용량이 늘어난다.
- 게이트웨이 연결이 끊겨도 실행 중인 에이전트는 계속 수집한다. 에이전트가 재시작하면 컨테이너 ID와 출력 경로별로 마지막 시각과 그 시각에 읽은 줄 수를 사용해 겹치는 구간을 건너뛴다. 스풀마다 최근 출력 경로 32개의 재개 위치를 로그와 같은 스냅샷에 기록한다. 수신 확인 후에도 위치가 유지된다. 서버는 원천과 오프셋으로 이미 저장한 전송분을 판별한다.
- Docker의 시작 시각은 두 출력 경로에 공통으로 적용된다. 한쪽의 재개 위치만 있으면 다른 쪽의 첫 줄이 앞선 시각에 기록됐을 수 있으므로 남아 있는 로그 전체를 요청하고, 이미 받은 쪽은 저장한 시각과 줄 수로 걸러낸다. 새 로그를 저장하지 못하고 연결이 계속 끝나면 재접속 간격을 기본 2초에서 최대 30초까지 늘린다. 새 로그를 저장한 뒤에는 기본 간격으로 돌아간다.
- 저널 옆 `workload-logs/<epoch>/spool`에는 에이전트·앱·서비스별로 한 개의 스풀이 있다. 한도를 넘으면 오래된 미확인 로그부터 지운다. 서버는 유실 구간 양옆 로그의 앱·서비스·작업 범위가 일치할 때 `spool-limit` 구간을 표시한다. 첫 전송 전에 용량이 넘치면 첫 줄과 최신 줄이 함께 들어가는 한 첫 줄을 확인 응답까지 보존한다. 첫 줄도 넣을 수 없거나 양쪽 범위를 확인할 수 없으면 조회 결과에 유실이 표시되지 않을 수 있다.
- 첫 줄을 따로 보관하는 동안에만 스냅샷 형식이 `CNSPOOL3`이다. 첫 줄의 확인 응답을 받으면 기존 `CNSPOOL2`로 돌아간다. 구버전으로 내리기 전에 전송과 확인 응답을 마친다. 새 버전은 두 기존 형식도 읽는다.
- 은퇴한 원천의 디렉터리도 이후 같은 원천이 사용할 오프셋을 보존한다. 디렉터리를 임의로 지우면 서버의 오프셋과 맞지 않을 수 있다. 설정값은 노드 전체의 저장 상한이 아니므로 원천 수에 맞춰 디스크 여유를 확보한다.
- Docker에 남아 있는 로그만 다시 읽을 수 있다. 컨테이너 삭제, 로그 회전, 노드 시계 역행이나 동일 시각 기록 일부의 소실로 생긴 누락은 스풀이 감지하지 못할 수 있다. TTY는 두 출력 경로가 합쳐져 수집 대상에서 제외한다. 시각을 읽을 수 없는 줄은 건너뛰고 1 MiB보다 큰 프레임은 거부한다.
- 에이전트는 각 줄의 앞 16 KiB까지 처리하고 제어 문자와 감지한 자격 정보를 걸러낸 뒤 접두어를 포함해 최대 4 KiB를 스풀에 쓴다. 줄 전체가 가려질 수도 있다. 앱에서 비밀을 기록하지 말고 출력 내용을 비신뢰 데이터로 다룬다.

## Docker 공식 문서

| 공식 문서 | 구현에 적용한 내용 |
| --- | --- |
| 컨테이너 로그 조회<br>`https://docs.docker.com/reference/api/engine/version/v1.57/operations/ContainerLogs/` | `GET /containers/{id}/logs`에서 `stdout`, `stderr`, `timestamps`, `follow`를 켜고 재연결 시 `since`를 지정한다. |
| Engine의 스트림 형식<br>`https://docs.docker.com/reference/api/engine/version/v1.57/operations/ContainerAttach/` | TTY를 끈 경우 8바이트 헤더로 출력 경로와 페이로드 크기를 전달한다. |
| Docker CLI 로그 옵션<br>`https://docs.docker.com/reference/cli/docker/container/logs/` | RFC3339Nano 타임스탬프와 초·나노초 단위의 시작 시각을 설명한다. |
| 이중 로깅<br>`https://docs.docker.com/engine/logging/dual-logging/` | Engine API의 드라이버 안내는 `json-file`과 `journald`를 명시한다. 이중 로깅 문서에는 `local` 읽기 지원 및 원격 드라이버의 로컬 캐시 조건도 나온다. |

실제 노드에서 `docker logs --timestamps <컨테이너 ID>`로 읽을 수 있는지 확인한다. 원격 드라이버의 캐시가 꺼져 있으면 조회가 지원되지 않을 수 있다.
