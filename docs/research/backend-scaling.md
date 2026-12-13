# 작업 목록과 디스패처 확장

한 조직에서 여러 프로젝트와 앱의 작업을 함께 조회하거나, 예약된 작업이 많지만 지금 처리할 작업이 드물 때의 PostgreSQL 비용을 측정했다. 기준은 `f3aa6166a897e181e0c887670c86d56f80019655`이다. 아래 처리량의 단위는 초당 **저장소 메서드 호출 수**다. 한 호출은 목록 한 페이지 또는 한 번의 조직 스캔이다.

## 로컬 실측

각 칸은 기준 → 변경 후 순서다. 시간은 24회 평균을 세 번 구한 뒤 중앙값을 취했다. 처리량과 Go 할당량도 각 실행에서 보고된 값의 중앙값이다.

| 조건 | 행 수 | 평균 시간(ms) | 호출/초 | SQL/호출 | Go 할당(B/호출) |
|---|---:|---:|---:|---:|---:|
| 작업 첫 페이지 | 1,000 | 2.899 → 2.454 | 345.0 → 407.5 | 5 → 5 | 110,816 → 110,818 |
| 작업 90% 지점 | 1,000 | 2.056 → 2.558 | 486.4 → 390.9 | 5 → 5 | 110,720 → 110,723 |
| 작업 첫 페이지 | 20,000 | 23.482 → 2.401 | 42.59 → 416.4 | 5 → 5 | 110,721 → 110,720 |
| 작업 90% 지점 | 20,000 | 9.903 → 2.411 | 101.0 → 414.7 | 5 → 5 | 110,721 → 110,720 |
| 기한이 된 조직 없음 | 1,000 | 1.255 → 0.643 | 797.0 → 1,556 | 4 → 4 | 2,072 → 2,072 |
| 기한이 된 조직 없음 | 20,000 | 11.139 → 0.609 | 89.77 → 1,641 | 4 → 4 | 2,072 → 2,072 |
| 한 조직에 미래 예약만 있음 | 1,000 | 4.076 → 3.665 | 245.3 → 272.8 | 6 → 6 | 3,400 → 3,400 |
| 한 조직에 미래 예약만 있음 | 20,000 | 17.992 → 3.456 | 55.58 → 289.3 | 6 → 6 | 3,402 → 3,402 |
| 한 조직에서 64건 선택 | 1,000 | 3.414 → 3.370 | 292.9 → 296.7 | 6 → 6 | 10,336 → 10,336 |
| 한 조직에서 64건 선택 | 20,000 | 3.829 → 4.039 | 261.2 → 247.6 | 6 → 6 | 10,335 → 10,335 |

2만 건에서 첫 페이지 처리량은 약 9.8배, 깊은 페이지는 4.1배가 됐다. 기한이 된 조직이 없는 스캔은 18.3배, 전부 미래 예약인 스캔은 5.2배가 됐다. 반면 1천 건의 깊은 페이지는 0.502ms, 2만 건 중 이미 준비된 64건을 고르는 스캔은 0.210ms 더 걸렸다. 준비된 행이 충분하면 기존 쿼리도 64건에서 멈출 수 있었다. 공유 호스트에서 짧게 잰 결과라 작은 차이의 원인이나 변동 범위는 확정할 수 없다.

### 통합 후 재측정

서버 관측과 알림을 포함한 `9104d50a`에서 이관 0162까지 적용하고 같은 24회씩 세 번 측정했다. 아래는 각 조건에서 호출 한 번에 걸린 평균 시간의 중앙값이다. 실험별로 동시 실행 중인 다른 프로세스가 달라 작은 차이는 재현성 확인에만 사용한다.

| 행 수 | 첫 페이지 | 90% 지점 | 기한이 된 조직 없음 | 미래 예약만 있음 | 준비된 64건 선택 |
|---|---:|---:|---:|---:|---:|
| 1,000 | 2.425ms | 2.665ms | 0.661ms | 3.213ms | 3.291ms |
| 20,000 | 2.433ms | 2.560ms | 0.725ms | 3.286ms | 3.909ms |

호출당 SQL 실행은 각 열 순서로 5회, 5회, 4회, 6회, 6회였다.

### 조건과 메모리 범위

