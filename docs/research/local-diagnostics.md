# 로컬 진단 기준과 참고 자료

2026년 12월 13일 확인. [로컬 진단 명령](../local-diagnostics.md)의 실행과 판정에는 네트워크가 필요하지 않다.

- **여유 공간**. [Linux statfs(2)](https://man7.org/linux/man-pages/man2/statfs.2.html)의 `f_bavail`은 일반 사용자가 쓸 수 있는 가용 블록 수다. Linux 설치 호스트의 상태 디렉터리에서 이 값과 블록 단위로 가용 바이트를 계산한다. 지정한 경로의 공간만 확인하므로 별도 DB 서버나 외부 저장소의 용량은 포함하지 않는다.
- **복원 확인**. [PostgreSQL 18의 백업 검증 도구 문서](https://www.postgresql.org/docs/18/app-pgverifybackup.html)는 실제 복원과 검증 도구의 확인 범위를 구분한다. 제품의 논리 덤프에는 별도 복원 절차가 있다. 로컬 키트의 존재만으로 복구 성공을 판정하지 않는다.
- **지원 자료의 범위**. [Troubleshoot의 지원 번들 수집 문서](https://troubleshoot.sh/docs/support-bundle/collecting/)는 수집할 항목과 가릴 정보를 지정하는 사례를 제공한다. 이 프로젝트는 로컬 점검 결과와 명시적으로 제공한 사건 식별자만 직렬화한다. 외부 클러스터 조회나 원문 로그 수집이 필요하지 않다.

## 이관 중단과 재시도

- [PostgreSQL 18 오류 코드 표](https://www.postgresql.org/docs/18/errcodes-appendix.html)의 분류에 따라 잠금 경합(`55P03`), 객체 상태 이상(`55000`), 데이터 제약 위반, 취소를 구분한다. 고정한 goose가 실패한 이관 파일과 SQLSTATE를 보고할 때만 번호와 원인을 표시한다. 그 외에는 `unknown`으로 남긴다.
- [동시 색인 생성 절차](https://www.postgresql.org/docs/18/sql-createindex.html#SQL-CREATEINDEX-CONCURRENTLY)에 따르면 중간 실패로 무효한 색인이 남을 수 있다. `TestRouteHistoryMigrationRetry`는 PostgreSQL 18.7에서 0157을 중단하고, 잠금 경합 중 재시도가 이력을 기록하지 않는지와 경합 해소 후 새 색인으로 한 번만 교체되는지 확인한다. [호스트 업그레이드 절차](../../deploy/systemd/README.md#호스트-업그레이드)를 따른다.
