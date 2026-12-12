# 로컬 진단 기준과 참고 자료

2026년 12월 13일 확인. [로컬 진단 명령](../local-diagnostics.md)의 실행과 판정에는 네트워크가 필요하지 않다.

- **여유 공간**. [Linux statfs(2)](https://man7.org/linux/man-pages/man2/statfs.2.html)의 `f_bavail`은 일반 사용자가 쓸 수 있는 가용 블록 수다. Linux 설치 호스트의 상태 디렉터리에서 이 값과 블록 단위로 가용 바이트를 계산한다. 지정한 경로의 공간만 확인하므로 별도 DB 서버나 외부 저장소의 용량은 포함하지 않는다.
- **복원 확인**. [PostgreSQL 18의 백업 검증 도구 문서](https://www.postgresql.org/docs/18/app-pgverifybackup.html)는 실제 복원과 검증 도구의 확인 범위를 구분한다. 제품의 논리 덤프에는 별도 복원 절차가 있다. 로컬 키트의 존재만으로 복구 성공을 판정하지 않는다.
- **지원 자료의 범위**. [Troubleshoot의 지원 번들 수집 문서](https://troubleshoot.sh/docs/support-bundle/collecting/)는 수집할 항목과 가릴 정보를 지정하는 사례를 제공한다. 이 프로젝트는 로컬 점검 결과와 명시적으로 제공한 사건 식별자만 직렬화한다. 외부 클러스터 조회나 원문 로그 수집이 필요하지 않다.