- Linux amd64, Xeon Gold 6146, Go 1.27.4, `GOMAXPROCS=2`, PostgreSQL 18.7의 로컬 Docker 컨테이너 한 개, 기본 `plan_cache_mode=auto`로 측정했다. API와 worker 역할에 각각 pgx 연결 한 개를 쓰고 순차 호출했다. 매 경우 한 번 예열했다. [PostgreSQL의 준비된 문장 실행 계획 선택](https://www.postgresql.org/docs/18/sql-prepare.html)을 그대로 사용했다.
- 표의 행 수만큼 `operations`, `dispatch_organizations`, `outbox` 각각에 합성 데이터를 넣고 `ANALYZE`했다. 부모 행과 외래 키 검사는 합성 데이터 적재 때만 생략했다. 읽을 때는 역할별 RLS를 적용했다. 작업과 발행 대기는 한 조직에 모았다. 8개 프로젝트, 32개 환경, 128개 앱 ID에 작업을 분산했고 최대 1,024건이 같은 시각을 공유한다. 모든 작업은 `Queued`이고 별도의 대상 필터는 없다.
- [목록 조회](../../internal/adapters/postgres/history.go)는 기본 페이지 50건과 다음 페이지 확인용 1건을 읽는다. 90% 지점의 커서는 측정 전에 구했다. 조회 자체는 `OFFSET`을 쓰지 않는다. [REST 페이지](../../internal/cp/rest/hierarchy.go)는 최대 100건이므로 조직당 최대 101건을 반환받는다. 프로젝트를 지정하면 부모 확인 SQL이 한 번 늘어난다. 여러 조직을 합쳐 보는 요청에서는 [조직별 인가와 조회](../../internal/cp/rest/history.go)가 반복된다.
- [스캔](../../internal/adapters/postgres/dispatch.go)은 모든 조직의 기한이 하루 뒤인 경우, 조직 하나만 기한이 됐으나 발행은 전부 하루 뒤인 경우, 그중 100건이 준비된 경우로 나눴다. 같은 조직을 반복 측정하려고 재검사 간격을 1µs로 지정했다. 발행과 소비는 측정에서 제외했다.
- pgx 추적으로 `BEGIN`·범위 설정·조회·`COMMIT`을 포함한 호출 수를 검사했다. 연결 초기화와 반환 시 세션 청소, HTTP, 인가, 서명, 실제 앱·노드 실행 비용은 제외했다. 반환 슬라이스의 길이와 용량은 목록 51건, 스캔 0건 또는 64건으로 검증했다. Go 할당량은 호출 중 할당한 바이트 합계다. 프로세스 최대 RSS, PostgreSQL 버퍼 사용량이나 임의 길이 문자열을 포함한 메모리 상한은 측정하지 않았다.

## 쿼리와 트랜잭션

[작업 목록 SQL](../../db/queries/history.sql)은 조직을 고정하고 `created_at DESC, id DESC`로 정렬한다. 기존 인덱스는 시각 앞에 프로젝트·환경이나 대상 ID가 있어 조직 전체를 바로 이 순서로 읽을 수 없었다. `operations_org_history (org_id, created_at DESC, id DESC)`를 추가했다. [정렬과 LIMIT을 함께 처리하는 B-tree](https://www.postgresql.org/docs/18/indexes-ordering.html)는 필요한 행을 얻으면 탐색을 끝낼 수 있다.

커서와 같은 시각의 후보와 더 오래된 후보를 나눠 각각 페이지 크기로 제한한 후 합쳐 정렬한다. 시각과 ID가 모두 같으면 커서 조직보다 작은 조직만 남긴다. `from`은 포함하고 `until`은 제외한다. [시각의 최소 단위 1µs](https://www.postgresql.org/docs/18/datatype-datetime.html)와 [NULL을 건너뛰는 LEAST·GREATEST](https://www.postgresql.org/docs/18/functions-conditional.html)를 이용해 상·하한을 인덱스 조건에 넣었다. 읽기는 이전과 같이 조직별 읽기 전용 `REPEATABLE READ` 트랜잭션에서 이뤄진다. 선택도가 낮은 상태·노드 필터는 일치하는 페이지를 찾기까지 더 많은 행을 검토할 수 있다.

[디스패처 SQL](../../db/queries/queue.sql)은 기한과 공개 시각을 [문장 시작 시각](https://www.postgresql.org/docs/18/functions-datetime.html#FUNCTIONS-DATETIME-CURRENT)으로 판정한다. [행마다 변할 수 있는 VOLATILE 함수와 인덱스 조건](https://www.postgresql.org/docs/18/xfunc-volatility.html)의 제약을 피해서 기존 `dispatch_due`와 `outbox_pending`으로 미래 행을 건너뛴다. 문장 실행 중 기한이 된 행은 다음 스캔에서 보일 수 있다. 다음 검사 시각을 기록하거나 개별 발행 직전에 가시성을 다시 확인할 때는 `clock_timestamp()`를 유지했다.

[통합 시험](../../test/integration/postgres/backend_scaling_test.go)은 4,096개 작업으로 범용 계획을 강제하고 실제 생성 SQL의 `EXPLAIN (ANALYZE, BUFFERS)`를 확인한다. 51건을 반환할 때 해당 인덱스의 출력 행과 필터로 제외된 행의 합은 첫 페이지 51건, 깊은 페이지 53건이었다. 두 대기 인덱스에서 미래 행만 남은 경우 같은 방식으로 센 행 수는 0이었다. 이 수치는 디스크 페이지 읽기 수와 다르다. 시간에 대한 합격선을 두지 않는다.

## 재현

저장소 루트에서 실행한다. 로컬 Docker와 저장소에서 고정한 PostgreSQL 이미지, Go 도구 체인과 의존성이 필요하다. 벤치마크는 매번 전용 컨테이너에 초기 스키마를 적용한다. 기준 소스는 임시 디렉터리에 풀고 동일한 벤치마크 파일만 복사한다.

```bash
set -euo pipefail
export GOMAXPROCS=2 GOFLAGS=-p=2 CODENAME_TEST_POSTGRES=1 TESTCONTAINERS_RYUK_DISABLED=true
unset CN_TEST_PG_TEMPLATE_DSN
before=$(mktemp -d)
trap 'rm -rf -- "$before"' EXIT
git archive f3aa6166a897e181e0c887670c86d56f80019655 | tar -x -C "$before"
bench=internal/adapters/postgres/scaling_benchmark_test.go
cp "$bench" "$before/$bench"
for source in "$before" "$PWD"; do
    go -C "$source" test -tags=integration -run '^$' -bench '^BenchmarkBackendScaling$' \
        -benchtime=24x -count=3 ./internal/adapters/postgres
done
CN_TEST_GOOSE="$(scripts/lab/install-tool goose)" go test -tags=integration \
    -run '^TestBackendScaling$' -v -count=1 ./test/integration/postgres
```

## 수평 확장 운용

1. **색인 이관을 먼저 확인한다.** `operation_history_index`는 [CREATE INDEX CONCURRENTLY](https://www.postgresql.org/docs/18/sql-createindex.html#SQL-CREATEINDEX-CONCURRENTLY)를 트랜잭션 밖에서 실행한다. 추가 디스크와 쓰기 비용, 오래 열린 트랜잭션의 영향을 확인한다. 생성이 중단되면 [기존 이관 재시도 절차](../../test/integration/postgres/README.md)를 따른다. 통합 시험은 Down과 재적용, 무효 인덱스와 겹치는 이관도 검사한다.
2. **대기 원인을 구분한다.** 조직별로 공개 시각이 지난 미발행 건수와 가장 오래된 대기 시간, River 대기·실행·재시도 수, DB 연결 대기와 잠금 대기를 함께 비교한다. 발행 이후 적체가 크면 스캐너 추가 효과가 작다. DB가 포화되면 유입과 소비 동시성을 먼저 조절하고 한 번에 한 워커씩 시험한다.
3. **역할과 연결 예산을 분리한다.** [제품 워커](../../internal/cp/bootstrap/worker.go)의 주 풀은 프로세스당 최대 8개 연결을 사용한다. 워커가 N개면 주 풀의 설정 상한은 8N개다. 다른 역할과 별도 풀, 관리용 여유를 더해 계산한다. [River 설정](../../internal/adapters/queue/river.go)은 LISTEN용 연결이 필요하고 활성 큐별 동시 실행 기본값은 1이다. 같은 설치의 DB를 공유하되 워커별 실행 주체와 [역할별 소켓 소유권](../../deploy/roles/README.md)을 확인한다. 같은 호스트에서 같은 수신 경로를 여러 프로세스에 배정하지 않는다.
4. **순서와 재시도 경계를 유지한다.** 조직은 `next_check_at, org_id` 순으로 하나씩 선택하고 [FOR UPDATE SKIP LOCKED](https://www.postgresql.org/docs/18/sql-select.html#SQL-FOR-UPDATE-SHARE)로 다른 스캐너가 잡은 행을 건너뛴다. 먼저 재검사 커서를 커밋하고 조직당 `visible_at, id` 순서로 최대 64건을 넘긴다. [제품의 기본 재검사 간격](../../internal/cp/bootstrap/product_worker.go)은 250ms이며 새 요청이 커서를 앞당길 수 있다. 발행은 건별로 잠금을 다시 잡고 [River 삽입과 발행 표시를 함께 커밋](https://riverqueue.com/docs/transactional-enqueueing)한다. 통합 시험은 삽입 직후 실패하면 두 쓰기가 모두 롤백되고, 같은 요청을 다시 보내도 발행 기록과 작업이 각 한 건임을 확인한다. 외부 작업 자체의 재시도에는 별도의 멱등성이 필요하다.
5. **부하가 치우친 조직을 따로 본다.** 64건은 선택 상한이다. [워커](../../internal/cp/worker/worker.go)는 수신함을 검증한 뒤 기한을 점검하고 순차 발행한다. 수신함이 계속 채워지거나 한 건의 발행이 느리면 다음 조직이 밀릴 수 있다. 잠금 건너뛰기만으로 엄격한 공정성이나 완료 순서가 보장되지는 않는다. 실제 복제본 수에 따른 처리량과 장기 적체 해소 시간은 이번 단일 호출자 시험 범위 밖이다.

## 배포와 주기 작업의 분리

[River 소비자](../../internal/adapters/queue/river.go)는 GitHub 폴링, 웹훅 처리·보존, 레지스트리 정리 중 하나라도 설정하면 `supply-periodic` 큐를 추가한다. 프로세스마다 이 큐에서 한 건씩 처리한다. 배포 단계는 기본 큐에 남는다. 주기 작업끼리는 여전히 대기할 수 있고 DB 연결도 공유한다. 여러 프로세스의 전역 동시 실행 수를 한 개로 제한하지 않는다.

기존 작업 종류와 주기별 중복 억제, 시작 시 예약을 유지한다. 구버전이 이미 기본 큐에 넣은 주기 작업은 그 큐에 남는다. 버전을 혼용하는 동안 기존 작업이나 구버전이 발행한 작업은 배포와 같은 실행 자리를 쓸 수 있다.

[GitHub의 REST API 권장 사항](https://docs.github.com/en/rest/using-the-rest-api/best-practices-for-using-the-rest-api)에 맞춰 [브랜치 조회](../../internal/cp/worker/supply/poll.go)는 순차 실행과 ETag를 유지한다. 같은 주기 안에서 중복된 브랜치는 한 번만 조회한다. 취소 시 다음 브랜치 조회를 시작하지 않고 다음 주기에 그 위치부터 재개한다. 재개 위치는 프로세스를 재시작하면 초기화된다. 정상 상태에서도 조회 시간의 합이 1분을 초과할 수 있다.

[실제 River 회귀 시험](../../test/integration/queue/periodic_release_test.go)은 GitHub 조회를 의도적으로 멈춘 뒤 같은 프로세스에서 일반 작업을 발행한다. 기존 기본 동시성 1에서는 5초가 지나도 핸들러가 호출되지 않았다. 변경 후에는 조회를 풀기 전에 작업이 전달된다. 이 시험은 순서를 확인하며 배포 시간의 상한을 보장하지 않는다.

## 장기 Git 빌드와 다른 앱의 배포

[River의 다중 큐 설정](https://riverqueue.com/docs/multiple-queues)을 사용한다. 기본 동시성이 1인 일반 워커는 `git-build`와 기본 큐에 각각 실행 자리 하나를 둔다. 백업 전용·공급자 전용 워커는 빌드 큐를 소비하지 않는다. [발행 시점의 조회](../../db/queries/queue.sql)는 적용된 앱 배포 계획의 첫 단계이고 승인한 소스에 Git 설정이 있을 때만 빌드 큐를 고른다. OCI 이미지 배포, 빌드 뒤의 릴리스 단계와 롤백은 기본 큐를 쓴다. 기존 단계 종류와 멱등 키는 그대로다. 실제 실행 전에 워커가 승인과 풀 할당을 다시 확인한다.

[실제 River와 PostgreSQL 시험](../../test/integration/queue/build_dispatch_test.go)에서 Git 작업이 하나뿐인 풀 슬롯을 잡고 대기하는 동안 독립적인 OCI 배포와 롤백을 발행했다. 기존 워커는 5초가 지나도 다음 작업을 받지 못했다. 큐를 분리한 후 두 작업 모두 슬롯을 반환하기 전에 핸들러까지 도착했다. 빌더가 이미지를 만드는 과정은 대기 신호로 대체했다.

[풀 슬롯](../../internal/adapters/postgres/build_pool.go)은 빌드마다 전용 PostgreSQL 세션 하나를 사용한다. 워커 풀에서 분리한 연결로 세션 잠금을 유지하며 빌드 대기 중에는 트랜잭션을 열어 두지 않는다. 큐 분리는 같은 프로세스 안에서 작업 종류 사이의 대기를 줄인다. DB가 고갈되거나 한 빌드 풀에 요청이 몰릴 때의 처리량은 별도로 측정해야 한다.

업그레이드할 때 새 일반 워커가 `git-build`와 `supply-periodic`을 소비하는지 확인한다. 롤백 전에는 새 작업 발행을 멈추고 두 큐의 실행·대기·예약·재시도 작업을 확인한다. 구버전 워커만 남으면 두 큐의 미완료 작업은 새 버전 소비자가 다시 기동할 때까지 대기한다.
