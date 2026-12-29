# 서버 연결과 자원 관측

조직의 서버 목록과 기본 상세 조회는 같은 시점에 같은 현재 상태를 보여준다. 두 요청 사이에 새 하트비트가 도착하거나 리스가 끝나면 결과가 달라질 수 있다. [English](en/fleet-observability.md)

## 최근 한 시간 확인하기

콘솔의 **서버·클러스터**에서 서버를 열고 **자원 사용 추이**를 확인한다. 창을 닫은 동안에도 제어면에서 서명된 하트비트를 처리한다. 최근 15분, 30분, 1시간은 한 번 받은 자료로 전환한다. 새 표본을 받으려면 상세 화면을 새로고침한다. **분별 관측값**을 펼치면 시각과 수치, 공백 사유를 최근 순으로 읽을 수 있다.

```sh
codename server list --org-id "$ORG_ID" -o json
codename server show "$SERVER_ID" --org-id "$ORG_ID" --include-metrics-history -o json
```

현재 서버를 읽을 권한이 있어야 한다. `GET /api/v1/organizations/{orgId}/servers/{serverId}?includeMetricsHistory=true`로 요청할 때만 `status.metricsHistory`를 받는다. 목록과 옵션 없는 `server show`는 기존 응답을 유지한다. 구버전 API가 이 옵션을 거부하면 콘솔은 기본 조회를 한 번 시도한다. 이전 CLI에서는 옵션을 빼고 조회한다.

| 표시 또는 필드 | 읽는 법 |
| --- | --- |
| `windowEnd`, `points[].minute` | 제어면 DB의 수신 시각으로 나눈 UTC 분이다. 다음 분의 시작인 `windowEnd`는 제외한다. 현재 분은 수집 중이다. 콘솔은 기기의 현지 시각으로 표시한다. |
| `sample`, `lastObservedAt` | 매분 마지막 유효 표본과 보관 중인 마지막 정상 수집 시각이다. 마지막 관측이 한 시간보다 오래됐을 수 있다. 시각만으로 현재 연결을 판단하지 않는다. |
| 공백, `hadGap` | 항목이나 표본이 없는 분은 불명이다. 표본이 있어도 같은 분에 수집 누락이나 30초 이상 수신 공백을 확인하면 표시한다. 누락된 항목은 직전 값으로 채우지 않는다. |
| `clockAnomaly` | 같은 세션에서 수집 시각이 역행하거나 허용 범위를 벗어난 경우 등이다. 해당 표본은 제외한다. 앞서 정상적으로 받은 같은 분의 값은 남을 수 있다. |
| `sessionChanged`, `previousSession` | 세션 전환이 확인된 분과 이전 세션에서 수집한 표본을 구분한다. 재접속 후 첫 CPU 구간과 네트워크 누적값을 이어서 계산하지 않는다. |

막대는 각 지표에서 선택 기간에 관측한 최댓값을 기준으로 그린다. 짧은 바닥 막대는 측정한 0이고 빗금은 불명이다. 분당 마지막 표본을 사용하므로 표본 사이의 짧은 부하 급증은 드러나지 않을 수 있다. **마지막 값**은 이 구간에서 가장 최근에 읽은 값이다. 실시간 상태는 위의 **자원**과 **연결**을 확인한다.

서버당 고정된 60개 슬롯을 모든 역할과 세션이 함께 쓴다. 한 슬롯에는 한 표본만 남고 다음 시간 같은 분에 덮어쓴다. 저장한 원시 하트비트를 다시 읽거나 에이전트에 별도 요청을 보내지 않는다. 현재 선택된 에이전트와 대상, 조직, 신뢰·등록 세대가 일치하는 기록만 조회한다. 연결이 끊겨도 유효한 인증서와 승인 상태가 유지되면 과거 기록을 읽을 수 있다. 격리·폐기 또는 승인 철회 시에는 제공하지 않는다.

## 연결 상태 읽기

