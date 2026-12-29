# 컨트롤 플레인 복구 리허설과 운영 전환

이 절차는 컨트롤 플레인 관리 DB와 아카이브에 담긴 설치 키를 대상으로 한다. [앱 DB와 볼륨 백업·복원](data-workloads.md)과 외부 레지스트리 보존은 각각 확인한다. [역할별 운영 문서](../deploy/roles/README.md#cp-복원-대상-확인)에서 입력 파일 형식과 권한을 확인한다.

## 시작 전

1. `codename backup list -o json`과 `codename backup show "$BACKUP" -o json`에서 검증 결과를 확인한다. 생성 작업의 성공만으로 복원 여부를 판단하지 않는다. 작업 ID, 백업 시각과 검증 시각, 아카이브 SHA-256, 설치 UUID와 호환되는 릴리스 버전을 기록한다.
2. 복원 바이너리의 이관 번호 집합이 백업과 일치해야 한다. `E-REQ-006`과 호환성 안내가 나오면 백업을 생성한 릴리스로 복원하고 잠금 해제 뒤 지원되는 순서로 갱신한다. 백업 생성 시 기본 상한 32 GiB를 변경했다면 검증·복원·체크포인트 키 복원에도 같은 `--max-bytes` 값을 쓴다.
3. 복구 키트, 백업 읽기 구성과 독립 보관한 체크포인트 끝 항목을 준비한다. 파일 내용은 작업 기록에 남기지 않는다. 복원 DSN과 로그인 교체용 DBA DSN이 **같은 빈 격리 DB**를 가리키는지 확인한다. 로그인은 클러스터 전체에 영향을 주므로 운영 클러스터와 분리한다.

## 격리된 리허설

**`--drill`을 지정해도 DB와 파일에 실제로 쓰고 로그인을 교체한다.** 복원한 역할과 운영 노드·공급자의 연결을 차단한다. 아래 예시는 설치 키를 포함한 백업에 사용한다. 로컬 root 환경에서 변수를 지정하며 `PG_RESTORE`는 절대 경로, `EMPTY_KEYS`는 비어 있는 전용 디렉터리다.

```bash
export CODENAME_INSTALLATION_ID="$INSTALLATION"
codename-server restore --drill --from "$ARCHIVE_SHA256" \
  --recovery-kit "$KIT" --storage-file "$STORAGE" \
  --dsn-file "$RESTORE_DSN" --db-logins-file "$LOGINS" \
  --postgres-tool "$PG_RESTORE" --scratch "$SCRATCH" \
  --keys-dir "$EMPTY_KEYS" --key-api-uid "$API_UID" --worker-uid "$WORKER_UID"
```

성공 응답의 `databaseCredentials` 디렉터리를 `CREDENTIALS`에 지정한다. 복구 도구에는 새 복구 역할의 DSN 경로를 지정한다.

```bash
export CODENAME_RECOVERY_DATABASE_DSN_FILE="$CREDENTIALS/recovery.dsn"
codename-server restore status
```

| 중단 지점 | 재개 방법 |
|---|---|
| 로그인 교체 시작 전 | 실패 원인을 확인하고 빈 격리 DB와 새 빈 키 디렉터리에서 복원을 다시 시작한다. |
| `staged database credentials` 출력 이후 | 표시된 디렉터리를 보존한다. DBA와 로그인 전환 상태를 대조한 뒤 같은 릴리스에서 복구 상태를 조회한다. |
| 체크포인트 검증 대기 | 읽기 구성과 목적지 접근을 복구하고 `restore continue --recovery-kit`으로 다시 확인한다. 독립 보관한 끝 항목은 `--checkpoint-head`로 대조한다. |
| 노드·공급자 대기 | 각 대상의 실제 상태와 복구 기록을 확인한다. 결과 불명의 공급자 재발급은 [수동 인계 절차](../deploy/roles/README.md#cp-복원-대상-확인)를 따른다. |

리허설 기록에는 소요 시간과 확인된 마지막 데이터 시각, 미확인 대상을 남긴다. 격리 DB에서 상태 조회까지 성공한 시각과 실제 서비스를 되살린 시각을 따로 기록한다. 리허설을 마치기 위해 운영 CP 정지 확인을 제출하지 않는다.

## 실제 전환 시 확인할 사항

- 운영 전환에서는 별도 격리 대상에 `--drill`을 빼고 시작한다. 단계마다 `codename-server restore status`로 남은 대상을 확인하고 [체크포인트 검증과 세대 전환](../deploy/roles/README.md#cp-복원-대상-확인) 순서를 따른다. 이전 CP가 실제로 정지한 뒤에만 해당 확인을 제출한다.
- 새 세대에서 관리자 MFA와 역할별 연결을 확인한 뒤 잠금을 해제한다. 워커가 복원 전 취소 요청을 정산한다. 효과가 불명확해 `Held`로 남은 작업은 `codename operation show "$OPERATION" -o json`으로 조회하고 노드·공급자 측의 실제 결과를 확인한다. 이전 세대의 명령을 다시 실행하지 않는다. 건너뛰기나 롤백은 검토와 별도 승인을 거친다.
- 생성 도중 중단된 백업은 복원 후보에서 제외한다. 목적지에 일부 파일이 남아 있어도 새 백업을 생성·검증한다. [연결 상태](fleet-observability.md), 배치별 리비전, 실제 서비스 응답과 다음 백업의 검증 결과를 함께 기록한다.