| `status.phase` | 판단 기준 |
| --- | --- |
| `Pending` | 현재 신뢰 세대에 승인된 유효 에이전트가 없다. 등록 전이거나 승인을 기다리는 경우, 승인이 철회된 경우가 포함된다. |
| `Unknown` | 승인됐지만 아직 검증된 하트비트가 없거나 새 세션의 첫 하트비트를 기다린다. |
| `Ready` | 승인된 에이전트의 현재 세션에서 유효한 서명 하트비트를 받았고 관측 리스와 세션이 모두 살아 있다. |
| `Lost` | 하트비트를 받았던 세션이 닫혔거나 리스·세션·인증서가 만료되는 등 현재 연결의 근거를 잃었다. |
| `Degraded` | 연결 중이거나 확인 중인 서버가 격리 규칙을 충족하지 않는다. `conditions`에 `IsolationDegraded`가 남는다. 미승인 또는 연결 상실과 겹치면 `Pending` 또는 `Lost`를 우선한다. |
| `Decommissioned` | 서버가 폐기됐다. 다른 상태와 관측값보다 우선한다. |

- `Ready`는 에이전트 연결에만 해당한다. 앱의 준비 여부, 데이터 경로 통신, 배치 여유량은 별도로 확인한다. 하트비트로 확인하지 않은 서버 사양의 `observedGeneration`은 0으로 유지한다.
- 정상 세션은 15초마다 하트비트를 보내며 작업 시 더 자주 보낼 수 있다. DB의 문장 시작 시각 기준으로 수신 후 30초 미만이어야 한다. 세션 유효 시간은 30초이며 관측 리스는 최대 25초다. 정상 종료 시 즉시 연결 근거가 사라진다. 갑작스러운 통신 중단은 리스가 끝날 때까지 반영되지 않을 수 있다.
- 조직·대상·에이전트 및 등록·신뢰 세대가 일치해야 한다. 최신 활성 인증서의 유효 기간과 취소 여부를 확인하며 격리된 신원은 연결로 인정하지 않는다. 여러 역할이 같은 서버에 등록됐다면 연결 중인 에이전트를 우선하고 마지막 접촉이 가장 최근인 한 대만 선택한다. 다른 역할의 표본을 섞거나 합산하지 않는다.
- `status.lastSeenAt`은 제어면의 하트비트 수신 시각이다. 종료 후에는 같은 등록 세대에 마지막으로 서명 검증한 저널 증명 시각을 참조한다. 기존 에이전트·서버에 기록된 마지막 접촉 시각을 표시할 수도 있다. 과거 시각만으로 `Ready`를 판정하지 않는다.

## 최신 표본 읽기

Linux 서버 에이전트는 `server-metrics-v1`을 협상한 세션에서만 10초마다 수집한다. 수집은 리스 갱신과 독립적으로 실행한다. 표본은 서명된 `Heartbeat.server_metrics`에 실려 다음 하트비트와 함께 전달된다. 클러스터 커넥터는 대상에서 제외한다.

| `status.metrics` 필드 | 단위와 산출 방법 |
| --- | --- |
| `observedAt` | 수집을 시작한 시각을 서명된 제어면 시계에 맞춰 UTC로 표시한다. 같은 표본을 다시 보내도 수집 시각은 유지된다. |
| `cpuMillicores` | 최근 두 표본 사이의 평균 CPU 사용량이다. 논리 CPU 하나를 계속 사용하면 1000이다. `/proc/stat` 집계 행에서 user, nice, system, irq, softirq 증가량의 합을 첫 8개 항목 증가량의 합으로 나눈 뒤, 표시된 논리 CPU 수와 1000을 곱해 반올림한다. |
| `memoryBytes` | `/proc/meminfo`의 `(MemTotal - MemAvailable) × 1024`로 계산한 사용량 추정치다. 커널의 회수 가능 메모리 추정에 따라 달라진다. |
| `diskBytes` | 에이전트에서 보이는 `/` 파일시스템의 사용량이다. `statfs`의 `(f_blocks - f_bfree) × f_frsize`를 쓰며 `f_frsize`가 0인 경우 `f_bsize`를 사용한다. 예약된 미사용 블록은 사용량에 포함하지 않는다. |
| `networkRxBytes`, `networkTxBytes` | 추이를 요청한 상세 응답에서만 제공하는 누적 수신·송신 바이트다. `server-network-metrics-v1`도 협상하면 Linux `/proc/net/dev`에서 `lo`를 제외하고 각각 합산한다. |

네트워크 값은 초당 전송률이나 과금 기준으로 쓸 수 없다. 가상 장치가 겹쳐 같은 트래픽을 여러 번 셀 수 있으며 재시작이나 장치 변경으로 줄어들 수 있다. 인터페이스 이름, 주소와 통신 상대 정보는 전송하지 않는다. 입력이 128 KiB 또는 512개 장치를 넘거나, 형식이 잘못됐거나, 한쪽 합계라도 안전한 정수 범위(2⁵³−1)를 넘으면 두 값 모두 생략한다.

CPU 분자에서 idle, iowait, steal은 제외한다. guest와 guest_nice는 이미 user와 nice에 반영된다. 첫 표본, CPU 수 변경, 누적값 감소, 시간 증가량이 없는 구간에는 CPU를 생략한다. 커널은 일부 환경에서 iowait가 감소할 수 있다고 설명한다. [Linux 커널의 proc 문서](research/sources-fleet-observability.md#자료-1)와 [게스트 CPU 시간 집계 코드](research/sources-fleet-observability.md#자료-2)를 참고한다.

메모리 추정의 범위는 [커널의 meminfo 설명](research/sources-fleet-observability.md#자료-3)에 따른다. 디스크 블록과 가용량의 차이 및 계산 단위는 [statfs(2)](research/sources-fleet-observability.md#자료-4)와 [statvfs(3)](research/sources-fleet-observability.md#자료-5)에 설명되어 있다. 컨테이너에서 실행할 경우 proc과 루트 마운트가 호스트와 다른 범위를 보여줄 수 있다. 별도 마운트, 전체 물리 디스크 합계, cgroup 한도, 개별 서비스의 사용량은 이 값에서 추론할 수 없다.

## 운영 확인 순서

1. `Pending`이면 등록 승인과 철회 여부를 확인한다. `Unknown`이면 첫 하트비트가 도착할 시간을 두고 다시 조회한다. `Lost`이면 마지막 접촉 시각과 함께 에이전트 실행 상태, 게이트웨이 연결, 인증서 유효 기간을 확인한다.
2. 연결 중인데 `metrics`가 없으면 양쪽 버전의 기능 협상, 시계 동기화, 에이전트가 보는 proc 및 루트 마운트를 확인한다. 조회 시점에 수집 후 30초 이상 지난 표본은 생략한다. 수집 시각이 하트비트 수신 시각보다 5초를 초과해 앞서면 시간이 지나도 해당 하트비트의 표본을 표시하지 않는다. 일부 항목을 읽지 못하면 그 필드만 생략한다. 실제로 측정한 0은 그대로 표시한다.
3. 에이전트 체크포인트의 현재값은 최신 하트비트에만 연결한다. 표본 없는 하트비트가 오면 현재값을 비우고 같은 세션의 정상 관측 시각 하한은 보존한다. 이전 세션이나 낮은 순번의 표본으로 대체하지 않는다. 재접속 뒤 CPU는 두 번 측정해야 한다.
4. `0186_server_metric_minutes`까지 이관한 뒤 signer, 게이트웨이, API와 콘솔, 에이전트 순서로 갱신한다. 제어면 버전이 섞인 동안에는 에이전트 갱신을 미룬다. 기존 체크포인트에서 추이를 소급 생성하지 않는다. 구버전 에이전트는 협상한 기능에 따라 기존 자원 표본이나 연결 상태만 보낼 수 있다. 이관 전 백업은 해당 스키마를 지원하는 버전으로 먼저 복원한다. 시험용 Down은 분별 이력을 삭제한다.

## 운영 메트릭

제어면 역할(`gateway`, `worker`, `signer`, `api`)은 Prometheus 텍스트 형식(0.0.4)의 `/metrics`를 운영자 전용 경로로 노출할 수 있습니다. 기본값은 꺼짐이며, 역할 설정 파일(`/etc/codename/<역할>/server.json`)에 `MetricsAddress`를 지정한 역할에서만 수신을 시작합니다. `api` 역할은 설정 파일 대신 환경 변수 `CODENAME_METRICS_ADDRESS`로 같은 값을 받습니다. 내장 시계열 저장소는 없으므로 수집과 보관은 운영자의 Prometheus가 맡습니다.

```json
{
  "Installation": "<설치 UUID>",
  "DatabaseDSNFile": "/etc/codename/worker/worker.dsn",
  "MetricsAddress": "127.0.0.1:9466"
}
```

- 주소는 `IP:포트` 형식의 리터럴이어야 하며 루프백(`127.0.0.1`, `[::1]`)만 허용합니다. `0.0.0.0`, 사설·공인 주소, `localhost` 같은 호스트 이름이면 역할이 시작되지 않고 설정 오류로 종료합니다.
- 역할마다 포트를 따로 지정합니다. 예시는 gateway `9465`, worker `9466`, signer `9467`, api `9468`입니다.
- 이 경로를 관리 화면이나 앱 공개 경로로 전달하지 않습니다. 다른 호스트의 Prometheus가 읽어야 하면 SSH 터널이나 전용 계측망을 사용합니다.
- `GET`과 `HEAD`만 `/metrics`에서 응답하며 다른 경로는 404, 다른 메서드는 405입니다. 응답에는 조직·프로젝트·앱 이름, 비밀, 접속 문자열, 파일 경로가 들어가지 않습니다.

```console
$ curl -s http://127.0.0.1:9466/metrics
# HELP codename_build_info Build information for this control-plane role.
# TYPE codename_build_info gauge
codename_build_info{go_version="go1.27.5",revision="0123abc…",role="worker"} 1
```

| 지표 | 의미 |
| --- | --- |
| `codename_build_info{role,go_version,revision}` | 항상 1입니다. 빌드에 커밋 정보가 없으면 `revision`은 `unknown`입니다. |
| `codename_process_start_time_seconds` | 프로세스 시작 시각(Unix 초)입니다. 재시작 감지에 사용합니다. |
| `go_goroutines` | 현재 고루틴 수입니다. |
| `go_memstats_heap_alloc_bytes` | 사용 중인 힙 바이트입니다. |
| `codename_database_up` | 역할 자신의 데이터베이스 풀이 1초 안에 ping에 응답하면 1, 아니면 0입니다. 결과는 5초 동안 재사용하므로 잦은 수집이 풀에 부담을 주지 않습니다. 풀을 열기 전이나 데이터베이스 재연결 중에는 0입니다. |

지표를 읽지 못하는 것(수집 실패)은 역할이 정상인지와 별개로 봅니다. Prometheus의 `up{job="codename-worker"} == 0`은 수집 실패이며, 역할 상태는 서비스 관리자와 서버 목록의 `status.phase`로 확인합니다.

```yaml
scrape_configs:
  - job_name: codename-gateway
    static_configs: [{ targets: ["127.0.0.1:9465"] }]
  - job_name: codename-worker
    static_configs: [{ targets: ["127.0.0.1:9466"] }]
  - job_name: codename-signer
    static_configs: [{ targets: ["127.0.0.1:9467"] }]
  - job_name: codename-api
    static_configs: [{ targets: ["127.0.0.1:9468"] }]
```

환경 변수로 시작하는 경로 방식의 gateway·signer와 설치 도구가 만드는 역할 설정에는 아직 `MetricsAddress`가 없습니다.
